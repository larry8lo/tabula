package main

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestServe(t *testing.T) {
	// Test cases for the serve function

	tests := []struct {
		name        string
		inputs      []string
		wantOutputs []string
	}{
		{
			name:        "initialize nominal",
			inputs:      []string{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"tabula","version":"0.1"}}}`},
			wantOutputs: []string{`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"tabula","version":"0.1"}}}`},
		},
		{
			name:        "notifications/initialized nominal",
			inputs:      []string{`{"jsonrpc":"2.0","method":"notifications/initialized"}`},
			wantOutputs: []string{},
		},
		{
			name:        "tools/list nominal",
			inputs:      []string{`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`},
			wantOutputs: []string{`{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"get_current_time","description":"Current local date, time, weekday and timezone on the machine running Tabula. Use this before computing relative due dates.","inputSchema":{"type":"object","properties":{}}}]}}`},
		},
		{
			name:        "tools/call nominal",
			inputs:      []string{`{"jsonrpc":"2.0","id":"abc","method":"tools/call","params":{"name":"get_current_time","arguments":{}}}`},
			wantOutputs: []string{`{"jsonrpc":"2.0","id":"abc","result":{"content":[{"type":"text","text":"{\"now\":\"2026-12-15T21:37\",\"timezone\":\"PST\",\"utc_offset\":\"-0800\",\"weekday\":\"Tuesday\"}"}]}}`},
		},
		{
			name:        "unknown method",
			inputs:      []string{`{"jsonrpc":"2.0","id":3,"method":"unknown_method"}`},
			wantOutputs: []string{`{"jsonrpc":"2.0","id":3,"error":{"code":-32601,"message":"unknown method"}}`},
		},
		{
			name:        "unknown notification method",
			inputs:      []string{`{"jsonrpc":"2.0","method":"unknown_notification"}`},
			wantOutputs: []string{},
		},
		{
			name:        "ping",
			inputs:      []string{`{"jsonrpc":"2.0","id":4,"method":"ping"}`},
			wantOutputs: []string{`{"jsonrpc":"2.0","id":4,"result":{}}`},
		},
		{
			name: "invalid JSON",
			inputs: []string{
				`{"jsonrpc":"2.0","id":5,"method":"tools/call"`,
				`{"jsonrpc":"2.0","id":4,"method":"ping"}`},
			wantOutputs: []string{
				`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"invalid request"}}`,
				`{"jsonrpc":"2.0","id":4,"result":{}}`},
		},
		{
			name:        "unknown tool",
			inputs:      []string{`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"unknown_tool","arguments":{}}}`},
			wantOutputs: []string{`{"jsonrpc":"2.0","id":6,"error":{"code":-32602,"message":"unknown tool"}}`},
		},
		{
			name:        "tools/call with wrong param type",
			inputs:      []string{`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":42}}`},
			wantOutputs: []string{`{"jsonrpc":"2.0","id":6,"error":{"code":-32602,"message":"invalid params"}}`},
			// "name" is a number, but toolCallParams.Name is a string → *json.UnmarshalTypeError
		},
		{
			name:        "tools/call with params not an object",
			inputs:      []string{`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":"get_current_time"}`},
			wantOutputs: []string{`{"jsonrpc":"2.0","id":7,"error":{"code":-32602,"message":"invalid params"}}`},
			// a JSON string can't decode into a struct
		},
		{
			name:        "tools/call without params",
			inputs:      []string{`{"jsonrpc":"2.0","id":8,"method":"tools/call"}`},
			wantOutputs: []string{`{"jsonrpc":"2.0","id":8,"error":{"code":-32602,"message":"invalid params"}}`},
			// req.Params is empty, and json.Unmarshal of empty input fails ("unexpected end of JSON input")
		},
		{
			name: "full sequence",
			inputs: []string{
				`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"tabula","version":"0.1"}}}`,
				`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
				`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
				`{"jsonrpc":"2.0","id":"abc","method":"tools/call","params":{"name":"get_current_time","arguments":{}}}`,
				`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
			},
			wantOutputs: []string{
				`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"tabula","version":"0.1"}}}`,
				`{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"get_current_time","description":"Current local date, time, weekday and timezone on the machine running Tabula. Use this before computing relative due dates.","inputSchema":{"type":"object","properties":{}}}]}}`,
				`{"jsonrpc":"2.0","id":"abc","result":{"content":[{"type":"text","text":"{\"now\":\"2026-12-15T21:37\",\"timezone\":\"PST\",\"utc_offset\":\"-0800\",\"weekday\":\"Tuesday\"}"}]}}`,
				`{"jsonrpc":"2.0","id":3,"result":{}}`,
			},
		},
	}

	nowFn := func() time.Time {
		// Fixed time for testing
		tz, _ := time.LoadLocation("America/Los_Angeles")
		return time.Date(2026, 12, 15, 21, 37, 0, 0, tz)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runServe(t, nowFn, tt.inputs, tt.wantOutputs, logger)
		})
	}
}

func runServe(t *testing.T, nowFn func() time.Time, inputs []string, wantOutputs []string, logger *slog.Logger) {
	t.Helper()
	input := strings.NewReader(strings.Join(inputs, "\n"))
	output := &strings.Builder{}
	done := make(chan error, 1)
	go func() {
		done <- serve(t.Context(), nowFn, input, output, logger)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not return; probably looping on bad input")
	}
	gots := splitLines(output.String())
	if len(gots) != len(wantOutputs) {
		t.Fatalf("expected %d output lines, got %d (lines: %v)", len(wantOutputs), len(gots), gots)
	}
	for i, want := range wantOutputs {
		assertJSONEqual(t, gots[i], want)
	}
}

func splitLines(s string) []string {
	scanner := bufio.NewScanner(strings.NewReader(s))
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024) // allow lines up to 10 MB
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines
}

// assertJSONEqual fails the test if got and want aren't the same JSON value,
// ignoring object key order and whitespace.
func assertJSONEqual(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("got is not valid JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want is not valid JSON: %v\n%s", err, want)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("JSON mismatch\n got: %s\nwant: %s", got, want)
	}
}
