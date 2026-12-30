package prohttp

import (
	"crypto/sha256"
	"fmt"
	"github.com/ArturSaleev/Cavitate/internal/cli"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
	"os"
	"path/filepath"
	"testing"
)

func authorizeFixture(t *testing.T, s modelConnections, id string, project uint, chats ...int64) {
	t.Helper()
	a := models.TelegramAccess{ConnectionID: id, ProjectID: project}
	for _, chat := range chats {
		a.Members = append(a.Members, models.TelegramMember{Session: fmt.Sprintf("%s%x", telegramSessionPrefix, sha256.Sum256([]byte(fmt.Sprintf("%s:%d", id, chat))))})
	}
	if err := s.db.Save(&a).Error; err != nil {
		t.Fatal(err)
	}
}
func TestPrivateTelegramAccess(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	s := modelConnections{db: store.DB(), dataRoot: root}
	row := models.WorkflowPluginConnection{ID: "bot", ProjectID: 6}
	ctx := t.Context()
	if err = os.WriteFile(filepath.Join(root, "telegram-access.json"), []byte(`{"bot":{"session":"owner","cli":"publish","pattern":"^push$"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	load := func() models.TelegramAccess {
		a, e := s.accessState(ctx, row)
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	save := func(a models.TelegramAccess) {
		if e := s.saveAccess(ctx, a); e != nil {
			t.Fatal(e)
		}
	}
	call := func(session, kind, text string, sender int64, want string) {
		_, got, e := s.telegramAccess(ctx, row, models.TelegramMember{Session: session}, kind, text, 12, sender, 34)
		if e != nil || got != want {
			t.Fatalf("%q want %q err %v", got, want, e)
		}
	}
	call("owner", "private", "hello", 12, "")
	call("other", "private", "hello", 12, "access_denied")
	call("owner", "group", "hello", 12, "access_denied")
	call("owner", "private", "hello", 13, "access_denied")
	a := load()
	code, _ := issueCode(&a)
	save(a)
	for range 5 {
		call("other", "private", "/auth wrong", 12, "auth_failed")
	}
	call("other", "private", "/auth "+code, 12, "auth_failed")
	a = load()
	code, _ = issueCode(&a)
	a.Expires = 1
	save(a)
	call("other", "private", "/auth "+code, 12, "auth_failed")
	a = load()
	code, _ = issueCode(&a)
	save(a)
	call("other", "private", "/auth "+code, 12, "auth_success")
	if s.saveAccess(ctx, a) == nil {
		t.Fatal("accepted stale update")
	}
	call("third", "private", "/auth "+code, 12, "auth_failed")
	call("other", "private", "hello", 12, "")
	a = load()
	if len(a.Members) != 2 || a.Members[1].Owner || a.Digest != "" {
		t.Fatal("membership")
	}
	a.Members = []models.TelegramMember{}
	save(a)
	call("owner", "private", "hello", 12, "access_denied")
	a = load()
	code, _ = issueCode(&a)
	save(a)
	call("owner", "private", "/auth "+code, 12, "auth_success")
	if !load().Members[0].Owner {
		t.Fatal("owner lost on reauthorization")
	}
	row.ID = "new"
	call("other", "private", "hello", 12, "access_denied")
}

func TestTelegramMemberCLI(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	s := modelConnections{db: store.DB(), dataRoot: root}
	row := models.WorkflowPluginConnection{ID: "bot", ProjectID: 6}
	a := models.TelegramAccess{ConnectionID: "bot", ProjectID: 6, CLI: "publish", Pattern: "^push$", Members: []models.TelegramMember{{Session: "owner", Owner: true, ID: "11"}, {Session: "member", ID: "12"}}}
	if err = s.db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	request := func(user, text string, id int64, want string) {
		t.Helper()
		c, stage, e := s.telegramAccess(ctx, row, models.TelegramMember{Session: user}, "private", text, id, id, 42)
		if e != nil || stage != "" || cli.TelegramUpdate(c, 6, "publish") != want || cli.TelegramUpdate(c, 7, "publish") != "" || cli.TelegramUpdate(c, 6, "other") != "" {
			t.Fatalf("bad grant for %s, stage=%s error=%v", user, stage, e)
		}
	}
	text := "Отлично можешь закинуть в ГИТ для размещения на сайте"
	request("member", "push", 12, "")
	request("owner", text, 11, "")
	request("owner", "push", 11, "42")
	a.CLIForMembers = true
	if err = s.db.Save(&a).Error; err != nil {
		t.Fatal(err)
	}
	request("member", text, 12, "")
	request("member", "push", 12, "42")
	a.Pattern = ""
	if err = s.db.Save(&a).Error; err != nil {
		t.Fatal(err)
	}
	request("member", text, 12, "42")
	request("owner", "Отлично, закидывай", 11, "42")
	active, _, err := s.telegramAccess(ctx, row, a.Members[1], "private", text, 12, 12, 55)
	if err != nil || cli.TelegramUpdate(active, 6, "publish") != "55" {
		t.Fatal("missing member grant")
	}
	a.Members = a.Members[:1]
	if s.saveAccess(ctx, a) != nil || cli.TelegramUpdate(active, 6, "publish") != "" {
		t.Fatal("revocation did not invalidate active grant")
	}
	for _, kind := range []string{"private", "group"} {
		c, stage, e := s.telegramAccess(ctx, row, models.TelegramMember{Session: "member"}, kind, text, 12, 12, 56)
		if e != nil || stage != "access_denied" || cli.TelegramUpdate(c, 6, "publish") != "" {
			t.Fatal("untrusted chat")
		}
	}
	if cli.TelegramUpdate(ctx, 6, "publish") != "" {
		t.Fatal("non Telegram grant")
	}
}
