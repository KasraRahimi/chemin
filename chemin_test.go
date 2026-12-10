package chemin_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KasraRahimi/chemin"
	"github.com/KasraRahimi/chemin/middlewares"
)

// tag is a middleware that records name in the X-Trace response header, so
// a test can see which middleware ran, and in what order.
func tag(name string) chemin.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("X-Trace", name)
			next.ServeHTTP(w, r)
		})
	}
}

// ok is a handler that records "h:name" in the X-Trace header.
func ok(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("X-Trace", "h:"+name)
	}
}

func serve(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func trace(rec *httptest.ResponseRecorder) string {
	return strings.Join(rec.Header().Values("X-Trace"), ",")
}

func TestMiddlewareScopes(t *testing.T) {
	ch := chemin.New(0)
	ch.Use(tag("global"))
	ch.Get("/{$}", ok("root"))
	ch.Get("/other", ok("other"))

	api := ch.Group("/api", tag("api"))
	api.Get("", ok("api"))
	api.Get("/users", ok("users"), tag("route"))

	v1 := api.Group("/v1", tag("v1"))
	v1.Get("/posts", ok("posts"))

	authed := api.With(tag("with"))
	authed.Post("/users", ok("create"))
	admin := authed.Group("/admin", tag("admin"))
	admin.Get("/stats", ok("stats"), tag("route"))

	tests := []struct {
		method, path string
		status       int
		trace        string
	}{
		{"GET", "/", 200, "global,h:root"},
		{"GET", "/other", 200, "global,h:other"},
		{"GET", "/nope", 404, "global"},
		{"GET", "/api", 200, "global,api,h:api"},
		{"GET", "/api/users", 200, "global,api,route,h:users"},
		{"POST", "/api/users", 200, "global,api,with,h:create"},
		{"GET", "/api/v1/posts", 200, "global,api,v1,h:posts"},
		{"GET", "/api/admin/stats", 200, "global,api,with,admin,route,h:stats"},
		// Group middleware also runs when no route matches.
		{"GET", "/api/nope", 404, "global,api"},
		{"DELETE", "/api/users", 405, "global,api"},
		{"GET", "/api/v1", 404, "global,api,v1"},
		{"GET", "/api/admin/nope", 404, "global,api,with,admin"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := serve(ch, tt.method, tt.path)
			if rec.Code != tt.status || trace(rec) != tt.trace {
				t.Errorf("got %d %q, want %d %q", rec.Code, trace(rec), tt.status, tt.trace)
			}
		})
	}

	if allow := serve(ch, "DELETE", "/api/users").Header().Get("Allow"); allow != "GET, HEAD, POST" {
		t.Errorf("Allow = %q, want the group's methods for /api/users", allow)
	}
}

func TestUseAppliesToEarlierRoutes(t *testing.T) {
	ch := chemin.New(0)
	ch.Get("/top", ok("top"))
	api := ch.Group("/api")
	api.Get("/x", ok("x"))
	w := api.With()
	w.Get("/y", ok("y"))

	ch.Use(tag("global"))
	api.Use(tag("api"))
	w.Use(tag("w"))

	child := w.With(tag("c"))
	child.Get("/z", ok("z"))
	w.Use(tag("w2")) // reaches routes made through child too

	tests := map[string]string{
		"/top":   "global,h:top",
		"/api/x": "global,api,h:x",
		"/api/y": "global,api,w,w2,h:y",
		"/api/z": "global,api,w,w2,c,h:z",
	}
	for path, want := range tests {
		if got := trace(serve(ch, "GET", path)); got != want {
			t.Errorf("GET %s: trace %q, want %q", path, got, want)
		}
	}
}

func TestCORSOnGroup(t *testing.T) {
	ch := chemin.New(0)
	ch.Post("/public", ok("public"))
	api := ch.Group("/api", middlewares.DefaultCORS)
	api.Post("/users", ok("users"))

	preflight := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodOptions, path, nil)
		req.Header.Set("Origin", "https://example.com")
		req.Header.Set("Access-Control-Request-Method", "POST")
		rec := httptest.NewRecorder()
		ch.ServeHTTP(rec, req)
		return rec
	}

	rec := preflight("/api/users")
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("preflight in group: %d, headers %v", rec.Code, rec.Header())
	}
	rec = preflight("/public")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("preflight outside group: %d, headers %v", rec.Code, rec.Header())
	}
}

func TestRoutePathsInGroup(t *testing.T) {
	ch := chemin.New(0)
	api := ch.Group("/api")
	api.Get("/{$}", ok("index")) // no "" route: /api redirects to /api/

	admin := api.Group("/admin")
	admin.Get("", ok("exact"))
	admin.Get("/", ok("subtree"))
	admin.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("X-Trace", "id:"+r.PathValue("id"))
	})

	tests := []struct {
		path   string
		status int
		trace  string
	}{
		{"/api/", 200, "h:index"},
		{"/api/admin", 200, "h:exact"},
		{"/api/admin/", 200, "h:subtree"},
		{"/api/admin/42", 200, "id:42"},
		{"/api/admin/42/deeper", 200, "h:subtree"},
	}
	for _, tt := range tests {
		rec := serve(ch, "GET", tt.path)
		if rec.Code != tt.status || trace(rec) != tt.trace {
			t.Errorf("GET %s: got %d %q, want %d %q", tt.path, rec.Code, trace(rec), tt.status, tt.trace)
		}
	}

	rec := serve(ch, "GET", "/api")
	if rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "/api/" {
		t.Errorf("GET /api: got %d to %q, want a redirect to /api/", rec.Code, rec.Header().Get("Location"))
	}
}

