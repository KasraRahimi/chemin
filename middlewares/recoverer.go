package middlewares

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/KasraRahimi/chemin/respond"
)

// Recoverer recovers a panic in the handlers after it, logs it with its stack
// trace, and sends a 500 error envelope.
//
// If the handler had already started the response, a 500 can no longer be
// sent; Recoverer then aborts the response, so the client sees it cut off
// rather than as a complete success. A panic with http.ErrAbortHandler is
// passed on untouched, since net/http uses it to abort a response on purpose.
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rw := wrap(w)

		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(rec)
			}

			slog.ErrorContext(r.Context(), "panic recovered",
				slog.Any("panic", rec),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.String("stack", string(debug.Stack())),
			)

			if rw.wroteHeader() {
				panic(http.ErrAbortHandler)
			}
			respond.Error(rw, http.StatusInternalServerError, "server_error", "something went wrong")
		}()

		next.ServeHTTP(rw, r)
	})
}
