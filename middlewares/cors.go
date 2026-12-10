package middlewares

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KasraRahimi/chemin"
)

// AllowAll, used in CORSConfig.AllowedOrigins, AllowedMethods,
// AllowedHeaders or ExposedHeaders, allows any value there.
const AllowAll = "*"

// DefaultCORSMethods are the methods allowed when CORSConfig.AllowedMethods
// is nil: GET, HEAD, POST, PUT, PATCH and DELETE.
var DefaultCORSMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost,
	http.MethodPut, http.MethodPatch, http.MethodDelete,
}

// DefaultCORSHeaders are the request headers allowed when
// CORSConfig.AllowedHeaders is nil: enough for JSON APIs with bearer tokens.
var DefaultCORSHeaders = []string{
	HeaderAccept, HeaderAcceptLanguage, HeaderContentLanguage,
	HeaderContentType, HeaderAuthorization, HeaderXRequestedWith,
}

// CORSConfig configures the middleware returned by CORS.
//
// A browser only lets a page read a response from another origin (scheme,
// host and port) if the response allows that origin. Before requests that
// could change data, or that send custom headers, it first asks permission
// with a "preflight" OPTIONS request; the middleware answers those itself.
type CORSConfig struct {
	// AllowedOrigins lists the origins allowed to make requests, such as
	// "https://example.com" or "http://localhost:3000". An origin is the
	// scheme, host and port, without a path; a trailing slash is ignored.
	//
	// One "*" in an origin matches subdomains: "https://*.example.com"
	// allows https://api.example.com and https://a.b.example.com, but not
	// https://example.com itself; list that too if you want it.
	//
	// AllowAll ("*") allows every origin. It cannot be used with
	// AllowCredentials, since browsers refuse that combination.
	AllowedOrigins []string

	// AllowOriginFunc, if set, is asked about origins that AllowedOrigins
	// does not list, for rules a list can't express, such as a database
	// lookup. Return true to allow the origin.
	AllowOriginFunc func(r *http.Request, origin string) bool

	// AllowedMethods lists the methods allowed in cross-origin requests,
	// such as http.MethodGet. AllowAll allows any method. If nil,
	// DefaultCORSMethods is used.
	AllowedMethods []string

	// AllowedHeaders lists the request headers the page may send, such as
	// HeaderContentType; see headers.go for constants. AllowAll allows any
	// header. If nil, DefaultCORSHeaders is used.
	AllowedHeaders []string

	// ExposedHeaders lists response headers the page's JavaScript may read,
	// such as HeaderLocation. A few, like Content-Type, are always readable.
	// AllowAll exposes every header, but not with AllowCredentials.
	ExposedHeaders []string

	// AllowCredentials lets the page send cookies and HTTP authentication
	// with its requests (fetch's credentials: "include") and read the
	// responses. AllowedOrigins must then list origins rather than AllowAll.
	AllowCredentials bool

	// MaxAge is how long the browser may reuse a preflight's answer, in
	// whole seconds. If zero, the header is not sent and browsers use their
	// own default (5 seconds in most). Browsers cap it, at 2 hours in Chrome
	// and 24 hours in Firefox. A negative value tells them not to cache it.
	MaxAge time.Duration

	// AllowPrivateNetwork lets public websites reach this server when it
	// is on a private network or localhost (Chrome's Private Network Access).
	AllowPrivateNetwork bool

	// PreflightPassthrough sends preflight requests on to the next handler
	// after adding the CORS headers, instead of answering them. Only use it
	// if your routes handle OPTIONS themselves.
	PreflightPassthrough bool

	// PreflightStatus is the status the middleware answers preflights with.
	// If zero, 204 No Content is used.
	PreflightStatus int
}

