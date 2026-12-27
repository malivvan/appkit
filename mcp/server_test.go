package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestServerInitializeListCall(t *testing.T) {
	srv := &Server{
		Name:    "test",
		Version: "0.1",
		Tools: []Tool{{
			Name:        "echo",
			Description: "Echo text",
			InputSchema: map[string]any{"type": "object"},
			Handler: func(args json.RawMessage) (any, error) {
				var a struct {
					Text string `json:"text"`
				}
				_ = json.Unmarshal(args, &a)
				return "echo:" + a.Text, nil
			},
		}},
	}
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hi"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"nope"}`,
	}, "\n") + "\n"

	var out strings.Builder
	if err := srv.Run(strings.NewReader(input), &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d responses, want 4 (notification must not answer):\n%s", len(lines), out.String())
	}

	var initResp map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatal(err)
	}
	if initResp["result"] == nil {
		t.Fatalf("initialize result missing: %s", lines[0])
	}

	var listResp struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Result.Tools) != 1 || listResp.Result.Tools[0]["name"] != "echo" {
		t.Fatalf("tools/list = %s", lines[1])
	}

	var callResp struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[2]), &callResp); err != nil {
		t.Fatal(err)
	}
	if len(callResp.Result.Content) != 1 || callResp.Result.Content[0].Text != "echo:hi" {
		t.Fatalf("tools/call = %s", lines[2])
	}

	var unknown map[string]any
	if err := json.Unmarshal([]byte(lines[3]), &unknown); err != nil {
		t.Fatal(err)
	}
	if unknown["error"] == nil {
		t.Fatalf("unknown method should return an error: %s", lines[3])
	}
}
