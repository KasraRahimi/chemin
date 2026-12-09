package main

import (
	"fmt"
	"net/http"
)

type Chemin struct {
	server     *http.Server
	mux        *http.ServeMux
	middleware []Middleware
}

func New(port int) *Chemin {
	addr := fmt.Sprintf(":%v", port)
	mux := http.NewServeMux()
	return &Chemin{
		server: &http.Server{
			Addr:    addr,
			Handler: mux,
		},
		mux: mux,
	}
}

func (ch *Chemin) handle(method string, path string, h http.HandlerFunc, mws []Middleware) {
	ch.mux.Handle(method+" "+path, chain(h, mws))
}

func (ch *Chemin) Use(mw ...Middleware) {
	ch.middleware = append(ch.middleware, mw...)
}

func (ch *Chemin) Get(path string, h http.HandlerFunc, mws ...Middleware) {
	ch.handle(http.MethodGet, path, h, mws)
}

func (ch *Chemin) Post(path string, h http.HandlerFunc, mws ...Middleware) {
	ch.handle(http.MethodPost, path, h, mws)
}

func (ch *Chemin) Put(path string, h http.HandlerFunc, mws ...Middleware) {
	ch.handle(http.MethodPut, path, h, mws)
}

func (ch *Chemin) Patch(path string, h http.HandlerFunc, mws ...Middleware) {
	ch.handle(http.MethodPatch, path, h, mws)
}

func (ch *Chemin) Delete(path string, h http.HandlerFunc, mws ...Middleware) {
	ch.handle(http.MethodDelete, path, h, mws)
}

func (ch *Chemin) ListenAndServe() error {
	ch.server.Handler = chain(ch.mux, ch.middleware)
	return ch.server.ListenAndServe()
}