// CORS returns a middleware that handles Cross-Origin Resource Sharing as
// cfg describes. For a public API that any website may call, without
// cookies, DefaultCORS needs no configuration.
//
//	ch.Use(middlewares.CORS(middlewares.CORSConfig{
//		AllowedOrigins:   []string{"https://example.com", "http://localhost:3000"},
//		AllowCredentials: true,
//		ExposedHeaders:   []string{middlewares.HeaderLocation},
//		MaxAge:           time.Hour,
//	}))
//
// Register it with Chemin.Use, or on a group with Group or the group's Use,
// rather than on single routes or through With: preflights use the OPTIONS
// method, which routes registered with Get, Post and so on never match, so
// only middleware that runs before routing (global or group middleware)
// sees them.
//
//	api := ch.Group("/api", middlewares.DefaultCORS)
//
// CORS panics if cfg allows no origins, or asks for a combination browsers
// refuse, so a mistake shows up when the server starts.
func CORS(cfg CORSConfig) chemin.Middleware {
	c := newCORS(cfg)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodOptions && r.Header.Get(HeaderAccessControlRequestMethod) != "" {
				c.preflight(w, r)
				if c.preflightPassthrough {
					next.ServeHTTP(w, r)
				} else {
					w.WriteHeader(c.preflightStatus)
				}
				return
			}
			c.actual(w, r)
			next.ServeHTTP(w, r)
		})
	}
}

// DefaultCORS allows any website to call the API with the
// DefaultCORSMethods and DefaultCORSHeaders, without cookies, and lets
// browsers cache preflights for an hour. It suits public APIs and those
// using bearer tokens; to restrict origins or allow cookies, use CORS.
//
//	ch.Use(middlewares.DefaultCORS)
func DefaultCORS(next http.Handler) http.Handler {
	return defaultCORS(next)
}

var defaultCORS = CORS(CORSConfig{
	AllowedOrigins: []string{AllowAll},
	MaxAge:         time.Hour,
})

// cors is a CORSConfig checked and turned into header values once, so
// each request only compares and copies strings.
type cors struct {
	allowAllOrigins bool
	origins         map[string]bool
	wildcards       []wildcardOrigin
	originFunc      func(r *http.Request, origin string) bool

	methods        string // joined; empty if reflectMethods
	reflectMethods bool
	headers        string // joined; empty if reflectHeaders
	reflectHeaders bool
	exposed        string

	credentials          bool
	maxAge               string // empty: don't send
	privateNetwork       bool
	preflightPassthrough bool
	preflightStatus      int
}

type wildcardOrigin struct{ prefix, suffix string }

func (w wildcardOrigin) match(origin string) bool {
	return len(origin) > len(w.prefix)+len(w.suffix) &&
		strings.HasPrefix(origin, w.prefix) && strings.HasSuffix(origin, w.suffix)
}

func newCORS(cfg CORSConfig) *cors {
	c := &cors{
		origins:              map[string]bool{},
		originFunc:           cfg.AllowOriginFunc,
		credentials:          cfg.AllowCredentials,
		privateNetwork:       cfg.AllowPrivateNetwork,
		preflightPassthrough: cfg.PreflightPassthrough,
		preflightStatus:      cfg.PreflightStatus,
	}

	for _, o := range cfg.AllowedOrigins {
		o = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(o), "/"))
		switch {
		case o == AllowAll:
			c.allowAllOrigins = true
		case o != "null" && !strings.Contains(o, "://"):
			corsPanic("origin %q has no scheme; write it like https://example.com", o)
		case strings.Count(o, "*") > 1:
			corsPanic("origin %q has more than one *", o)
		case strings.Contains(o, "*"):
			prefix, suffix, _ := strings.Cut(o, "*")
			c.wildcards = append(c.wildcards, wildcardOrigin{prefix, suffix})
		default:
			c.origins[o] = true
		}
	}
	if !c.allowAllOrigins && len(c.origins) == 0 && len(c.wildcards) == 0 && c.originFunc == nil {
		corsPanic("no origins allowed; set AllowedOrigins or AllowOriginFunc")
	}
	if c.allowAllOrigins && c.credentials {
		corsPanic("AllowAll origins cannot be used with AllowCredentials; list the origins instead")
	}

	// AllowAll methods and headers are answered by echoing what the
	// preflight asked for, not with "*": browsers read "*" literally when
	// credentials are allowed, while an echo works either way.
	methods := cfg.AllowedMethods
	if methods == nil {
		methods = DefaultCORSMethods
	}
	if slices.Contains(methods, AllowAll) {
		c.reflectMethods = true
	} else {
		upper := make([]string, len(methods))
		for i, m := range methods {
			upper[i] = strings.ToUpper(strings.TrimSpace(m))
		}
		c.methods = strings.Join(upper, ", ")
	}

	headers := cfg.AllowedHeaders
	if headers == nil {
		headers = DefaultCORSHeaders
	}
	if slices.Contains(headers, AllowAll) {
		c.reflectHeaders = true
	} else {
		c.headers = strings.Join(headers, ", ")
	}

	if slices.Contains(cfg.ExposedHeaders, AllowAll) {
		if c.credentials {
			corsPanic("AllowAll exposed headers cannot be used with AllowCredentials; list the headers instead")
		}
		c.exposed = AllowAll
	} else {
		c.exposed = strings.Join(cfg.ExposedHeaders, ", ")
	}

	switch {
	case cfg.MaxAge > 0:
		c.maxAge = strconv.Itoa(max(1, int(cfg.MaxAge/time.Second)))
	case cfg.MaxAge < 0:
		c.maxAge = "0"
	}

	if c.preflightStatus == 0 {
		c.preflightStatus = http.StatusNoContent
	}
	return c
}

