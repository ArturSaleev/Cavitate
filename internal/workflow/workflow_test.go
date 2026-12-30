package workflow

import (
	"context"

	"encoding/json"
	"strings"
	"testing"
)

func TestManualWorkflowBranchesAndOwnership(t *testing.T) {
	definition := Definition{
		Name: "Review",
		Nodes: []Node{
			{ID: "start", Kind: "start"},
			{ID: "agent", Kind: "agent", AgentID: "child", Prompt: "Classify the input"},
			{ID: "condition", Kind: "condition", Path: "review.accepted", Equals: json.RawMessage("true")},
			{ID: "yes", Kind: "result", Path: "review.summary"},
			{ID: "no", Kind: "result"},
		},
		Edges: []Edge{
			{Source: "start", Target: "agent"},
			{Source: "agent", Target: "condition"},
			{Source: "condition", Target: "yes", Branch: "yes"},
			{Source: "condition", Target: "no", Branch: "no"},
		},
	}
	if err := definition.Validate(map[string]bool{"owner": true}); err == nil {
		t.Fatal("accepted a target outside the owner's subtree")
	}
	allowed := map[string]bool{"owner": true, "child": true}
	for _, tc := range []struct{ response, branch, output string }{
		{`{"review":{"accepted":true,"summary":"approved"}}`, "yes", `"approved"`},
		{`{"review":{"accepted":"true","summary":"rejected"}}`, "no", `{"review":{"accepted":"true","summary":"rejected"}}`},
	} {
		var trace []Step
		output, err := definition.Run(t.Context(), allowed, json.RawMessage(`{"request":"input"}`),
			func(_ context.Context, node Node, input json.RawMessage) (json.RawMessage, error) {
				if node.AgentID != "child" || string(input) != `{"request":"input"}` {
					t.Fatal("wrong agent or step input")
				}
				return json.RawMessage(tc.response), nil
			}, func(step Step) error {
				trace = append(trace, step)
				return nil
			})
		if err != nil || string(output) != tc.output {
			t.Fatalf("unexpected result %s: %v", output, err)
		}
		if len(trace) != 4 || trace[2].Branch != tc.branch || trace[3].NodeID != tc.branch {
			t.Fatalf("wrong branch trace: %+v", trace)
		}
	}
	definition.Edges[3].Target = "agent"
	if err := definition.Validate(allowed); err == nil || !strings.Contains(err.Error(), "cycles") {
		t.Fatalf("expected a cycle error, got %v", err)
	}
}
