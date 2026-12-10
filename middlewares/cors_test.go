package middlewares

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// serve runs one request through CORS(cfg) in front of a mux with a single
// GET /items route, as Chemin.Use would.
func serve(t *testing.T, h http.Handler, method, origin string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/items", nil)
	if origin != "" {
		req.Header.Set(HeaderOrigin, origin)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func corsApp(cfg CORSConfig) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items", ok)
	return CORS(cfg)(mux)
}

func preflightHeaders(method, headers string) map[string]string {
	h := map[string]string{HeaderAccessControlRequestMethod: method}
	if headers != "" {
		h[HeaderAccessControlRequestHeaders] = headers
	}
	return h
}

func TestCORSActualRequest(t *testing.T) {
	app := corsApp(CORSConfig{
		AllowedOrigins: []string{"https://example.com/", "https://*.example.org"},
		ExposedHeaders: []string{HeaderLocation, HeaderXTotalCount},
	})

	tests := []struct {
		origin  string
		allowed bool
	}{
		{"https://example.com", true}, // trailing slash in config is ignored
		{"HTTPS://Example.com", true}, // case-insensitive
		{"https://api.example.org", true},
		{"https://a.b.example.org", true},
		{"https://example.org", false}, // wildcard needs a subdomain
		{"http://example.com", false},  // scheme must match
		{"https://example.com.evil.com", false},
		{"https://evilexample.com", false},
	}
	for _, tt := range tests {
		rec := serve(t, app, http.MethodGet, tt.origin, nil)
		if rec.Code != 200 || rec.Body.String() != "ok" {
			t.Errorf("%s: request not served: %d %q", tt.origin, rec.Code, rec.Body.String())
		}
		got := rec.Header().Get(HeaderAccessControlAllowOrigin)
		if tt.allowed && (got != tt.origin || rec.Header().Get(HeaderAccessControlExposeHeaders) != "Location, X-Total-Count") {
			t.Errorf("%s: want allowed, got headers %v", tt.origin, rec.Header())
		}
		if !tt.allowed && got != "" {
			t.Errorf("%s: want not allowed, got Allow-Origin %q", tt.origin, got)
		}
		if rec.Header().Get(HeaderVary) != HeaderOrigin {
			t.Errorf("%s: Vary = %q, want Origin", tt.origin, rec.Header().Get(HeaderVary))
		}
	}

	// Same-origin and non-browser requests are served untouched, apart from Vary.
	rec := serve(t, app, http.MethodGet, "", nil)
	if rec.Body.String() != "ok" || rec.Header().Get(HeaderAccessControlAllowOrigin) != "" ||
		rec.Header().Get(HeaderVary) != HeaderOrigin {
		t.Errorf("no Origin: unexpected response %d %v", rec.Code, rec.Header())
	}
}

func TestCORSPreflight(t *testing.T) {
	app := corsApp(CORSConfig{
		AllowedOrigins:   []string{"https://example.com"},
		AllowedMethods:   []string{"get", http.MethodPost},
		AllowedHeaders:   []string{HeaderContentType, HeaderXCSRFToken},
		AllowCredentials: true,
		MaxAge:           90 * time.Minute,
	})

	rec := serve(t, app, http.MethodOptions, "https://example.com", preflightHeaders("POST", "content-type"))
	h := rec.Header()
	want := map[string]string{
		HeaderAccessControlAllowOrigin:      "https://example.com",
		HeaderAccessControlAllowCredentials: "true",
		HeaderAccessControlAllowMethods:     "GET, POST",
		HeaderAccessControlAllowHeaders:     "Content-Type, X-Csrf-Token",
		HeaderAccessControlMaxAge:           "5400",
	}
	for k, v := range want {
		if h.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, h.Get(k), v)
		}
	}
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Errorf("preflight answered %d %q, want empty 204", rec.Code, rec.Body.String())
	}
	if vary := h.Values(HeaderVary); !slices.Equal(vary, []string{HeaderOrigin, HeaderAccessControlRequestMethod, HeaderAccessControlRequestHeaders}) {
		t.Errorf("Vary = %v", vary)
	}

	// A disallowed origin gets an answer without CORS headers, so the
	// browser blocks the actual request.
	rec = serve(t, app, http.MethodOptions, "https://evil.com", preflightHeaders("POST", ""))
	if rec.Code != http.StatusNoContent || rec.Header().Get(HeaderAccessControlAllowOrigin) != "" ||
		rec.Header().Get(HeaderAccessControlAllowMethods) != "" {
		t.Errorf("disallowed preflight: %d %v", rec.Code, rec.Header())
	}

	// An OPTIONS request that isn't a preflight goes to the router.
	rec = serve(t, app, http.MethodOptions, "https://example.com", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("plain OPTIONS: status %d, want the router's 405", rec.Code)
	}
}

