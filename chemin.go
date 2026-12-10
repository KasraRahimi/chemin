// Package chemin is a small HTTP router built on net/http's ServeMux, with
// middleware for the whole server, for groups of paths and for single routes.
//
//	ch := chemin.New(8080)
//	ch.Use(middlewares.DefaultLogger, middlewares.Recoverer)
//
//	api := ch.Group("/api", middlewares.DefaultCORS)
//	api.Get("/users", listUsers)
//
//	ch.ListenAndServe()
package chemin

import (
	"fmt"
	"net/http"
)

// Chemin is a server and its root Router. Use, Get, Group and the other
// Router methods called on it apply to the whole server.
type Chemin struct {
	*Router
	server *http.Server
}

// New returns a Chemin that will listen on port.
func New(port int) *Chemin {
	ch := &Chemin{
		Router: &Router{n: newNode("", nil)},
		server: &http.Server{Addr: fmt.Sprintf(":%v", port)},
	}
	ch.server.Handler = ch
	return ch
}

// ServeHTTP serves a request through the server's middleware, groups and
// routes, so a Chemin can also be used with httptest or another server.
func (ch *Chemin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ch.n.ServeHTTP(w, r)
}

// ListenAndServe starts the server; see http.Server.ListenAndServe.
func (ch *Chemin) ListenAndServe() error {
	return ch.server.ListenAndServe()
}
