package agentpack

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/workflow"
)

func TestPublic(t *testing.T) {
	p := Pack{Format: 1, Compatibility: "agent-pack-v1", Name: "Test", Version: "1", Agents: []Agent{{ID: "main", Name: "One"}, {ID: "two", Name: "Two", Parent: "main"}}}
	b, e := Encode(p)
	if e != nil {
		t.Fatal(e)
	}
	q, e := Decode(b)
	if e != nil || len(q.Agents) != 2 {
		t.Fatal(e)
	}
	for _, s := range []string{"password=sample", "/Users/demo", "C:\\test", "sk-exampleExample", "-----BEGIN PRIVATE KEY-----"} {
		p.Rules = s
		if _, e = Encode(p); e == nil {
			t.Fatal(s)
		}
	}
	p.Rules = ""
	p.Format++
	if _, e = Encode(p); e == nil {
		t.Fatal("version")
	}
	for _, s := range []string{"../manifest.json", "run.sh", "manifest.json"} {
		bad, _ := Archive(s, []byte(strings.Repeat("x", Limit+1)))
		if _, e = Decode(bad); e == nil {
			t.Fatal(s)
		}
	}
	if _, e = Decode(b[:10]); e == nil {
		t.Fatal("truncated")
	}
}
func TestStudio(t *testing.T) {
	p, e := Decode(Studio)
	if e != nil {
		t.Fatal(e)
	}
	calls := []string{}
	out, e := p.Workflows[0].Definition.Run(t.Context(), map[string]bool{"main": true, "designer": true, "reviewer": true}, json.RawMessage(`{"size":1}`), func(_ context.Context, n workflow.Node, b json.RawMessage) (json.RawMessage, error) {
		calls = append(calls, n.AgentID)
		switch n.AgentID {
		case "main":
			return json.RawMessage(`{"plan":"cube"}`), nil
		case "designer":
			if !strings.Contains(string(b), "cube") {
				t.Fatal(string(b))
			}
			return json.RawMessage(`{"mock":"DemoCube.glb","size":1}`), nil
		default:
			if !strings.Contains(string(b), "DemoCube.glb") {
				t.Fatal(string(b))
			}
			return json.RawMessage(`{"mockVerified":true}`), nil
		}
	}, func(workflow.Step) error { return nil })
	if e != nil || len(calls) != 3 || !strings.Contains(string(out), "mockVerified") {
		t.Fatal(e, calls)
	}
}
func TestUntrusted(t *testing.T) {
	p, e := Decode(Studio)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(p)
	for _, prefix := range []string{`{"Command":"demo",`, `{"MCPIDs":[1],`, `{"RootPath":"demo",`} {
		if _, e = Parse(append([]byte(prefix), raw[1:]...)); e == nil {
			t.Fatal(prefix)
		}
	}
	for _, kind := range []string{"symlink", "duplicate", "path"} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		h := &zip.FileHeader{Name: "manifest.json"}
		switch kind {
		case "symlink":
			h.SetMode(os.ModeSymlink | 0777)
		case "duplicate":
			z.Create("manifest.json")
		case "path":
			h.Name = "../manifest.json"
		}
		w, e := z.CreateHeader(h)
		if e != nil {
			t.Fatal(e)
		}
		w.Write(raw)
		z.Close()
		if _, e = Decode(b.Bytes()); e == nil {
			t.Fatal(kind)
		}
	}
	p.Workflows[0].Definition.Nodes[1].Plugin = "command"
	if _, e = Encode(p); e == nil {
		t.Fatal("plugin")
	}
}
