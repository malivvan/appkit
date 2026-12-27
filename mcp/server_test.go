package mcp

import (
	"encoding/json"
	"errors"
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

func runOne(t *testing.T, srv *Server, req string) map[string]any {
	t.Helper()
	var out strings.Builder
	if err := srv.Run(strings.NewReader(req+"\n"), &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	line := strings.TrimSpace(out.String())
	if line == "" {
		t.Fatal("no response produced")
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		t.Fatalf("response not JSON: %v (%s)", err, line)
	}
	return resp
}

func TestServerErrorPaths(t *testing.T) {
	srv := &Server{Tools: []Tool{
		{
			Name:        "fail",
			Description: "Always errors",
			InputSchema: map[string]any{"type": "object"},
			Handler: func(args json.RawMessage) (any, error) {
				return nil, errors.New("boom")
			},
		},
		{
			Name:        "struct",
			Description: "Returns an object",
			InputSchema: map[string]any{"type": "object"},
			Handler: func(args json.RawMessage) (any, error) {
				return map[string]int{"n": 7}, nil
			},
		},
		{
			Name:        "nilresult",
			Description: "Returns nil",
			InputSchema: map[string]any{"type": "object"},
			Handler:     func(args json.RawMessage) (any, error) { return nil, nil },
		},
		{
			Name:        "nohandler",
			Description: "No handler",
			InputSchema: map[string]any{"type": "object"},
		},
	}}

	if resp := runOne(t, srv, `{not json`); resp["error"] == nil {
		t.Fatalf("parse error response = %v", resp)
	}

	// A notification (no id) produces no response.
	var out strings.Builder
	if err := srv.Run(strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != "" {
		t.Fatalf("notification produced a response: %q", out.String())
	}

	resp := runOne(t, srv, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	result, _ := resp["result"].(map[string]any)
	if result == nil {
		t.Fatalf("initialize result missing: %v", resp)
	}
	info, _ := result["serverInfo"].(map[string]any)
	if info["name"] != "appkit-mcp" || info["version"] != "1.0.0" {
		t.Fatalf("default serverInfo = %v", info)
	}

	ping := runOne(t, srv, `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if _, ok := ping["result"]; !ok {
		t.Fatalf("ping result missing: %v", ping)
	}

	if inv := runOne(t, srv, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":"nope"}`); inv["error"] == nil {
		t.Fatalf("invalid params should error: %v", inv)
	}
	if unk := runOne(t, srv, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"missing","arguments":{}}}`); unk["error"] == nil {
		t.Fatalf("unknown tool should error: %v", unk)
	}
	if nh := runOne(t, srv, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"nohandler","arguments":{}}}`); nh["error"] == nil {
		t.Fatalf("handlerless tool should error: %v", nh)
	}

	fe := runOne(t, srv, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"fail","arguments":{}}}`)
	fr, _ := fe["result"].(map[string]any)
	if fr == nil || fr["isError"] != true {
		t.Fatalf("failing handler result = %v", fe)
	}
	content, _ := fr["content"].([]any)
	first, _ := content[0].(map[string]any)
	if first["text"] != "boom" {
		t.Fatalf("error text = %v", first["text"])
	}

	sr := runOne(t, srv, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"struct","arguments":{}}}`)
	sres, _ := sr["result"].(map[string]any)
	sc, _ := sres["content"].([]any)
	sf, _ := sc[0].(map[string]any)
	if sf["text"] != `{"n":7}` {
		t.Fatalf("marshaled result text = %v", sf["text"])
	}

	nr := runOne(t, srv, `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"nilresult","arguments":{}}}`)
	nres, _ := nr["result"].(map[string]any)
	nc, _ := nres["content"].([]any)
	nf, _ := nc[0].(map[string]any)
	if nf["text"] != "" {
		t.Fatalf("nil result text = %v", nf["text"])
	}
}
