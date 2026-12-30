package prohttp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/cli"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Import the old private session once. Empty membership after revocation is intentional.
func (s modelConnections) accessState(ctx context.Context, row models.WorkflowPluginConnection) (models.TelegramAccess, error) {
	db := s.db.WithContext(ctx)
	var a models.TelegramAccess
	find := func() error {
		return db.Where("project_id=? AND connection_id=?", row.ProjectID, row.ID).Take(&a).Error
	}
	if err := find(); !errors.Is(err, gorm.ErrRecordNotFound) {
		return a, err
	}
	a = models.TelegramAccess{ConnectionID: row.ID, ProjectID: row.ProjectID, Members: []models.TelegramMember{}}
	data, err := os.ReadFile(filepath.Join(s.dataRoot, "telegram-access.json"))
	if err == nil {
		var rules map[string]struct {
			Session, CLI, Pattern string
			CLIForMembers         bool `json:"cli_for_members"`
		}
		if err = json.Unmarshal(data, &rules); err != nil {
			return a, err
		}
		if rule, ok := rules[row.ID]; ok && rule.Session != "" {
			a.Members = append(a.Members, models.TelegramMember{Session: rule.Session, Owner: true})
			a.OwnerSession = rule.Session
			a.CLI, a.Pattern, a.CLIForMembers = rule.CLI, rule.Pattern, rule.CLIForMembers
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return a, err
	}
	if err = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&a).Error; err != nil {
		return a, err
	}
	a = models.TelegramAccess{}
	return a, find()
}
func (s modelConnections) saveAccess(ctx context.Context, a models.TelegramAccess) error {
	old := a.Revision
	a.Revision++
	result := s.db.WithContext(ctx).Model(&models.TelegramAccess{}).Where("connection_id=? AND project_id=? AND revision=?", a.ConnectionID, a.ProjectID, old).Select("Members", "Digest", "Attempts", "Expires", "Revision").Updates(&a)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("access changed")
	}
	return nil
}
func authDigest(key, code string) string {
	sum := sha256.Sum256([]byte(key + ":" + code))
	return hex.EncodeToString(sum[:])
}
func clearCode(a *models.TelegramAccess) { a.Digest = ""; a.Expires = 0; a.Attempts = 0 }
func issueCode(a *models.TelegramAccess) (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(10000000000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%010d", n)
	a.Digest = authDigest(a.ConnectionID, code)
	a.Expires = time.Now().Unix() + 300
	a.Attempts = 5
	return code, nil
}
func (s modelConnections) manageTelegramAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	row, _, err := s.workflowPluginConnection(r, project.ID, agent.ID, r.PathValue("connectionID"))
	if err != nil || row.Plugin != "telegram" {
		modelError(w, 404, "unknown bot")
		return
	}
	a, err := s.accessState(r.Context(), row)
	if err != nil {
		modelError(w, 500, "could not load access")
		return
	}
	code := ""
	if r.Method == http.MethodPost {
		var input struct{ Action, Session string }
		if !readBoundedModelJSON(w, r, &input, 2048) {
			return
		}
		switch input.Action {
		case "issue":
			code, err = issueCode(&a)
		case "cancel":
			clearCode(&a)
		case "revoke":
			found := false
			for i, m := range a.Members {
				if m.Session == input.Session {
					a.Members = append(a.Members[:i], a.Members[i+1:]...)
					found = true
					break
				}
			}
			if !found {
				modelError(w, 404, "unknown member")
				return
			}
			clearCode(&a)
		default:
			modelError(w, 400, "unknown action")
			return
		}
		if err != nil || s.saveAccess(r.Context(), a) != nil {
			modelError(w, 409, "refresh access settings")
			return
		}
	}
	if a.Expires <= time.Now().Unix() {
		clearCode(&a)
	}
	proauth.WriteJSON(w, 200, map[string]any{"access": a, "code": code})
}

func (s modelConnections) telegramAccess(ctx context.Context, row models.WorkflowPluginConnection, m models.TelegramMember, kind, text string, chat, sender, update int64) (context.Context, string, error) {
	if kind != "private" || sender <= 0 || sender != chat {
		return ctx, "access_denied", nil
	}
	a, err := s.accessState(ctx, row)
	if err != nil {
		return ctx, "", err
	}
	m.ID = strconv.FormatInt(sender, 10)
	fields := strings.Fields(text)
	auth := len(fields) > 0 && strings.HasPrefix(strings.ToLower(fields[0]), "/auth")
	for i, user := range a.Members {
		if user.Session != m.Session {
			continue
		}
		if user.ID != m.ID || user.Name != m.Name {
			m.Owner = user.Owner
			a.Members[i] = m
			if err = s.saveAccess(ctx, a); err != nil {
				return ctx, "", err
			}
		}
		if auth {
			return ctx, "already_authorized", nil
		}
		if a.CLI != "" && (a.CLIForMembers || user.Owner && a.Pattern != "") {
			if a.Pattern != "" {
				matched, e := regexp.MatchString(a.Pattern, strings.TrimSpace(text))
				if e != nil || !matched {
					return ctx, "", e
				}
			}
			ctx = cli.WithTelegramGrant(ctx, row.ProjectID, a.CLI, strconv.FormatInt(update, 10))
			if a.CLIForMembers {
				ctx = context.WithValue(ctx, sharedTelegramCLIKey{}, true)
				// Membership can be revoked while the agent prepares its result.
				ctx = cli.WithTelegramGrantCheck(ctx, func(call context.Context) bool {
					var current models.TelegramAccess
					if s.db.WithContext(call).Where("connection_id=? AND project_id=?", row.ID, row.ProjectID).Take(&current).Error != nil ||
						!current.CLIForMembers || current.CLI != a.CLI || current.Pattern != a.Pattern {
						return false
					}
					for _, member := range current.Members {
						if member.Session == m.Session && member.ID == m.ID {
							return true
						}
					}
					return false
				})
			}
		}
		return ctx, "", nil
	}
	if !auth {
		return ctx, "access_denied", nil
	}
	if a.Attempts <= 0 || a.Expires <= time.Now().Unix() || len(fields) != 2 || fields[0] != "/auth" {
		return ctx, "auth_failed", nil
	}
	stage := "auth_failed"
	if subtle.ConstantTimeCompare([]byte(authDigest(row.ID, fields[1])), []byte(a.Digest)) == 1 {
		m.Owner = a.OwnerSession != "" && m.Session == a.OwnerSession
		a.Members = append(a.Members, m)
		clearCode(&a)
		stage = "auth_success"
	} else {
		a.Attempts--
		if a.Attempts == 0 {
			clearCode(&a)
		}
	}
	return ctx, stage, s.saveAccess(ctx, a)
}
