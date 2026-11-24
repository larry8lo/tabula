package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLogRequests(t *testing.T) {
	tests := []struct {
		name       string
		handler    http.HandlerFunc
		wantStatus int
	}{
		{"explicit status", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }, 418},
		{"implicit 200 from Write", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hi")) }, 200},
		{"no write at all", func(w http.ResponseWriter, r *http.Request) {}, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, nil))
			h := logRequests(logger, tt.handler)
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/tasks?x=1", nil))

			var entry struct {
				Msg    string `json:"msg"`
				Method string `json:"method"`
				Path   string `json:"path"`
				Status int    `json:"status"`
			}
			if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
				t.Fatalf("log is not one JSON line: %v\n%s", err, buf.String())
			}
			if entry.Msg != "request" || entry.Method != "POST" ||
				entry.Path != "/api/tasks" || entry.Status != tt.wantStatus {
				t.Errorf("log entry = %+v, want POST /api/tasks status %d", entry, tt.wantStatus)
			}
		})
	}
}
