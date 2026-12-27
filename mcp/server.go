// Package mcp implements a minimal Model Context Protocol (MCP) server over
// newline-delimited JSON-RPC 2.0 on an io.Reader/io.Writer pair (typically
// stdin/stdout). The host supplies the tool set; AndroidTools wires appkit's
// Android native capability surface on Android builds.
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// Tool is one MCP tool: a name, description, JSON Schema for its input object,
// and a handler that receives the JSON arguments and returns a result (which is
// serialized as text content).
type Tool struct {
	Name        string
	Description string
	InputSchema map[string]any
	Handler     func(args json.RawMessage) (any, error)
}

// Server serves MCP requests over stdio-style streams.
type Server struct {
	Name    string
	Version string
	Tools   []Tool

	mu sync.Mutex
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

// Run reads newline-delimited JSON-RPC requests from r and writes responses to
// w until EOF.
func (s *Server) Run(r io.Reader, w io.Writer) error {
	dec := bufio.NewScanner(r)
	dec.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	enc := json.NewEncoder(w)
	for dec.Scan() {
		line := dec.Bytes()
		if len(line) == 0 {
			continue
		}
		resp, ok := s.handle(line)
		if !ok {
			continue
		}
		s.mu.Lock()
		err := enc.Encode(resp)
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return dec.Err()
}

func (s *Server) handle(line []byte) (rpcResponse, bool) {
	var req rpcRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "parse error"},
		}, true
	}
	if req.ID == nil {
		// Notification (no id): no response is sent.
		return rpcResponse{}, false
	}
	resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		name := s.Name
		if name == "" {
			name = "appkit-mcp"
		}
		ver := s.Version
		if ver == "" {
			ver = "1.0.0"
		}
		resp.Result = map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": name, "version": ver},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		list := make([]map[string]any, 0, len(s.Tools))
		for _, t := range s.Tools {
			list = append(list, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"inputSchema": t.InputSchema,
			})
		}
		resp.Result = map[string]any{"tools": list}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params"}
			break
		}
		t := s.tool(p.Name)
		if t == nil {
			resp.Error = &rpcError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", p.Name)}
			break
		}
		if t.Handler == nil {
			resp.Error = &rpcError{Code: -32603, Message: "tool has no handler"}
			break
		}
		out, err := t.Handler(p.Arguments)
		if err != nil {
			resp.Result = map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			}
			break
		}
		text := ""
		switch v := out.(type) {
		case string:
			text = v
		case nil:
			text = ""
		default:
			b, _ := json.Marshal(v)
			text = string(b)
		}
		resp.Result = map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
		}
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found"}
	}
	return resp, true
}

func (s *Server) tool(name string) *Tool {
	for i := range s.Tools {
		if s.Tools[i].Name == name {
			return &s.Tools[i]
		}
	}
	return nil
}
