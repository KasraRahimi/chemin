package middlewares

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/KasraRahimi/chemin"
)

// LogField selects which information to include in each request log line.
// A LogField can hold one field or a set of them. Fields are always logged
// in the order they are declared below, whatever order they were chosen in.
//
// The simplest way to choose fields is to start from a preset
// (MinimalLogFields, DefaultLogFields or AllLogFields) and adjust it, or to
// list the fields you want with LogFields:
//
//	DefaultLogFields                                  // the presets as they are
//	DefaultLogFields.With(LogUserAgent)               // a preset plus a field
//	DefaultLogFields.Without(LogRemoteAddr)           // a preset minus a field
//	LogFields(LogMethod, LogPath, LogStatus)          // exactly these fields
//
// A LogField is a bit set, so the bitwise operators work too:
// LogMethod | LogPath is the same as LogFields(LogMethod, LogPath), and
// f &^ LogPath is the same as f.Without(LogPath).
type LogField uint32

const (
	// LogMethod logs the HTTP method, as "method" (e.g. "GET").
	LogMethod LogField = 1 << iota

	// LogPath logs the URL path without the query string, as "path"
	// (e.g. "/users/42").
	LogPath

	// LogPattern logs the route pattern that matched, as "pattern"
	// (e.g. "GET /users/{id}"). Unlike the path it does not vary with IDs,
	// so it is useful for grouping logs by route. It is empty when no route
	// matched, and only filled in when Logger wraps the router, as it does
	// with Chemin.Use or on a group.
	LogPattern

	// LogQuery logs the raw query string, as "query" (e.g. "page=2&sort=asc").
	// Query strings sometimes carry tokens or personal data; only enable this
	// if yours don't.
	LogQuery

	// LogStatus logs the response status code, as "status" (e.g. 200).
	LogStatus

	// LogBytes logs the number of response body bytes written, as "bytes".
	LogBytes

	// LogDuration logs how long the handler took, as "duration".
	LogDuration

	// LogRemoteAddr logs the client's address, as "remote" (e.g.
	// "203.0.113.7:51234"). Behind a proxy or load balancer this is the
	// proxy's address, not the client's.
	LogRemoteAddr

	// LogHost logs the Host the request was sent to, as "host".
	LogHost

	// LogProto logs the protocol version, as "proto" (e.g. "HTTP/1.1").
	LogProto

	// LogUserAgent logs the User-Agent request header, as "user_agent".
	LogUserAgent

	// LogReferer logs the Referer request header, as "referer".
	LogReferer

	logFieldEnd // one past the last field; keep it last
)

// Presets of fields to log. Use one as it is, or adjust it with With and
// Without.
const (
	// MinimalLogFields logs what was asked and how it went: method, path
	// and status.
	MinimalLogFields = LogMethod | LogPath | LogStatus

	// DefaultLogFields are the fields DefaultLogger logs: method, path,
	// status, bytes, duration and remote address.
	DefaultLogFields = MinimalLogFields | LogBytes | LogDuration | LogRemoteAddr

	// AllLogFields logs every field. It includes LogQuery; see the warning
	// there before using it.
	AllLogFields = logFieldEnd - 1
)

// LogFields returns a set holding exactly the given fields.
//
//	LogFields(LogMethod, LogPath, LogStatus)
func LogFields(fields ...LogField) LogField {
	var set LogField
	for _, f := range fields {
		set |= f
	}
	return set
}

// With returns f with the given fields added. Fields already in f are kept.
//
//	DefaultLogFields.With(LogUserAgent, LogReferer)
func (f LogField) With(fields ...LogField) LogField {
	return f | LogFields(fields...)
}

// Without returns f with the given fields removed. Fields not in f are
// ignored.
//
//	DefaultLogFields.Without(LogRemoteAddr)
func (f LogField) Without(fields ...LogField) LogField {
	return f &^ LogFields(fields...)
}

// Has reports whether f includes every field in field.
func (f LogField) Has(field LogField) bool {
	return f&field == field
}

var logFieldNames = [...]string{
	"LogMethod", "LogPath", "LogPattern", "LogQuery", "LogStatus", "LogBytes",
	"LogDuration", "LogRemoteAddr", "LogHost", "LogProto", "LogUserAgent", "LogReferer",
}

// String lists the fields in f by name, such as "LogMethod|LogPath", so a
// set prints readably. An empty set prints as "LogField(0)".
func (f LogField) String() string {
	if f == 0 {
		return "LogField(0)"
	}
	var names []string
	for i, name := range logFieldNames {
		if f.Has(1 << i) {
			names = append(names, name)
		}
	}
	if rest := f &^ AllLogFields; rest != 0 {
		names = append(names, fmt.Sprintf("LogField(%#x)", uint32(rest)))
	}
	return strings.Join(names, "|")
}

