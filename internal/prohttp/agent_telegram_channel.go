package prohttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"gorm.io/gorm/clause"
)

const telegramSessionPrefix = "cavitate-telegram:"

var telegramConversationLocks [256]sync.Mutex

type automaticChannelReplyKey struct{}
type sharedTelegramCLIKey struct{}

// Stable Telegram webhook: the agent's configured mode chooses normal execution
// or its assigned workflow. Delivery and replies are owned by the transport.
func (s modelConnections) telegramAgentChannel(w http.ResponseWriter, r *http.Request) {
	projectID, err := strconv.ParseUint(r.PathValue("projectID"), 10, 32)
	if err != nil {
		modelError(w, 401, "invalid Telegram webhook credentials")
		return
	}
	row, config, err := s.workflowPluginConnection(r, uint(projectID), r.PathValue("agentID"), r.PathValue("connectionID"))
	if err != nil || row.Plugin != "telegram" {
		modelError(w, 401, "invalid Telegram webhook credentials")
		return
	}
	w, r, finish := s.beginTelegramDelivery(w, r, row)
	defer finish()
	if !pluginWebhookSecret.MatchString(config.Secret) || subtle.ConstantTimeCompare([]byte(config.Secret), []byte(r.Header.Get("X-Telegram-Bot-Api-Secret-Token"))) != 1 {
		s.markTelegramDelivery(r, "secret_rejected", 401, "", "")
		modelError(w, 401, "invalid Telegram webhook credentials")
		return
	}
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	if project.IsPaused {
		s.markTelegramDelivery(r, "project_paused", 409, "", "")
		modelError(w, 409, "project is paused")
		return
	}
	var update struct {
		ID      *int64 `json:"update_id"`
		Message struct {
			Text string `json:"text"`
			Chat struct {
				Type string `json:"type"`
				ID   int64  `json:"id"`
			} `json:"chat"`
			From struct {
				Username  string `json:"username"`
				FirstName string `json:"first_name"`
				ID        int64  `json:"id"`
				IsBot     bool   `json:"is_bot"`
			} `json:"from"`
		} `json:"message"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if decoder.Decode(&update) != nil || decoder.Decode(new(any)) != io.EOF || update.ID == nil {
		s.markTelegramDelivery(r, "invalid_update", 400, "", "")
		modelError(w, 400, "invalid Telegram update")
		return
	}
	if update.Message.Text == "" || update.Message.Chat.ID == 0 || update.Message.From.IsBot {
		s.markTelegramDelivery(r, "ignored", 204, "", "")
		w.WriteHeader(204)
		return
	}
	sum := sha256.Sum256([]byte(row.ID + ":" + strconv.FormatInt(update.Message.Chat.ID, 10)))
	sessionID := telegramSessionPrefix + hex.EncodeToString(sum[:])
	name := update.Message.From.FirstName
	if update.Message.From.Username != "" {
		name = "@" + update.Message.From.Username
	}
	allowedCtx, stage, err := s.telegramAccess(r.Context(), row, models.TelegramMember{Session: sessionID, Name: name}, update.Message.Chat.Type, update.Message.Text, update.Message.Chat.ID, update.Message.From.ID, *update.ID)
	if err != nil {
		modelError(w, 503, "access check unavailable")
		return
	}
	if stage != "" {
		s.markTelegramDelivery(r, stage, 204, "", "")
		if stage == "auth_success" || stage == "already_authorized" {
			s.telegramSendChunk(r.Context(), config.Token, update.Message.Chat.ID, "Доступ разрешён. Теперь можно писать агенту.")
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	r = r.WithContext(allowedCtx)
	// A shared CLI may consume a single request file. Serialize the bot's
	// messages while keeping conversation histories separate per chat.
	lockKey := sum
	if allowedCtx.Value(sharedTelegramCLIKey{}) != nil {
		lockKey = sha256.Sum256([]byte(row.ID))
	}
	lock := &telegramConversationLocks[lockKey[0]]
	lock.Lock()
	defer lock.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), agentRunTimeout+30*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	key := sha256.Sum256([]byte(row.ID + ":" + strconv.FormatInt(*update.ID, 10)))
	receipt := models.TelegramReceipt{ID: hex.EncodeToString(key[:]), ProjectID: project.ID, ConnectionID: row.ID, Status: "processing"}
	result := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&receipt)
	if result.Error != nil {
		modelError(w, 500, "could not record Telegram update")
		return
	}
	if result.RowsAffected == 0 {
		if s.db.WithContext(ctx).Take(&receipt, "id = ?", receipt.ID).Error != nil {
			modelError(w, 500, "could not load Telegram update")
			return
		}
		switch receipt.Status {
		case "completed", "failed":
			s.markTelegramDelivery(r, "duplicate", 204, "", receipt.RunID)
			w.WriteHeader(204)
			return
		case "processing":
			if time.Since(receipt.UpdatedAt) > agentRunTimeout+time.Minute {
				_ = s.db.WithContext(ctx).Model(&receipt).Update("status", "failed").Error
				s.markTelegramDelivery(r, "agent_interrupted", 204, "", receipt.RunID)
				w.WriteHeader(204)
				return
			}
			s.markTelegramDelivery(r, "agent_running", 503, "", receipt.RunID)
			modelError(w, 503, "Telegram update is already running")
			return
		case "ready": // Retry sending the cached reply without calling the model again.
		default:
			modelError(w, 500, "invalid Telegram update state")
			return
		}
	} else {
		_ = s.db.WithContext(ctx).Where("connection_id = ? AND status IN ? AND updated_at < ?", row.ID, []string{"completed", "failed"}, time.Now().Add(-30*24*time.Hour)).Delete(&models.TelegramReceipt{}).Error
		s.markTelegramDelivery(r, "agent_running", 0, agent.Settings.WorkflowID, "")
		payload, _ := json.Marshal(map[string]any{"messages": []modelChatMessage{{Role: "user", Content: update.Message.Text}}, "session_id": sessionID, "stream": false})
		request := r.Clone(ctx)
		request.Body = io.NopCloser(bytes.NewReader(payload))
		request.ContentLength = int64(len(payload))
		capture := &workflowCompletionWriter{headers: make(http.Header)}
		s.runDirectAgentCompletion(capture, request, "telegram")
		receipt.RunID = capture.headers.Get(agentRunHeader)
		var completion struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if capture.status >= 400 || json.Unmarshal(capture.body.Bytes(), &completion) != nil || len(completion.Choices) == 0 || strings.TrimSpace(completion.Choices[0].Message.Content) == "" {
			_ = s.db.WithContext(ctx).Model(&receipt).Updates(map[string]any{"status": "failed", "run_id": receipt.RunID}).Error
			s.markTelegramDelivery(r, "agent_failed", 204, agent.Settings.WorkflowID, receipt.RunID)
			w.WriteHeader(204)
			return
		}
		receipt.Response = completion.Choices[0].Message.Content
		receipt.Status = "ready"
		if s.db.WithContext(ctx).Model(&receipt).Updates(map[string]any{"response": receipt.Response, "status": "ready", "run_id": receipt.RunID}).Error != nil {
			modelError(w, 500, "could not save Telegram reply")
			return
		}
	}
	chunks := telegramTextChunks(receipt.Response)
	for i := receipt.SentChunks; i < len(chunks); i++ {
		if !s.telegramSendChunk(ctx, config.Token, update.Message.Chat.ID, chunks[i]) {
			s.markTelegramDelivery(r, "reply_failed", 503, agent.Settings.WorkflowID, receipt.RunID)
			modelError(w, 503, "Telegram reply delivery failed")
			return
		}
		if s.db.WithContext(ctx).Model(&receipt).Update("sent_chunks", i+1).Error != nil {
			modelError(w, 500, "could not record Telegram reply")
			return
		}
	}
	if s.db.WithContext(ctx).Model(&receipt).Updates(map[string]any{"status": "completed", "response": ""}).Error != nil {
		modelError(w, 500, "could not complete Telegram update")
		return
	}
	s.markTelegramDelivery(r, "reply_sent", 204, agent.Settings.WorkflowID, receipt.RunID)
	w.WriteHeader(204)
}
func telegramTextChunks(text string) []string {
	chunks := []string{}
	start, units := 0, 0
	for index, r := range text {
		size := 1
		if r > 0xffff {
			size = 2
		}
		if units+size > 4000 {
			chunks = append(chunks, text[start:index])
			start = index
			units = 0
		}
		units += size
	}
	if start < len(text) {
		chunks = append(chunks, text[start:])
	}
	return chunks
}
func (s modelConnections) telegramSendChunk(ctx context.Context, token string, chatID int64, text string) bool {
	payload, _ := json.Marshal(map[string]any{"chat_id": chatID, "text": text})
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+token+"/sendMessage", bytes.NewReader(payload))
	if err != nil {
		return false
	}
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if s.client != nil {
		client.Transport = s.client.Transport
	}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	var result struct {
		OK bool `json:"ok"`
	}
	return response.StatusCode == 200 && json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&result) == nil && result.OK
}
