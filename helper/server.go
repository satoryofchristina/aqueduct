package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// Protocol versions this server has been written against, newest first.
var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type tool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations"`

	run func(args json.RawMessage) (any, error)
}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// serve answers one JSON-RPC message per line until the input closes.
func serve(in io.Reader, out io.Writer, available []tool) error {
	reader := bufio.NewReader(in)
	encoder := json.NewEncoder(out)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			if reply := handle(line, available); reply != nil {
				if err := encoder.Encode(reply); err != nil {
					return err
				}
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func handle(line []byte, available []tool) *response {
	var req request
	if len(bytes.TrimSpace(line)) == 0 {
		return nil
	}
	if err := json.Unmarshal(line, &req); err != nil {
		return failure(json.RawMessage("null"), -32700, "the message was not valid JSON")
	}
	if len(req.ID) == 0 {
		return nil // Notifications get no reply.
	}
	switch req.Method {
	case "initialize":
		return success(req.ID, map[string]any{
			"protocolVersion": negotiate(req.Params),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "aqueduct-helper", "version": version},
		})
	case "ping":
		return success(req.ID, map[string]any{})
	case "tools/list":
		return success(req.ID, map[string]any{"tools": available})
	case "tools/call":
		return call(req, available)
	default:
		return failure(req.ID, -32601, "unknown method: "+req.Method)
	}
}

func call(req request, available []tool) *response {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return failure(req.ID, -32602, "the tool call could not be read")
	}
	for _, t := range available {
		if t.Name != params.Name {
			continue
		}
		value, err := t.run(params.Arguments)
		if err != nil {
			return success(req.ID, content(err.Error(), true))
		}
		text, err := readable(value)
		if err != nil {
			return failure(req.ID, -32603, err.Error())
		}
		return success(req.ID, content(text, false))
	}
	return failure(req.ID, -32602, "unknown tool: "+params.Name)
}

// readable keeps characters such as "&" as they appear in file names.
func readable(value any) (string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return buffer.String(), nil
}

func negotiate(raw json.RawMessage) string {
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(raw, &params)
	for _, v := range protocolVersions {
		if v == params.ProtocolVersion {
			return v
		}
	}
	return protocolVersions[0]
}

func content(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func success(id json.RawMessage, result any) *response {
	return &response{JSONRPC: "2.0", ID: id, Result: result}
}

func failure(id json.RawMessage, code int, message string) *response {
	return &response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}}
}
