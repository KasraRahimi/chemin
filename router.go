package chemin

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// Router registers routes, groups and middleware for one group of paths.
//
// The root Router is part of the Chemin returned by New. Group creates a
// Router for a path prefix with its own middleware, and With returns another
// Router for the same group whose routes run extra middleware.
//
// Register routes and middleware before the server starts: a Router is not
// safe to change while it serves requests.
type Router struct {
	n     *node        // the group this Router registers into
	up    *Router      // the Router With was called on; nil for a group's own Router
	mws   []Middleware // With Routers only: With's arguments and later Use calls
	slots []*slot      // routes and groups registered through this With Router
	views []*Router    // Routers made from this one by With, so Use reaches them
}

// node is one group: a path prefix with its own routes, child groups and
// middleware.
type node struct {
	prefix     string         // full path prefix; "" for the root
	mux        *http.ServeMux // this group's routes, by full path
	groups     *http.ServeMux // child groups, at "prefix" and "prefix/"; nil until the first
	children   []*node        // child groups, for overlap checks
	routes     []string       // patterns registered on mux, for overlap checks
	middleware []Middleware   // from Group and Use on the group's own Router
	handler    http.Handler   // dispatch wrapped in middleware; rebuilt on Use
}

// slot is a handler registered through a With Router. The mux holds the
// slot, so Use on that Router can rebuild the middleware chain in place.
type slot struct {
	base  http.Handler // route handler or child group
	route []Middleware // the route's own middleware
	h     http.Handler // base wrapped in route, then in the With middleware
}

func (s *slot) build(with []Middleware) { s.h = chain(chain(s.base, s.route), with) }

func (s *slot) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.h.ServeHTTP(w, r) }

func newNode(prefix string, mws []Middleware) *node {
	n := &node{prefix: prefix, mux: http.NewServeMux(), middleware: slices.Clone(mws)}
	n.rebuild()
	return n
}

func (n *node) rebuild() { n.handler = chain(http.HandlerFunc(n.dispatch), n.middleware) }

func (n *node) ServeHTTP(w http.ResponseWriter, r *http.Request) { n.handler.ServeHTTP(w, r) }

// dispatch sends a request to the child group that owns its path, if any,
// and otherwise to this group's routes.
func (n *node) dispatch(w http.ResponseWriter, r *http.Request) {
	if n.groups != nil {
		if _, pattern := n.groups.Handler(r); pattern != "" {
			n.serveGroup(w, r)
			return
		}
	}
	if box, ok := r.Context().Value(patternKey{}).(*patternBox); ok {
		// Deferred so the pattern also reaches the outer requests when the
		// handler panics, for a logger outside a recoverer.
		defer func() { box.pattern = r.Pattern }()
	}
	n.mux.ServeHTTP(w, r)
}

// serveGroup serves r through the child group that owns its path.
//
// The ServeMux that finds the route sets r.Pattern only on the request it is
// given, and the group's middleware may replace the request (with
// r.WithContext, say), so middleware outside the group would not see the
// pattern. The outermost dispatch therefore puts a patternBox in the
// context, the innermost one fills it in, and each level copies it onto its
// own request on the way out. This also hides the group's internal mount
// pattern ("/api/"), leaving "" when no route matched.
func (n *node) serveGroup(w http.ResponseWriter, r *http.Request) {
	inner := r
	box, ok := r.Context().Value(patternKey{}).(*patternBox)
	if !ok {
		box = &patternBox{}
		inner = r.WithContext(context.WithValue(r.Context(), patternKey{}, box))
	}
	defer func() { r.Pattern = box.pattern }()
	// ServeHTTP rather than the handler groups.Handler returns, so that
	// wildcards in the group's prefix are set for its middleware.
	n.groups.ServeHTTP(w, inner)
}

// patternBox carries the matched route pattern out of nested groups.
type patternBox struct{ pattern string }

type patternKey struct{}

// Use adds middleware to everything r covers, including what was registered
// before the call.
//
// On the Router returned by New or Group, the middleware runs on every
// request to the group's paths before a route is chosen, so it also sees
// requests that match no route. On a Router returned by With, it runs on the
// routes and groups registered through that Router, and through Routers made
// from it by With.
func (r *Router) Use(mws ...Middleware) {
	if r.up == nil {
		r.n.middleware = append(r.n.middleware, mws...)
		r.n.rebuild()
		return
	}
	r.mws = append(r.mws, mws...)
	r.refresh()
}

