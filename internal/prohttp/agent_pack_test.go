package prohttp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/agentpack"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func samplePack(t *testing.T) (modelConnections, agentpack.Pack) {
	root := t.TempDir()
	store, e := storage.NewStore(filepath.Join(root, "mcpbox.db"))
	if e != nil {
		t.Fatal(e)
	}
	return modelConnections{db: store.DB(), dataRoot: root}, agentpack.Pack{Format: 1, Compatibility: "agent-pack-v1", Version: "1", Name: "Demo", Agents: []agentpack.Agent{{ID: "main", Name: "One", Tools: []string{"CLI demo"}, Skills: []string{"a"}}, {ID: "two", Name: "Two", Parent: "main"}}, Skills: []agentpack.Skill{{ID: "a", Markdown: "---\nname: demo\ndescription: demo skill\n---\n\nRead."}}}
}
func TestPackRoundTrip(t *testing.T) {
	s, p := samplePack(t)
	ctx := t.Context()
	id, e := s.installPack(ctx, p, packRequest{})
	if e != nil {
		t.Fatal(e)
	}
	q, e := s.packExport(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	b, e := agentpack.Encode(q)
	if e != nil {
		t.Fatal(e)
	}
	var orig models.Project
	s.db.First(&orig, id)
	if orig.Token == "" || bytes.Contains(b, []byte(orig.Token)) {
		t.Fatal("token")
	}
	call := func(op, confirm string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(packRequest{Archive: b, Confirm: confirm})
		r := httptest.NewRequest("POST", "/", bytes.NewReader(body))
		r.SetPathValue("action", op)
		w := httptest.NewRecorder()
		s.packAPI(w, r)
		return w
	}
	if call("install", "").Code != 409 {
		t.Fatal("confirmation")
	}
	var preview struct{ Hash string }
	json.Unmarshal(call("preview", "").Body.Bytes(), &preview)
	if w := call("install", preview.Hash); w.Code != 201 {
		t.Fatal(w.Body)
	}
	var rows []models.AgentWorkspace
	s.db.Find(&rows)
	if len(rows) != 2 {
		t.Fatal(len(rows))
	}
	state, e := readAgentState(rows[1])
	if e != nil || len(state.Agents) != 2 || len(state.Agents[0].Settings.CLIIDs) != 0 || len(state.Agents[0].Settings.SkillIDs) != 1 {
		t.Fatal(e)
	}
	p.Skills[0].Markdown += " New"
	if _, e = s.installPack(ctx, p, packRequest{Bindings: map[string]packBinding{"main": {Connection: "bad"}}}); e == nil {
		t.Fatal("rollback")
	}
	var n int64
	s.db.Model(&models.Project{}).Count(&n)
	if n != 2 {
		t.Fatal(n)
	}
	files, _ := filepath.Glob(filepath.Join(s.dataRoot, "skill_store/packages/*"))
	if len(files) != 1 {
		t.Fatal(files)
	}
}
func TestPackMemory(t *testing.T) {
	s, p := samplePack(t)
	ctx := t.Context()
	id, e := s.installPack(ctx, p, packRequest{})
	if e != nil {
		t.Fatal(e)
	}
	other, e := s.installPack(ctx, p, packRequest{})
	if e != nil {
		t.Fatal(e)
	}
	call := s.teamTool(id, "two").Call
	data := []byte(`{"action":"progress","text":"ok"}`)
	if _, e = call(ctx, data); e == nil {
		t.Fatal("implicit grant")
	}
	for _, project := range []uint{id, other} {
		s.db.Create(&models.TeamEntry{ProjectID: project, Agent: "two", Kind: "grant"})
	}
	if _, e = call(ctx, data); e != nil {
		t.Fatal(e)
	}
	if _, e = call(ctx, []byte(`{"action":"decision","text":"bad"}`)); e == nil {
		t.Fatal("agent decision")
	}
	v, e := s.teamTool(other, "two").Call(ctx, []byte(`{"action":"read"}`))
	if e != nil || len(v.([]models.TeamEntry)) != 0 {
		t.Fatal(v, e)
	}
	s.db.Create(&models.TeamEntry{ProjectID: id, Agent: "two", Kind: "revoke"})
	if _, e = call(ctx, data); e == nil {
		t.Fatal("stale grant")
	}
}
func TestPackBuilder(t *testing.T) {
	s, p := samplePack(t)
	raw, _ := json.Marshal(p)
	draft, e := agentpack.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	id, e := s.installPack(t.Context(), draft, packRequest{})
	if e != nil {
		t.Fatal(e)
	}
	call := func(x rolePlan) (rolePlan, string, int) {
		b, _ := json.Marshal(x)
		r := httptest.NewRequest("POST", "/", bytes.NewReader(b))
		w := httptest.NewRecorder()
		s.roles(w, r)
		var result struct {
			Before rolePlan
			Hash   string
		}
		json.Unmarshal(w.Body.Bytes(), &result)
		return result.Before, result.Hash, w.Code
	}
	x, _, _ := call(rolePlan{Project: id})
	x.Roles[0].Prompt = "changed"
	_, x.Confirm, _ = call(x)
	undo, _, code := call(x)
	if code != 200 || undo.Version != 2 {
		t.Fatal(code)
	}
	if _, _, code = call(x); code != 409 {
		t.Fatal("stale")
	}
	_, undo.Confirm, _ = call(undo)
	if _, _, code = call(undo); code != 200 {
		t.Fatal("undo")
	}
	q, e := s.packExport(t.Context(), id)
	if e != nil || q.Agents[0].Prompt != "" {
		t.Fatal(e)
	}
}
func TestPackStore(t *testing.T) {
	for _, v := range []string{"http://github.com/a/b", "https://github.com@localhost/a/b", "https://github.com/a/../private", "https://github.com.evil/a/b", "https://github.com/a/b/releases/download/v1/a.sh", "https://raw.githubusercontent.com/a/b/main/%2e%2e/a.cavitate"} {
		if _, e := githubPackURL(v, false); e == nil {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"https://github.com/a/b", "https://github.com/a/b/releases/tag/v1", "https://github.com/a/b/releases/download/v1/demo.cavitate"} {
		if _, e := githubPackURL(v, false); e != nil {
			t.Fatal(e)
		}
	}
}

func TestPackConcurrentProgress(t *testing.T) {
	s, p := samplePack(t)
	id, e := s.installPack(t.Context(), p, packRequest{})
	if e != nil {
		t.Fatal(e)
	}
	for _, a := range p.Agents {
		if e = s.db.Create(&models.TeamEntry{ProjectID: id, Kind: "grant", Agent: a.ID}).Error; e != nil {
			t.Fatal(e)
		}
	}
	results := make(chan error, 12)
	for i := range 12 {
		go func() {
			_, e := s.teamTool(id, p.Agents[i%2].ID).Call(t.Context(), []byte(`{"action":"progress","text":"updated"}`))
			results <- e
		}()
	}
	for range 12 {
		if e = <-results; e != nil {
			t.Fatal(e)
		}
	}
	var n int64
	s.db.Model(&models.TeamEntry{}).Where("kind = ?", "progress").Count(&n)
	if n != 12 {
		t.Fatal(n)
	}
}
func TestPackPrivateState(t *testing.T) {
	s, p := samplePack(t)
	id, e := s.installPack(t.Context(), p, packRequest{})
	if e != nil {
		t.Fatal(e)
	}
	s.db.Model(&models.Project{}).Where("id = ?", id).Updates(map[string]any{"root_path": "/Users/sample", "bearer_token": "sample-bearer", "token": "sample-token"})
	s.db.Create(&models.TeamEntry{ProjectID: id, Kind: "decision", Text: "personal decision"})
	q, e := s.packExport(t.Context(), id)
	if e != nil {
		t.Fatal(e)
	}
	data, _ := json.Marshal(q)
	for _, x := range []string{"sample", "personal decision"} {
		if bytes.Contains(data, []byte(x)) {
			t.Fatal("leak")
		}
	}
	q.Memory = []agentpack.Note{{Kind: "decision", Text: "public suggestion"}}
	other, e := s.installPack(t.Context(), q, packRequest{})
	if e != nil {
		t.Fatal(e)
	}
	var entry models.TeamEntry
	if s.db.Where("project_id = ?", other).First(&entry).Error != nil || entry.Kind != "proposal" {
		t.Fatal("untrusted decision")
	}
}

func TestPackStudioRoundTrip(t *testing.T) {
	s, _ := samplePack(t)
	p, e := agentpack.Decode(agentpack.Studio)
	if e != nil {
		t.Fatal(e)
	}
	p.Agents[0].Workflow = "cube"
	p.Agents[1].Model = "suggested"
	for range 2 {
		id, e := s.installPack(t.Context(), p, packRequest{Source: "builtin:studio"})
		if e != nil {
			t.Fatal(e)
		}
		q, e := s.packExport(t.Context(), id)
		if e != nil {
			t.Fatal(e)
		}
		if digest(p) != digest(q) {
			a, _ := json.Marshal(p)
			b, _ := json.Marshal(q)
			t.Fatalf("round trip changed demo\n%s\n%s", a, b)
		}
	}
}

type packTransport func(*http.Request) (*http.Response, error)

func (fn packTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func TestPackRemoteReview(t *testing.T) {
	s, _ := samplePack(t)
	// Redirect and content changes are exercised without a live GitHub dependency.
	data := agentpack.Studio
	target := "https://release-assets.githubusercontent.com/demo"
	transport := packTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "github.com" {
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {target}}, Body: http.NoBody, Request: r}, nil
		}
		if r.URL.Host != "release-assets.githubusercontent.com" {
			t.Fatalf("unexpected request %s", r.URL.Host)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Request: r}, nil
	})
	s.packTransport = transport
	request := func(action, confirm string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(packRequest{Source: "https://github.com/example/team/releases/tag/v1", Confirm: confirm})
		r := httptest.NewRequest("POST", "/", bytes.NewReader(b))
		r.SetPathValue("action", action)
		w := httptest.NewRecorder()
		s.packAPI(w, r)
		return w
	}
	var review struct{ Hash string }
	w := request("preview", "")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &review) != nil || review.Hash == "" {
		t.Fatal(w.Body)
	}
	p, _ := agentpack.Decode(data)
	p.Version = "2"
	data, _ = agentpack.Encode(p)
	if request("install", review.Hash).Code != 409 {
		t.Fatal("changed package accepted")
	}
	target = "https://example.invalid/file"
	if request("preview", "").Code != 400 {
		t.Fatal("unexpected redirect")
	}
}
