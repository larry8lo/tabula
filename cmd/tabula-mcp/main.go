package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/larry8lo/tabula/internal/store"
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"` // number or string; absent for notifications
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"` // decoded later, once you know the method
}

type response struct {
	JSONRPC string          `json:"jsonrpc"` // always "2.0"
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type info struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type serverCapabilities struct {
	Tools *struct{} `json:"tools,omitempty"`
}

type initializeParams struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    serverCapabilities `json:"capabilities"`
	ClientInfo      info               `json:"clientInfo"`
}

type initializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    serverCapabilities `json:"capabilities"`
	ServerInfo      info               `json:"serverInfo"`
}

type listToolsResult struct {
	Tools []tool `json:"tools"`
}

type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

var tools = []tool{{
	Name:        "get_current_time",
	Description: "Current local date, time, weekday and timezone on the machine running Tabula. Use this before computing relative due dates.",
	InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
}}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type toolCallResult struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// serve reads JSON-RPC messages from in and writes responses to out, until in is closed.
func serve(ctx context.Context, now func() time.Time, in io.Reader, out io.Writer, logger *slog.Logger) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024) // allow lines up to 10 MB
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue // ignore empty lines
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			logger.Error("failed to parse input", "error", err)
			if err := writeErrorResponse(out, nil, -32700, "parse error"); err != nil {
				return fmt.Errorf("writing response: %w", err)
			}
			continue
		}
		var resp response
		resp.JSONRPC = "2.0"
		switch req.Method {
		case "initialize":
			if len(req.ID) != 0 {
				var params initializeParams
				if err := json.Unmarshal(req.Params, &params); err != nil {
					if err := writeErrorResponse(out, req.ID, -32602, "invalid params"); err != nil {
						return fmt.Errorf("writing response: %w", err)
					}
					continue
				}
				resp.ID = req.ID
				resp.Result = initializeResult{
					ProtocolVersion: params.ProtocolVersion,
					Capabilities: serverCapabilities{
						Tools: &struct{}{},
					},
					ServerInfo: info{
						Name:    "tabula",
						Version: "0.1",
					},
				}
				if err := writeResponse(out, resp); err != nil {
					return fmt.Errorf("writing response: %w", err)
				}
			} else {
				logger.Error("initialize request missing id", "request", req)
			}
		case "notifications/initialized":
		case "tools/list":
			if len(req.ID) != 0 {
				resp.ID = req.ID
				resp.Result = listToolsResult{Tools: tools}
				if err := writeResponse(out, resp); err != nil {
					return fmt.Errorf("writing response: %w", err)
				}
			}
		case "tools/call":
			if len(req.ID) != 0 {
				var params toolCallParams
				if err := json.Unmarshal(req.Params, &params); err != nil {
					if err := writeErrorResponse(out, req.ID, -32602, "invalid params"); err != nil {
						return fmt.Errorf("writing response: %w", err)
					}
					continue
				}
				switch params.Name {
				case "get_current_time":
					resp.ID = req.ID
					n := now()
					tz, _ := n.Zone()
					text, err := json.Marshal(map[string]string{
						"now":        n.Format(store.TimeFormat),
						"weekday":    n.Weekday().String(),
						"timezone":   tz,
						"utc_offset": n.Format("-0700"),
					})
					if err != nil {
						if err := writeErrorResponse(out, req.ID, -32603, "failed to marshal result"); err != nil {
							return fmt.Errorf("writing response: %w", err)
						}
						continue
					}
					resp.Result = map[string][]toolCallResult{
						"content": {
							toolCallResult{
								Type: "text",
								Text: string(text),
							},
						},
					}
					if err := writeResponse(out, resp); err != nil {
						return fmt.Errorf("writing response: %w", err)
					}
				default:
					if err := writeErrorResponse(out, req.ID, -32602, "unknown tool"); err != nil {
						return fmt.Errorf("writing response: %w", err)
					}
				}
			}
		case "ping":
			if len(req.ID) != 0 {
				if err := writeResponse(out, response{
					JSONRPC: "2.0",
					ID:      req.ID,
					Result:  struct{}{},
				}); err != nil {
					return fmt.Errorf("writing response: %w", err)
				}
			}
		default:
			if len(req.ID) != 0 {
				if err := writeErrorResponse(out, req.ID, -32601, "unknown method"); err != nil {
					return fmt.Errorf("writing response: %w", err)
				}
			}
		}
	}
	return scanner.Err()
}

func writeResponse(out io.Writer, resp response) error {
	return json.NewEncoder(out).Encode(resp)
}

func writeErrorResponse(out io.Writer, id json.RawMessage, code int, message string) error {
	resp := response{
		JSONRPC: "2.0",
		ID:      id,
		Error: &rpcError{
			Code:    code,
			Message: message,
		},
	}
	return json.NewEncoder(out).Encode(resp)
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := serve(context.Background(), time.Now, os.Stdin, os.Stdout, logger); err != nil {
		fmt.Fprintln(os.Stderr, "tabula-mcp:", err)
		os.Exit(1)
	}
}