// With returns a Router for the same group as r, whose routes and groups
// also run mws. r and the routes registered through it are unchanged. Use it
// when some routes under a path need middleware that others don't:
//
//	posts := ch.Group("/posts")
//	posts.Get("", listPosts)
//
//	admin := posts.With(requireAuth)
//	admin.Post("", createPost)
//	admin.Delete("/{id}", deletePost)
//
// The middleware runs after the group's own middleware and before the
// route's. Unlike group middleware, it only runs once a route has matched.
func (r *Router) With(mws ...Middleware) *Router {
	v := &Router{n: r.n, up: r, mws: slices.Clone(mws)}
	r.views = append(r.views, v)
	return v
}

// Group creates a group for the paths under prefix, relative to r's own
// paths, and returns its Router.
//
// The group's middleware (mws, and any added later with its Use) runs on
// every request under the prefix before a route is chosen, so it also sees
// requests that match no route: 404s, 405s and CORS preflights. That makes a
// group the place for CORS, authentication or rate limits that apply to part
// of the server.
//
//	api := ch.Group("/api", middlewares.DefaultCORS)
//	api.Get("/users", listUsers)              // GET /api/users
//
//	admin := api.Group("/admin", requireAdmin)
//	admin.Get("/stats", stats)                // GET /api/admin/stats
//
// A group handles its prefix path and every path under it: above, /api,
// /api/ and /api/anything all go to api. Routes for those paths belong on the
// group, and a group inside another group's path is made from that group
// (api.Group("/v1"), not ch.Group("/api/v1")); doing otherwise panics, since
// the outer group would skip them or their middleware.
//
// The prefix starts with "/" and does not end with one. It may contain
// wildcards such as "/users/{id}", which the group's middleware and routes
// read with r.PathValue, but not "{$}" or a "{name...}" wildcard, which only
// fit at the end of a route path. Group panics if the prefix breaks these
// rules or another group on r already has it.
//
// If r was returned by With, its middleware also runs for the new group.
func (r *Router) Group(prefix string, mws ...Middleware) *Router {
	checkPrefix(prefix)
	parent := r.n
	child := newNode(parent.prefix+prefix, mws)
	// Groups at the same depth, such as /users/new and /users/{id}, may sit
	// side by side: like routes, the more specific one wins.
	for _, c := range parent.children {
		switch {
		case under(child.prefix, c.prefix) && under(c.prefix, child.prefix):
			routerPanic("group %q already exists; register on the Router Group returned for it", child.prefix)
		case under(child.prefix, c.prefix) && depth(child.prefix) > depth(c.prefix):
			routerPanic("group %q is inside group %q; create it from that group's Router instead", child.prefix, c.prefix)
		case under(c.prefix, child.prefix) && depth(c.prefix) > depth(child.prefix):
			routerPanic("group %q would contain the existing group %q; create that one from the new group's Router instead", child.prefix, c.prefix)
		}
	}
	for _, p := range parent.routes {
		checkRoute(p, child)
	}

	if parent.groups == nil {
		parent.groups = http.NewServeMux()
	}
	wrapped := r.wrap(child, nil)
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.Pattern = "" // the mount pattern is internal; the group's route sets the real one
		wrapped.ServeHTTP(w, req)
	})
	parent.groups.Handle(child.prefix, h)
	parent.groups.Handle(child.prefix+"/", h)
	parent.children = append(parent.children, child)
	return &Router{n: child}
}

// Get registers h for GET requests to path, after r's own paths, with mws
// as the route's own middleware. Path follows http.ServeMux patterns; in a
// group admin at /api/admin:
//
//	admin.Get("", h)          // exactly /api/admin
//	admin.Get("/{$}", h)      // exactly /api/admin/
//	admin.Get("/", h)         // /api/admin/ and anything under it no other route matches
//	admin.Get("/{id}", h)     // one segment, such as /api/admin/42; r.PathValue("id")
//	admin.Get("/{rest...}", h) // anything under /api/admin/; r.PathValue("rest")
//
// As with http.ServeMux, GET routes also answer HEAD requests.
func (r *Router) Get(path string, h http.HandlerFunc, mws ...Middleware) {
	r.handle(http.MethodGet, path, h, mws)
}

