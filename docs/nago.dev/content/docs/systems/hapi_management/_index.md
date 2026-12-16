---
title: REST APIs (HAPI)
linkTitle: REST APIs
---

HAPI defines REST endpoints in Go and generates an OpenAPI 3.1 specification from them. You describe how a
request is read into a Go struct and how the response is written; HAPI registers the handler, documents the
types and maps errors to RFC 9457 problem responses. Together with [Token Management](../token_management/),
endpoints are protected with bearer tokens.

## Enable

```go
import cfghapi "go.wdy.de/nago/application/hapi/cfg"

api := std.Must(cfghapi.Enable(cfg)).API // *hapi.API
```

`cfghapi.Management` has the single field `API *hapi.API`. The title and version of the specification come
from `cfg.Name()` and the application version, the contact from the [theme settings](../theme_management/).

## Define an endpoint

```go
type HelloRequest struct {
	Name string
}

type HelloResponse struct {
	Greeting string `json:"greeting" doc:"The greeting."`
}

hapi.Get[HelloRequest](api, hapi.Operation{Path: "/api/v1/hello", Summary: "Say hello"}).
	Request(
		hapi.StrFromQuery(hapi.StrParam[HelloRequest]{Name: "name", IntoModel: func(dst *HelloRequest, value string) error {
			dst.Name = value
			return nil
		}}),
	).
	Response(hapi.ToJSON[HelloRequest, HelloResponse](func(in HelloRequest) (HelloResponse, error) {
		return HelloResponse{Greeting: "hello " + in.Name}, nil
	}))
```

- `hapi.Get`, `Post`, `Put` and `Delete` start an endpoint; `Response` registers it.
- Request options: `StrFromHeader`, `StrFromQuery`, `JSONFromBody`, `JSONFromFormField`, `FilesFromFormField`,
  `FromBinary`, `RawRequest` and `BearerAuth`. The files of a form are valid until the response has been written, so
  copy what you need later.
- Response options: `ToJSON` and `ToBinary`.
- The struct tags `json`, `doc`, `required`, `example` and `supportingText` document the schema.
- `hapi.Doc(api, func(*oas.OpenAPI))` changes the generated specification directly. Empty optional fields, e.g.
  the description of a tag or the contact of the info, are left out of the document.

## Errors

A handler error is written by `hapi.WriteError` as an RFC 9457 `application/problem+json` response, whose status
is derived from the error. A `*hapi.StatusError` is written with exactly its status (400 to 599), its `Detail` and
its `Title`, which is the text of the status by default:

```go
Response(hapi.ToJSON[HelloRequest, HelloResponse](func(in HelloRequest) (HelloResponse, error) {
	if in.Name == "" {
		return HelloResponse{}, hapi.NewStatusError(http.StatusBadRequest, "Tell me your name.")
	}

	return HelloResponse{Greeting: "hello " + in.Name}, nil
}))
```

The detail goes to the client as it is, so it must not contain anything secret. A client error of a
`StatusError` is logged as info, not as error.

## Endpoints at runtime

The endpoints of the `api` of `cfghapi` are registered once at the start. A `hapi.Group` serves endpoints below a
path prefix, which you replace at runtime, e.g. those of a script, with an OpenAPI document of its own.
`Replace` exchanges all endpoints and the document at once: a request sees either the old or the new set, never a
mix. `hapi.Handle` registers an endpoint with its documentation as OpenAPI types, for input and output which are
only known at runtime; the DSL above works within a group as well.

```go
sales := hapi.NewGroup("/api/areas/sales")
sales.SetTexts(hapi.GroupTexts{UnknownPath: "Diesen Endpunkt gibt es nicht."})

err := sales.Replace(&oas.OpenAPI{Info: oas.Info{Title: "Sales", Version: "1"}}, func(api *hapi.API) error {
	return hapi.Handle(api, hapi.Spec{
		Method:    http.MethodGet,
		Path:      "/orders/{id}",
		Operation: &oas.Operation{Summary: "Find an order"},
		Handler: func(w http.ResponseWriter, r *http.Request) {
			if r.PathValue("id") != "42" {
				hapi.WriteError(w, r, hapi.NewStatusError(http.StatusNotFound, "There is no such order."))
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"id":"42"}`))
		},
	})
})
if err != nil {
	return err
}

cfg.HandleFunc("/api/areas/sales", sales.ServeHTTP)
cfg.HandleMethod(http.MethodGet, "/api/areas/sales.json", sales.ServeDocument)
```

The paths of a group are relative to its prefix, and a document without servers gets the prefix as its server.
`Replace` fails without any change if two endpoints of the same method take the same paths. The group answers a
path which no endpoint takes with 404, and a path which only endpoints of other methods take with 405 and the
header `Allow`, both as problem details. `SetTexts` replaces their details, e.g. with the language of the
clients.

## Documentation frontend

The specification is served at `/api/doc/spec.json`. Serve one of the bundled frontends to browse it at
`/api/doc/index.html`:

```go
cfg.Serve(stoplight.Dist()) // go.wdy.de/nago/pkg/stoplight, or pkg/swagger, pkg/redocly
```

Serve only one of them; with several, it is undefined which one is used. The page of the
[access tokens](../token_management/) links to this documentation only, if the application has both the
specification and such a frontend.

## Permissions

HAPI declares no permissions and has no admin UI. Check the permissions in your handlers, for example with
the subject from `BearerAuth`.

## Related

- [Tutorial: REST](/docs/examples/tutorial-56-rest/)
- [Token Management](../token_management/)