func TestCORSAllowAllReflects(t *testing.T) {
	app := corsApp(CORSConfig{
		AllowedOrigins:   []string{"https://example.com"},
		AllowedMethods:   []string{AllowAll},
		AllowedHeaders:   []string{AllowAll},
		AllowCredentials: true,
	})
	rec := serve(t, app, http.MethodOptions, "https://example.com", preflightHeaders("PURGE", "X-Custom, Content-Type"))
	h := rec.Header()
	if h.Get(HeaderAccessControlAllowMethods) != "PURGE" || h.Get(HeaderAccessControlAllowHeaders) != "X-Custom, Content-Type" {
		t.Errorf("AllowAll did not echo the preflight: %v", h)
	}
	if h.Get(HeaderAccessControlMaxAge) != "" {
		t.Errorf("Max-Age sent with MaxAge zero: %q", h.Get(HeaderAccessControlMaxAge))
	}
}

func TestDefaultCORS(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items", ok)
	app := DefaultCORS(mux)

	rec := serve(t, app, http.MethodGet, "https://anything.dev", nil)
	h := rec.Header()
	if h.Get(HeaderAccessControlAllowOrigin) != "*" || h.Get(HeaderAccessControlAllowCredentials) != "" ||
		h.Get(HeaderVary) != "" || rec.Body.String() != "ok" {
		t.Errorf("actual request: %v", h)
	}

	rec = serve(t, app, http.MethodOptions, "https://anything.dev", preflightHeaders("DELETE", "Authorization"))
	h = rec.Header()
	if h.Get(HeaderAccessControlAllowOrigin) != "*" ||
		h.Get(HeaderAccessControlAllowMethods) != strings.Join(DefaultCORSMethods, ", ") ||
		h.Get(HeaderAccessControlAllowHeaders) != strings.Join(DefaultCORSHeaders, ", ") ||
		h.Get(HeaderAccessControlMaxAge) != "3600" {
		t.Errorf("preflight: %v", h)
	}
}

func TestCORSOriginFunc(t *testing.T) {
	app := corsApp(CORSConfig{
		AllowedOrigins: []string{"https://listed.com"},
		AllowOriginFunc: func(r *http.Request, origin string) bool {
			return strings.HasSuffix(origin, ".localhost:3000")
		},
	})
	for origin, allowed := range map[string]bool{
		"https://listed.com":        true,
		"http://app.localhost:3000": true,
		"http://app.localhost:3001": false,
	} {
		got := serve(t, app, http.MethodGet, origin, nil).Header().Get(HeaderAccessControlAllowOrigin)
		if (got == origin) != allowed {
			t.Errorf("%s: Allow-Origin %q, allowed should be %v", origin, got, allowed)
		}
	}
}

func TestCORSPrivateNetworkAndOptions(t *testing.T) {
	var reachedNext bool
	h := CORS(CORSConfig{
		AllowedOrigins:       []string{AllowAll},
		AllowPrivateNetwork:  true,
		PreflightPassthrough: true,
		ExposedHeaders:       []string{AllowAll},
		MaxAge:               -1,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reachedNext = true
		w.WriteHeader(http.StatusOK)
	}))

	headers := preflightHeaders("GET", "")
	headers[HeaderAccessControlRequestPrivateNetwork] = "true"
	rec := serve(t, h, http.MethodOptions, "https://public.site", headers)
	if !reachedNext || rec.Code != http.StatusOK {
		t.Errorf("passthrough: reached next %v, status %d", reachedNext, rec.Code)
	}
	if rec.Header().Get(HeaderAccessControlAllowPrivateNetwork) != "true" || rec.Header().Get(HeaderAccessControlMaxAge) != "0" {
		t.Errorf("preflight headers: %v", rec.Header())
	}

	rec = serve(t, h, http.MethodGet, "https://public.site", nil)
	if rec.Header().Get(HeaderAccessControlExposeHeaders) != "*" {
		t.Errorf("Expose-Headers = %q, want *", rec.Header().Get(HeaderAccessControlExposeHeaders))
	}
}

func TestCORSPreflightStatus(t *testing.T) {
	app := corsApp(CORSConfig{AllowedOrigins: []string{AllowAll}, PreflightStatus: http.StatusOK})
	if rec := serve(t, app, http.MethodOptions, "https://a.com", preflightHeaders("GET", "")); rec.Code != http.StatusOK {
		t.Errorf("status %d, want 200", rec.Code)
	}
}

func TestCORSConfigPanics(t *testing.T) {
	tests := map[string]CORSConfig{
		"no origins":            {},
		"no scheme":             {AllowedOrigins: []string{"example.com"}},
		"two wildcards":         {AllowedOrigins: []string{"https://*.*.example.com"}},
		"any origin with creds": {AllowedOrigins: []string{AllowAll}, AllowCredentials: true},
		"any exposed with creds": {
			AllowedOrigins: []string{"https://example.com"}, ExposedHeaders: []string{AllowAll}, AllowCredentials: true,
		},
	}
	for name, cfg := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				msg, _ := recover().(string)
				if !strings.HasPrefix(msg, "middlewares: CORS: ") {
					t.Errorf("recovered %q, want a CORS config panic", msg)
				}
			}()
			CORS(cfg)
		})
	}

	// "null" is a valid origin without a scheme.
	CORS(CORSConfig{AllowedOrigins: []string{"null"}})
}