// Post registers h for POST requests to path; see Get for how paths work.
func (r *Router) Post(path string, h http.HandlerFunc, mws ...Middleware) {
	r.handle(http.MethodPost, path, h, mws)
}

// Put registers h for PUT requests to path; see Get for how paths work.
func (r *Router) Put(path string, h http.HandlerFunc, mws ...Middleware) {
	r.handle(http.MethodPut, path, h, mws)
}

// Patch registers h for PATCH requests to path; see Get for how paths work.
func (r *Router) Patch(path string, h http.HandlerFunc, mws ...Middleware) {
	r.handle(http.MethodPatch, path, h, mws)
}

// Delete registers h for DELETE requests to path; see Get for how paths work.
func (r *Router) Delete(path string, h http.HandlerFunc, mws ...Middleware) {
	r.handle(http.MethodDelete, path, h, mws)
}

func (r *Router) handle(method, path string, h http.HandlerFunc, mws []Middleware) {
	n := r.n
	if !strings.HasPrefix(path, "/") && (path != "" || n.prefix == "") {
		routerPanic("route path %q must start with \"/\"", path)
	}
	pattern := method + " " + n.prefix + path
	for _, c := range n.children {
		checkRoute(pattern, c)
	}
	n.mux.Handle(pattern, r.wrap(h, mws))
	n.routes = append(n.routes, pattern)
}

// wrap returns h wrapped in the route middleware mws and, for a With
// Router, in its middleware, kept up to date by later calls to Use.
func (r *Router) wrap(h http.Handler, mws []Middleware) http.Handler {
	if r.up == nil {
		return chain(h, mws)
	}
	s := &slot{base: h, route: slices.Clone(mws)}
	s.build(r.withMiddleware())
	r.slots = append(r.slots, s)
	return s
}

// withMiddleware is the With middleware r's routes run, outermost first.
func (r *Router) withMiddleware() []Middleware {
	if r.up == nil {
		return nil
	}
	return append(r.up.withMiddleware(), r.mws...)
}

// refresh rebuilds the slots of r and of the Routers made from it by With.
func (r *Router) refresh() {
	with := r.withMiddleware()
	for _, s := range r.slots {
		s.build(with)
	}
	for _, v := range r.views {
		v.refresh()
	}
}

func checkPrefix(prefix string) {
	switch {
	case prefix == "" || prefix == "/":
		routerPanic("group prefix %q is the parent's own path; use With to add middleware to routes without a new path", prefix)
	case !strings.HasPrefix(prefix, "/"):
		routerPanic("group prefix %q must start with \"/\"", prefix)
	case strings.HasSuffix(prefix, "/"):
		routerPanic("group prefix %q must not end in \"/\"; write %q", prefix, strings.TrimRight(prefix, "/"))
	case strings.Contains(prefix, "{$}") || strings.Contains(prefix, "...}"):
		routerPanic("group prefix %q cannot contain {$} or a {name...} wildcard; they only fit at the end of a route path", prefix)
	}
}

// checkRoute panics if group g would handle every request for pattern, which
// was registered on g's parent and so would never run.
func checkRoute(pattern string, g *node) {
	_, path, _ := strings.Cut(pattern, " ")
	if under(path, g.prefix) {
		routerPanic("route %q is inside group %q, which handles every request under that path; register it on that group's Router", pattern, g.prefix)
	}
}

// under reports whether every request path matched by path (a route path or
// group prefix) is handled by the group at prefix: path, segment by segment,
// starts with prefix, a wildcard in prefix matching any segment. A wildcard in
// path facing a literal in prefix only overlaps, so it does not count.
func under(path, prefix string) bool {
	ps, gs := strings.Split(path, "/"), strings.Split(prefix, "/")
	if len(gs) > len(ps) {
		return false
	}
	for i, g := range gs {
		if g != ps[i] && !isWildcard(g) {
			return false
		}
	}
	return true
}

func depth(path string) int { return strings.Count(path, "/") }

func isWildcard(segment string) bool {
	return strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}")
}

func routerPanic(format string, args ...any) {
	panic(fmt.Sprintf("chemin: "+format, args...))
}
