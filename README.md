# Chemin

A small HTTP router for Go, built on `net/http`'s `ServeMux`, with middleware
for the whole server, for groups of paths and for single routes.

```sh
go get github.com/KasraRahimi/chemin
```

```go
ch := chemin.New(8080)
ch.Use(middlewares.DefaultLogger, middlewares.Recoverer) // every request

api := ch.Group("/api", middlewares.DefaultCORS) // every request under /api
api.Get("/users", listUsers)                     // GET /api/users
api.Get("/users/{id}", getUser)                  // r.PathValue("id")

admin := api.With(requireAuth) // only the routes registered through admin
admin.Post("/users", createUser)
admin.Delete("/users/{id}", deleteUser)

ch.ListenAndServe()
```

See [examples/basic](examples/basic) for a runnable version.

## Middleware

A middleware is a `func(http.Handler) http.Handler`. It can be added at four
levels, and runs in this order:

| Level | Added with | Runs on |
|---|---|---|
| Global | `ch.Use(mw)` | every request |
| Group | `ch.Group("/api", mw)` or `api.Use(mw)` | every request under `/api`, **before** a route is chosen |
| With | `api.With(mw)`, then `Use` on what it returns | the routes and groups registered through what `With` returned |
| Route | `api.Get("/x", h, mw)` | that route |

Group middleware runs before routing, so it also sees requests that match no
route: 404s, 405s and CORS preflights. That makes it the place for CORS,
authentication or rate limits that cover part of the server.

`Use` applies to routes registered before the call as well as after it.

## Groups

`Group` returns a router for a path prefix. Groups can be nested:

```go
api := ch.Group("/api")
v1 := api.Group("/v1") // /api/v1
users := v1.Group("/users/{id}") // r.PathValue("id") works in its middleware too
```

A group handles its prefix and everything under it: `/api`, `/api/` and
`/api/anything` all go to `api`. So:

- Register routes for those paths on the group. `ch.Get("/api/health", h)`
  next to `ch.Group("/api")` panics, since the group would never let it run.
- Make a group inside another group's path from that group: `api.Group("/v1")`,
  not `ch.Group("/api/v1")`, which panics.
- A prefix starts with `/` and doesn't end with one. It can't be `/`, and
  can't contain `{$}` or `{name...}`. Breaking these rules panics at startup.

Route paths keep their `ServeMux` meaning. In `admin := api.Group("/admin")`:

| Path | Matches |
|---|---|
| `admin.Get("", h)` | exactly `/api/admin` |
| `admin.Get("/{$}", h)` | exactly `/api/admin/` |
| `admin.Get("/", h)` | `/api/admin/` and anything under it that no other route matches |
| `admin.Get("/{id}", h)` | one segment, such as `/api/admin/42` |
| `admin.Get("/{rest...}", h)` | anything under `/api/admin/` |

## Packages

- `chemin`: the router.
- `chemin/middlewares`: logger, recoverer, CORS and header-name constants.
- `chemin/respond`: JSON responses and JSON error envelopes.

## License

[MIT](LICENSE)
