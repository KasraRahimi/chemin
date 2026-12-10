package middlewares

// Header names, so they can be used without typing (or mistyping) strings,
// for example in CORSConfig:
//
//	AllowedHeaders: []string{middlewares.HeaderContentType, middlewares.HeaderAuthorization},
//	ExposedHeaders: []string{middlewares.HeaderLocation, middlewares.HeaderRetryAfter},
//
// Header names are case-insensitive, so any spelling of a name works the
// same; these use Go's canonical form, as http.Header.Get returns it.

// CORS headers. The middleware sets and reads these itself; they are here
// for handlers and tests that want to inspect them.
const (
	// HeaderOrigin is sent by the browser with the origin
	// (scheme://host[:port]) of the page that made the request.
	HeaderOrigin = "Origin"

	// HeaderVary tells caches which request headers a response depends on.
	HeaderVary = "Vary"

	// HeaderAccessControlAllowOrigin is the origin allowed to read the
	// response, or "*" for any.
	HeaderAccessControlAllowOrigin = "Access-Control-Allow-Origin"

	// HeaderAccessControlAllowMethods lists the methods allowed for the
	// actual request, in reply to a preflight.
	HeaderAccessControlAllowMethods = "Access-Control-Allow-Methods"

	// HeaderAccessControlAllowHeaders lists the request headers allowed in
	// the actual request, in reply to a preflight.
	HeaderAccessControlAllowHeaders = "Access-Control-Allow-Headers"

	// HeaderAccessControlAllowCredentials, set to "true", lets the browser
	// send cookies and HTTP auth and let the page read the response.
	HeaderAccessControlAllowCredentials = "Access-Control-Allow-Credentials"

	// HeaderAccessControlExposeHeaders lists response headers, beyond the
	// always-readable ones, that the page's JavaScript may read.
	HeaderAccessControlExposeHeaders = "Access-Control-Expose-Headers"

	// HeaderAccessControlMaxAge is how many seconds the browser may cache a
	// preflight's answer.
	HeaderAccessControlMaxAge = "Access-Control-Max-Age"

	// HeaderAccessControlAllowPrivateNetwork, set to "true", lets a public
	// website reach this server on a private network (Private Network Access).
	HeaderAccessControlAllowPrivateNetwork = "Access-Control-Allow-Private-Network"

	// HeaderAccessControlRequestMethod is sent in a preflight with the
	// method the actual request will use.
	HeaderAccessControlRequestMethod = "Access-Control-Request-Method"

	// HeaderAccessControlRequestHeaders is sent in a preflight with the
	// headers the actual request will send.
	HeaderAccessControlRequestHeaders = "Access-Control-Request-Headers"

	// HeaderAccessControlRequestPrivateNetwork is sent in a preflight, as
	// "true", when a public website asks to reach a private network.
	HeaderAccessControlRequestPrivateNetwork = "Access-Control-Request-Private-Network"
)

// Request headers that browsers commonly send and that CORS must allow:
// candidates for CORSConfig.AllowedHeaders.
const (
	HeaderAccept          = "Accept"
	HeaderAcceptLanguage  = "Accept-Language"
	HeaderAuthorization   = "Authorization"
	HeaderCacheControl    = "Cache-Control"
	HeaderContentLanguage = "Content-Language"
	HeaderContentType     = "Content-Type"
	HeaderIfMatch         = "If-Match"
	HeaderIfNoneMatch     = "If-None-Match"
	HeaderRange           = "Range"
	HeaderXCSRFToken      = "X-Csrf-Token"
	HeaderXRequestedWith  = "X-Requested-With"
	HeaderXRequestID      = "X-Request-Id"
)

// Response headers that pages commonly need to read: candidates for
// CORSConfig.ExposedHeaders. Browsers already let pages read
// Cache-Control, Content-Language, Content-Length, Content-Type, Expires,
// Last-Modified and Pragma without exposing them.
const (
	HeaderContentDisposition  = "Content-Disposition"
	HeaderContentLength       = "Content-Length"
	HeaderETag                = "Etag"
	HeaderLastModified        = "Last-Modified"
	HeaderLink                = "Link"
	HeaderLocation            = "Location"
	HeaderRetryAfter          = "Retry-After"
	HeaderXRateLimitLimit     = "X-Ratelimit-Limit"
	HeaderXRateLimitRemaining = "X-Ratelimit-Remaining"
	HeaderXRateLimitReset     = "X-Ratelimit-Reset"
	HeaderXTotalCount         = "X-Total-Count"
)