func TestWildcardPrefix(t *testing.T) {
	ch := chemin.New(0)
	readID := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("X-Trace", "mw:"+r.PathValue("id"))
			next.ServeHTTP(w, r)
		})
	}
	users := ch.Group("/users/{id}", readID)
	users.Get("/posts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("X-Trace", "h:"+r.PathValue("id"))
	})
	ch.Group("/users/new").Get("", ok("new")) // more specific sibling wins

	if got := trace(serve(ch, "GET", "/users/42/posts")); got != "mw:42,h:42" {
		t.Errorf("trace %q, want mw:42,h:42", got)
	}
	if got := trace(serve(ch, "GET", "/users/new")); got != "h:new" {
		t.Errorf("trace %q, want h:new", got)
	}
}

func TestRootCatchAllWithGroups(t *testing.T) {
	ch := chemin.New(0)
	ch.Get("/", ok("spa"))
	ch.Get("/{x}/y", ok("y"))
	ch.Group("/api").Get("/x", ok("x"))

	tests := []struct {
		path   string
		status int
		trace  string
	}{
		{"/anything", 200, "h:spa"},
		{"/foo/y", 200, "h:y"},
		{"/api/x", 200, "h:x"},
		{"/api/nope", 404, ""}, // the group owns /api/..., so not the catch-all
		{"/api/y", 404, ""},
	}
	for _, tt := range tests {
		rec := serve(ch, "GET", tt.path)
		if rec.Code != tt.status || trace(rec) != tt.trace {
			t.Errorf("GET %s: got %d %q, want %d %q", tt.path, rec.Code, trace(rec), tt.status, tt.trace)
		}
	}
}

// TestPatternSeenOutsideGroups checks that middleware outside a group sees
// the matched route's full pattern, even when group middleware replaces the
// request and when the handler panics.
func TestPatternSeenOutsideGroups(t *testing.T) {
	var outer, inGroup string
	ch := chemin.New(0)
	ch.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() { outer = r.Pattern; recover() }()
			next.ServeHTTP(w, r)
		})
	})
	withCtx := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			inGroup = r.Pattern // before routing: no pattern yet
			next.ServeHTTP(w, r.WithContext(r.Context()))
		})
	}
	ch.Get("/top", ok("top"))
	api := ch.Group("/api", withCtx, middlewares.DefaultCORS)
	api.Group("/v1", withCtx).Get("/users/{id}", ok("user"))
	api.Get("/boom", func(w http.ResponseWriter, r *http.Request) { panic("boom") })

	tests := []struct{ method, path, pattern string }{
		{"GET", "/top", "GET /top"},
		{"GET", "/api/v1/users/7", "GET /api/v1/users/{id}"},
		{"GET", "/api/boom", "GET /api/boom"},
		{"GET", "/api/nope", ""},
		{"OPTIONS", "/api/v1/users/7", ""}, // answered by CORS before routing
	}
	for _, tt := range tests {
		outer, inGroup = "unset", "unset"
		req := httptest.NewRequest(tt.method, tt.path, nil)
		req.Header.Set("Origin", "https://example.com")
		req.Header.Set("Access-Control-Request-Method", "GET")
		ch.ServeHTTP(httptest.NewRecorder(), req)
		if outer != tt.pattern {
			t.Errorf("%s %s: outer middleware saw pattern %q, want %q", tt.method, tt.path, outer, tt.pattern)
		}
		if inGroup != "" && inGroup != "unset" {
			t.Errorf("%s %s: group middleware saw pattern %q before routing, want \"\"", tt.method, tt.path, inGroup)
		}
	}
}

func mustPanic(t *testing.T, name string, f func()) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		defer func() {
			r := recover()
			if s, ok := r.(string); !ok || !strings.HasPrefix(s, "chemin: ") {
				t.Errorf("panic = %v, want a chemin: message", r)
			}
		}()
		f()
	})
}

func TestInvalidPrefixesPanic(t *testing.T) {
	for _, p := range []string{"", "/", "api", "/api/", "/{$}", "/files/{rest...}"} {
		mustPanic(t, p, func() { chemin.New(0).Group(p) })
	}
	chemin.New(0).Group("/{id}") // allowed
}

func TestInvalidRoutePathsPanic(t *testing.T) {
	mustPanic(t, "no slash", func() { chemin.New(0).Group("/api").Get("users", ok("")) })
	mustPanic(t, "empty at root", func() { chemin.New(0).Get("", ok("")) })
}

func TestShadowingPanics(t *testing.T) {
	mustPanic(t, "route then group", func() {
		ch := chemin.New(0)
		ch.Get("/api/health", ok(""))
		ch.Group("/api")
	})
	mustPanic(t, "group then route", func() {
		ch := chemin.New(0)
		ch.Group("/api")
		ch.Get("/api/health", ok(""))
	})
	mustPanic(t, "exact prefix route", func() {
		ch := chemin.New(0)
		ch.Get("/api", ok(""))
		ch.Group("/api")
	})
	mustPanic(t, "route through With", func() {
		ch := chemin.New(0)
		ch.Group("/api")
		ch.With().Get("/api/{$}", ok(""))
	})
	mustPanic(t, "same group twice", func() {
		ch := chemin.New(0)
		ch.Group("/users/{id}")
		ch.Group("/users/{uid}")
	})
	mustPanic(t, "group inside group", func() {
		ch := chemin.New(0)
		ch.Group("/api")
		ch.Group("/api/v1")
	})
	mustPanic(t, "group around group", func() {
		ch := chemin.New(0)
		ch.Group("/api/v1")
		ch.Group("/api")
	})
}
