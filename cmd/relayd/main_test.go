package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestNewLogHandlerJSON(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	handler, err := newLogHandler(&buf, "json", slog.LevelInfo)
	if err != nil {
		t.Fatalf("newLogHandler json: %v", err)
	}
	log := slog.New(handler)
	log.Debug("filtered out")
	log.Info("request", "request_id", "req-1", "status", 200)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("JSON log lines = %d, want 1 (body %q)", len(lines), buf.String())
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("log line is not JSON: %v (line %q)", err, lines[0])
	}
	if entry["msg"] != "request" || entry["level"] != "INFO" {
		t.Fatalf("unexpected JSON log fields: %+v", entry)
	}
	if entry["request_id"] != "req-1" || entry["status"] != float64(200) {
		t.Fatalf("JSON log attrs = %+v, want request_id and status", entry)
	}
	if _, ok := entry["time"]; !ok {
		t.Fatalf("JSON log missing time field: %+v", entry)
	}
}

func TestNewLogHandlerTextAndUnknown(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	handler, err := newLogHandler(&buf, "text", slog.LevelInfo)
	if err != nil {
		t.Fatalf("newLogHandler text: %v", err)
	}
	slog.New(handler).Info("request", "request_id", "req-2")
	if out := buf.String(); !strings.Contains(out, "msg=request") || !strings.Contains(out, "request_id=req-2") {
		t.Fatalf("text log output = %q, want key=value attrs", out)
	}

	buf.Reset()
	handler, err = newLogHandler(&buf, "", slog.LevelWarn)
	if err != nil {
		t.Fatalf("newLogHandler default: %v", err)
	}
	slog.New(handler).Info("hidden")
	if buf.Len() != 0 {
		t.Fatalf("info log passed warn level filter: %q", buf.String())
	}

	if _, err := newLogHandler(&buf, "xml", slog.LevelInfo); err == nil {
		t.Fatal("newLogHandler xml succeeded, want error")
	}
}