func corsPanic(format string, args ...any) {
	panic(fmt.Sprintf("middlewares: CORS: "+format, args...))
}

func (c *cors) originAllowed(r *http.Request, origin string) bool {
	if c.allowAllOrigins {
		return true
	}
	lower := strings.ToLower(origin)
	if c.origins[lower] {
		return true
	}
	for _, w := range c.wildcards {
		if w.match(lower) {
			return true
		}
	}
	return c.originFunc != nil && c.originFunc(r, origin)
}

// allowOriginValue is the Access-Control-Allow-Origin value for an allowed
// origin: "*" when the answer is the same for everyone, the origin itself
// otherwise.
func (c *cors) allowOriginValue(origin string) string {
	if c.allowAllOrigins {
		return AllowAll
	}
	return origin
}

// actual adds the CORS headers to a request that is not a preflight.
func (c *cors) actual(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	if !c.allowAllOrigins {
		// The response depends on the Origin header, so caches must not
		// serve one origin's response to another. This applies to requests
		// without an Origin too, since their response lacks the headers.
		h.Add(HeaderVary, HeaderOrigin)
	}

	origin := r.Header.Get(HeaderOrigin)
	if origin == "" || !c.originAllowed(r, origin) {
		return
	}
	h.Set(HeaderAccessControlAllowOrigin, c.allowOriginValue(origin))
	if c.credentials {
		h.Set(HeaderAccessControlAllowCredentials, "true")
	}
	if c.exposed != "" {
		h.Set(HeaderAccessControlExposeHeaders, c.exposed)
	}
}

// preflight adds the CORS headers to a preflight. If the origin is not
// allowed it adds none, and the browser blocks the actual request. Methods
// and headers are not checked here: the browser compares them with the
// lists sent back and blocks the request if they are not allowed.
func (c *cors) preflight(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Add(HeaderVary, HeaderOrigin)
	h.Add(HeaderVary, HeaderAccessControlRequestMethod)
	h.Add(HeaderVary, HeaderAccessControlRequestHeaders)
	if c.privateNetwork {
		h.Add(HeaderVary, HeaderAccessControlRequestPrivateNetwork)
	}

	origin := r.Header.Get(HeaderOrigin)
	if origin == "" || !c.originAllowed(r, origin) {
		return
	}
	h.Set(HeaderAccessControlAllowOrigin, c.allowOriginValue(origin))
	if c.credentials {
		h.Set(HeaderAccessControlAllowCredentials, "true")
	}

	if c.reflectMethods {
		h.Set(HeaderAccessControlAllowMethods, r.Header.Get(HeaderAccessControlRequestMethod))
	} else {
		h.Set(HeaderAccessControlAllowMethods, c.methods)
	}

	if c.reflectHeaders {
		if requested := r.Header.Get(HeaderAccessControlRequestHeaders); requested != "" {
			h.Set(HeaderAccessControlAllowHeaders, requested)
		}
	} else if c.headers != "" {
		h.Set(HeaderAccessControlAllowHeaders, c.headers)
	}

	if c.maxAge != "" {
		h.Set(HeaderAccessControlMaxAge, c.maxAge)
	}
	if c.privateNetwork && r.Header.Get(HeaderAccessControlRequestPrivateNetwork) == "true" {
		h.Set(HeaderAccessControlAllowPrivateNetwork, "true")
	}
}