// LoggerConfig configures the middleware returned by Logger.
// Every field is optional; the zero value of each is described with it.
type LoggerConfig struct {
	// Logger is the slog.Logger to write to. If nil, slog.Default() is used,
	// looked up on each request so later calls to slog.SetDefault apply.
	Logger *slog.Logger

	// Message is the log message of each line. If empty, "request" is used.
	Message string

	// Fields selects what each line includes, such as DefaultLogFields or
	// LogFields(LogMethod, LogStatus); see LogField for the choices and how
	// to combine them. If zero, lines carry only the message and any Headers.
	Fields LogField

	// Headers lists request headers to log, such as "X-Request-Id". They are
	// logged in a "headers" group, keyed by the names given here. Headers
	// missing from a request are left out. Avoid secrets such as
	// Authorization or Cookie.
	Headers []string

	// Level picks the log level from the response status. If nil, 5xx
	// statuses are logged at Error, 4xx at Warn and everything else at Info.
	Level func(status int) slog.Level

	// Skip, if set, is called before each request; when it returns true the
	// request is not logged. Use it to silence noisy routes such as health
	// checks.
	Skip func(r *http.Request) bool
}

// Logger returns a middleware that logs one line per request, as cfg
// describes. For sensible defaults without any configuration, use
// DefaultLogger.
//
//	ch.Use(middlewares.Logger(middlewares.LoggerConfig{
//		Fields:  middlewares.DefaultLogFields.With(middlewares.LogPattern),
//		Headers: []string{"X-Request-Id"},
//		Skip:    func(r *http.Request) bool { return r.URL.Path == "/health" },
//	}))
func Logger(cfg LoggerConfig) chemin.Middleware {
	if cfg.Message == "" {
		cfg.Message = "request"
	}
	if cfg.Level == nil {
		cfg.Level = levelByStatus
	}
	cfg.Headers = append([]string(nil), cfg.Headers...) // the caller may reuse its slice

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if cfg.Skip != nil && cfg.Skip(r) {
				next.ServeHTTP(w, r)
				return
			}

			start := time.Now()
			rw := wrap(w)
			next.ServeHTTP(rw, r)
			duration := time.Since(start)

			logger := cfg.Logger
			if logger == nil {
				logger = slog.Default()
			}
			status := rw.statusCode()
			level := cfg.Level(status)
			if !logger.Enabled(r.Context(), level) {
				return
			}

			logger.LogAttrs(r.Context(), level, cfg.Message,
				requestAttrs(cfg, r, rw, status, duration)...)
		})
	}
}

// DefaultLogger logs one line per request to slog.Default(), with the
// DefaultLogFields: method, path, status, bytes, duration and remote
// address. 5xx responses are logged at Error, 4xx at Warn, the rest at Info.
// To change any of this, use Logger instead.
//
//	ch.Use(middlewares.DefaultLogger)
func DefaultLogger(next http.Handler) http.Handler {
	return defaultLogger(next)
}

var defaultLogger = Logger(LoggerConfig{Fields: DefaultLogFields})

func levelByStatus(status int) slog.Level {
	switch {
	case status >= 500:
		return slog.LevelError
	case status >= 400:
		return slog.LevelWarn
	default:
		return slog.LevelInfo
	}
}

func requestAttrs(cfg LoggerConfig, r *http.Request, rw *responseWriter, status int, duration time.Duration) []slog.Attr {
	f := cfg.Fields
	attrs := make([]slog.Attr, 0, 13)

	if f.Has(LogMethod) {
		attrs = append(attrs, slog.String("method", r.Method))
	}
	if f.Has(LogPath) {
		attrs = append(attrs, slog.String("path", r.URL.Path))
	}
	if f.Has(LogPattern) {
		attrs = append(attrs, slog.String("pattern", r.Pattern))
	}
	if f.Has(LogQuery) {
		attrs = append(attrs, slog.String("query", r.URL.RawQuery))
	}
	if f.Has(LogStatus) {
		attrs = append(attrs, slog.Int("status", status))
	}
	if f.Has(LogBytes) {
		attrs = append(attrs, slog.Int("bytes", rw.bytes))
	}
	if f.Has(LogDuration) {
		attrs = append(attrs, slog.Duration("duration", duration))
	}
	if f.Has(LogRemoteAddr) {
		attrs = append(attrs, slog.String("remote", r.RemoteAddr))
	}
	if f.Has(LogHost) {
		attrs = append(attrs, slog.String("host", r.Host))
	}
	if f.Has(LogProto) {
		attrs = append(attrs, slog.String("proto", r.Proto))
	}
	if f.Has(LogUserAgent) {
		attrs = append(attrs, slog.String("user_agent", r.UserAgent()))
	}
	if f.Has(LogReferer) {
		attrs = append(attrs, slog.String("referer", r.Referer()))
	}

	var headers []any
	for _, name := range cfg.Headers {
		if v := r.Header.Get(name); v != "" {
			headers = append(headers, slog.String(name, v))
		}
	}
	if len(headers) > 0 {
		attrs = append(attrs, slog.Group("headers", headers...))
	}

	return attrs
}
