// Package workflow validates and executes the manual agent workflow graph.
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
)

type Node struct {
	Plugin  string          `json:"plugin,omitempty"`
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	X       float64         `json:"x"`
	Y       float64         `json:"y"`
	AgentID string          `json:"agentId,omitempty"`
	Prompt  string          `json:"prompt,omitempty"`
	Path    string          `json:"path,omitempty"`
	Equals  json.RawMessage `json:"equals,omitempty"`
}

type Edge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Branch string `json:"branch,omitempty"`
}

type Definition struct {
	Telegram     string          `json:"telegram,omitempty"`
	ExampleInput json.RawMessage `json:"exampleInput,omitempty"`
	Name         string          `json:"name"`
	Nodes        []Node          `json:"nodes"`
	Edges        []Edge          `json:"edges"`
}

type Step struct {
	RunID  string          `json:"run_id,omitempty"`
	NodeID string          `json:"nodeId"`
	Kind   string          `json:"kind"`
	Output json.RawMessage `json:"output,omitempty"`
	Branch string          `json:"branch,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type graph struct {
	start string
	nodes map[string]Node
	next  map[string]map[string]string
}

func (d Definition) Validate(allowed map[string]bool) error {
	_, err := d.compile(allowed)
	return err
}

func (d Definition) compile(allowed map[string]bool) (graph, error) {
	if len(d.ExampleInput) > 60<<10 || (len(d.ExampleInput) > 0 && !json.Valid(d.ExampleInput)) {
		return graph{}, errors.New("workflow example input must be valid JSON up to 60 KiB")
	}
	g := graph{nodes: make(map[string]Node), next: make(map[string]map[string]string)}
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > 240 || len(d.Nodes) < 2 || len(d.Nodes) > 40 || len(d.Edges) > 80 {
		return g, errors.New("a name and a graph of 2–40 nodes are required")
	}
	for _, node := range d.Nodes {
		if node.ID == "" || len(node.ID) > 128 || g.nodes[node.ID].ID != "" ||
			math.IsNaN(node.X) || math.IsNaN(node.Y) || math.IsInf(node.X, 0) || math.IsInf(node.Y, 0) ||
			len(node.Path) > 512 || len(node.Prompt) > 16000 {
			return g, errors.New("invalid workflow node")
		}
		switch node.Kind {
		case "start":
			if g.start != "" {
				return g, errors.New("only one start node is allowed")
			}
			g.start = node.ID
		case "agent":
			if strings.TrimSpace(node.Prompt) == "" {
				return g, fmt.Errorf("agent node %s needs instructions", node.ID)
			}
			if node.AgentID != "" && !allowed[node.AgentID] {
				return g, errors.New("a workflow can only call its owner or a descendant")
			}
		case "condition":
			if !json.Valid(node.Equals) {
				return g, fmt.Errorf("condition %s needs a valid JSON comparison value", node.ID)
			}
		case "plugin":
			if strings.TrimSpace(node.Plugin) == "" || len(node.Plugin) > 128 {
				return g, errors.New("select a workflow action")
			}
		case "result":
		default:
			return g, errors.New("unknown workflow node kind")
		}
		g.nodes[node.ID] = node
		g.next[node.ID] = make(map[string]string)
	}
	if g.start == "" {
		return g, errors.New("a start node is required")
	}
	for _, edge := range d.Edges {
		source, sourceOK := g.nodes[edge.Source]
		_, targetOK := g.nodes[edge.Target]
		if !sourceOK || !targetOK || edge.Target == g.start || g.next[edge.Source][edge.Branch] != "" ||
			(source.Kind == "condition" && edge.Branch != "yes" && edge.Branch != "no") ||
			(source.Kind != "condition" && edge.Branch != "") || source.Kind == "result" {
			return g, errors.New("invalid or duplicate workflow transition")
		}
		g.next[edge.Source][edge.Branch] = edge.Target
	}
	for id, node := range g.nodes {
		count := len(g.next[id])
		if (node.Kind == "condition" && count != 2) || (node.Kind != "condition" && node.Kind != "result" && count != 1) {
			return g, fmt.Errorf("connect all outputs of node %s", id)
		}
	}
	visiting := make(map[string]bool)
	visited := make(map[string]bool)
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return errors.New("cycles are not supported in manual workflows")
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		for _, next := range g.next[id] {
			if err := visit(next); err != nil {
				return err
			}
		}
		visiting[id] = false
		visited[id] = true
		return nil
	}
	if err := visit(g.start); err != nil {
		return g, err
	}
	if len(visited) != len(d.Nodes) {
		return g, errors.New("all nodes must be reachable from the start")
	}
	return g, nil
}

type CallAgent func(context.Context, Node, json.RawMessage) (json.RawMessage, error)

// Run passes the current value between steps and records the path taken.
func (d Definition) Run(ctx context.Context, allowed map[string]bool, input json.RawMessage, call CallAgent, record func(Step) error) (json.RawMessage, error) {
	g, err := d.compile(allowed)
	if err != nil {
		return nil, err
	}
	value := input
	for id := g.start; id != ""; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		node := g.nodes[id]
		step := Step{NodeID: id, Kind: node.Kind}
		switch node.Kind {
		case "agent":
			input := value
			if node.Path != "" {
				actual, found := lookup(value, node.Path)
				if !found {
					err = errors.New("agent input field was not found")
				} else {
					input, err = json.Marshal(actual)
				}
			}
			if err == nil {
				value, err = call(ctx, node, input)
			}
		case "plugin":
			value, err = call(ctx, node, value)
		case "condition":
			actual, found := lookup(value, node.Path)
			var expected any
			_ = json.Unmarshal(node.Equals, &expected)
			step.Branch = "no"
			if found && reflect.DeepEqual(actual, expected) {
				step.Branch = "yes"
			}
		case "result":
			if node.Path != "" {
				actual, found := lookup(value, node.Path)
				if !found {
					err = errors.New("result field was not found")
				} else {
					value, err = json.Marshal(actual)
				}
			}
		}
		if err != nil {
			step.Error = err.Error()
		} else {
			step.Output = value
		}
		if recordErr := record(step); recordErr != nil {
			return nil, recordErr
		}
		if err != nil {
			return nil, err
		}
		id = g.next[id][step.Branch]
	}
	return value, nil
}

func lookup(raw json.RawMessage, path string) (any, bool) {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil, false
	}
	if path == "" {
		return value, true
	}
	for _, key := range strings.Split(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = object[key]
		if !ok {
			return nil, false
		}
	}
	return value, true
}
