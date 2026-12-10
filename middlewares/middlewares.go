// Package middlewares holds ready-made middlewares for chemin.
//
// Each middleware has the signature func(http.Handler) http.Handler, so it
// can be passed straight to Chemin.Use, to a group, or to a single route:
//
//	ch.Use(middlewares.DefaultLogger, middlewares.Recoverer, middlewares.DefaultCORS)
//
// Put the logger before Recoverer, as above, so a recovered panic is logged as
// the 500 response it becomes. Register CORS with Chemin.Use or on a group,
// not on single routes, so it sees the OPTIONS preflights that no route
// matches.
package middlewares

import "net/http"

// responseWriter wraps an http.ResponseWriter to record the status code and
// the number of body bytes written.
type responseWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func wrap(w http.ResponseWriter) *responseWriter {
	return &responseWriter{ResponseWriter: w}
}

func (rw *responseWriter) WriteHeader(code int) {
	// 1xx responses other than 101 are informational and may be followed by
	// the real status, so only the first final status is recorded.
	if rw.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		rw.status = code
	}
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if rw.status == 0 {
		rw.status = http.StatusOK
	}
	n, err := rw.ResponseWriter.Write(b)
	rw.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer, so
// Flush, Hijack, deadlines and the like keep working through the wrapper.
func (rw *responseWriter) Unwrap() http.ResponseWriter {
	return rw.ResponseWriter
}

// wroteHeader reports whether the status line and headers have been sent.
func (rw *responseWriter) wroteHeader() bool {
	return rw.status != 0
}

// statusCode is the status sent to the client: 200 if the handler wrote
// nothing, as net/http sends in that case.
func (rw *responseWriter) statusCode() int {
	if rw.status == 0 {
		return http.StatusOK
	}
	return rw.status
}
