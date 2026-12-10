package middlewares

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KasraRahimi/chemin/respond"
)

// captureLogs points slog.Default at a JSON buffer for the test's duration.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func decodeLogs(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var entries []map[string]any
	for line := range strings.Lines(buf.String()) {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("bad log line %q: %v", line, err)
		}
		entries = append(entries, e)
	}
	return entries
}

func TestDefaultLogger(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		status  int
		bytes   int
		level   string
	}{
		{"implicit 200", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hello")) }, 200, 5, "INFO"},
		{"empty handler", func(w http.ResponseWriter, r *http.Request) {}, 200, 0, "INFO"},
		{"404", http.NotFound, 404, len("404 page not found\n"), "WARN"},
		{"500", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }, 500, 0, "ERROR"},
		{"early hints then 201", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusCreated)
		}, 201, 0, "INFO"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := captureLogs(t)
			req := httptest.NewRequest(http.MethodGet, "/things?x=1", nil)
			DefaultLogger(tt.handler).ServeHTTP(httptest.NewRecorder(), req)

			logs := decodeLogs(t, buf)
			if len(logs) != 1 {
				t.Fatalf("got %d log lines, want 1", len(logs))
			}
			e := logs[0]
			if e["level"] != tt.level || e["method"] != "GET" || e["path"] != "/things" ||
				e["status"] != float64(tt.status) || e["bytes"] != float64(tt.bytes) {
				t.Errorf("unexpected log entry: %v", e)
			}
		})
	}
}

func TestRecovererSends500(t *testing.T) {
	buf := captureLogs(t)
	h := Recoverer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	var body respond.ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Code != "server_error" {
		t.Errorf("body = %q, err = %v", rec.Body.String(), err)
	}

	logs := decodeLogs(t, buf)
	if len(logs) != 1 || logs[0]["panic"] != "boom" || !strings.Contains(logs[0]["stack"].(string), "recoverer.go") {
		t.Errorf("unexpected logs: %v", logs)
	}
}

func TestRecovererAbortsStartedResponse(t *testing.T) {
	captureLogs(t)
	h := Recoverer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("partial"))
		panic("boom")
	}))
	defer func() {
		if rec := recover(); rec != http.ErrAbortHandler {
			t.Errorf("recovered %v, want http.ErrAbortHandler", rec)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

func TestRecovererPassesErrAbortHandler(t *testing.T) {
	buf := captureLogs(t)
	h := Recoverer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer func() {
		if rec := recover(); rec != http.ErrAbortHandler {
			t.Errorf("recovered %v, want http.ErrAbortHandler", rec)
		}
		if buf.Len() != 0 {
			t.Errorf("logged %q, want nothing", buf.String())
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

func TestLoggerThenRecovererLogs500(t *testing.T) {
	buf := captureLogs(t)
	h := DefaultLogger(Recoverer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	logs := decodeLogs(t, buf)
	if len(logs) != 2 || logs[1]["msg"] != "request" || logs[1]["status"] != float64(500) {
		t.Errorf("unexpected logs: %v", logs)
	}
}

func TestResponseControllerFlushes(t *testing.T) {
	h := DefaultLogger(Recoverer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("Flush through wrappers: %v", err)
		}
	})))
	captureLogs(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !rec.Flushed {
		t.Error("recorder was not flushed")
	}
}
