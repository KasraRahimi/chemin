package middlewares

import (
	"bytes"
	"log/slog"
	"math/bits"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
)

func ok(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }

func TestLoggerFieldsAreOptIn(t *testing.T) {
	buf := captureLogs(t)
	h := Logger(LoggerConfig{Fields: LogFields(LogMethod, LogQuery, LogUserAgent)})(http.HandlerFunc(ok))
	req := httptest.NewRequest(http.MethodGet, "/x?page=2", nil)
	req.Header.Set("User-Agent", "tester")
	h.ServeHTTP(httptest.NewRecorder(), req)

	logs := decodeLogs(t, buf)
	if len(logs) != 1 {
		t.Fatalf("got %d log lines, want 1", len(logs))
	}
	var keys []string
	for k := range logs[0] {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	want := []string{"level", "method", "msg", "query", "time", "user_agent"}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("keys = %v, want %v", keys, want)
	}
	if logs[0]["msg"] != "request" || logs[0]["query"] != "page=2" || logs[0]["user_agent"] != "tester" {
		t.Errorf("unexpected entry: %v", logs[0])
	}
}

func TestLoggerConfig(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := Logger(LoggerConfig{
		Logger:  logger,
		Message: "http",
		Fields:  LogStatus,
		Headers: []string{"X-Request-Id", "X-Missing"},
		Level:   func(int) slog.Level { return slog.LevelDebug },
	})(http.HandlerFunc(ok))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-Id", "abc")
	h.ServeHTTP(httptest.NewRecorder(), req)

	logs := decodeLogs(t, &buf)
	if len(logs) != 1 {
		t.Fatalf("got %d log lines, want 1", len(logs))
	}
	e := logs[0]
	headers, _ := e["headers"].(map[string]any)
	if e["msg"] != "http" || e["level"] != "DEBUG" || e["status"] != float64(200) ||
		!reflect.DeepEqual(headers, map[string]any{"X-Request-Id": "abc"}) {
		t.Errorf("unexpected entry: %v", e)
	}
}

func TestLoggerSkip(t *testing.T) {
	buf := captureLogs(t)
	h := Logger(LoggerConfig{
		Fields: DefaultLogFields,
		Skip:   func(r *http.Request) bool { return r.URL.Path == "/health" },
	})(http.HandlerFunc(ok))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Body.String() != "ok" {
		t.Errorf("skipped request was not served: %q", rec.Body.String())
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/other", nil))

	logs := decodeLogs(t, buf)
	if len(logs) != 1 || logs[0]["path"] != "/other" {
		t.Errorf("unexpected logs: %v", logs)
	}
}

func TestLoggerPatternFromMux(t *testing.T) {
	buf := captureLogs(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", ok)
	h := Logger(LoggerConfig{Fields: LogPath | LogPattern})(mux)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/users/42", nil))

	logs := decodeLogs(t, buf)
	if len(logs) != 1 || logs[0]["path"] != "/users/42" || logs[0]["pattern"] != "GET /users/{id}" {
		t.Errorf("unexpected logs: %v", logs)
	}
}

func TestLogFieldHelpers(t *testing.T) {
	tests := []struct {
		name string
		got  LogField
		want LogField
	}{
		{"LogFields", LogFields(LogMethod, LogPath), LogMethod | LogPath},
		{"LogFields empty", LogFields(), 0},
		{"LogFields duplicate", LogFields(LogMethod, LogMethod), LogMethod},
		{"With", MinimalLogFields.With(LogHost, LogProto), MinimalLogFields | LogHost | LogProto},
		{"With existing", MinimalLogFields.With(LogMethod), MinimalLogFields},
		{"Without", DefaultLogFields.Without(LogRemoteAddr, LogBytes), DefaultLogFields &^ (LogRemoteAddr | LogBytes)},
		{"Without missing", MinimalLogFields.Without(LogQuery), MinimalLogFields},
		{"chained", DefaultLogFields.With(LogPattern).Without(LogRemoteAddr), (DefaultLogFields | LogPattern) &^ LogRemoteAddr},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %v, want %v", tt.name, tt.got, tt.want)
		}
	}

	if !DefaultLogFields.Has(LogStatus) || DefaultLogFields.Has(LogQuery) {
		t.Error("Has gives wrong answer for a single field")
	}
	if !DefaultLogFields.Has(MinimalLogFields) || MinimalLogFields.Has(DefaultLogFields) {
		t.Error("Has gives wrong answer for a set")
	}
	if !AllLogFields.Has(LogReferer) || AllLogFields.Has(logFieldEnd) {
		t.Errorf("AllLogFields = %v, want exactly every field", AllLogFields)
	}
}

func TestLogFieldString(t *testing.T) {
	tests := []struct {
		f    LogField
		want string
	}{
		{0, "LogField(0)"},
		{LogReferer, "LogReferer"},
		{MinimalLogFields, "LogMethod|LogPath|LogStatus"},
		{LogStatus | LogMethod, "LogMethod|LogStatus"},
		{LogPath | logFieldEnd, "LogPath|LogField(0x1000)"},
	}
	for _, tt := range tests {
		if got := tt.f.String(); got != tt.want {
			t.Errorf("LogField(%#x).String() = %q, want %q", uint32(tt.f), got, tt.want)
		}
	}

	// Every field needs a name; this fails if one is added without one.
	if n := bits.Len32(uint32(AllLogFields)); n != len(logFieldNames) {
		t.Errorf("%d fields but %d names in logFieldNames", n, len(logFieldNames))
	}
}
