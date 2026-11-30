// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgscim

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.wdy.de/nago/application/permission"
	"go.wdy.de/nago/application/scim"
	"go.wdy.de/nago/application/token"
	"go.wdy.de/nago/auth"
	pscim "go.wdy.de/nago/pkg/scim"
)

// maxBodySize limits a request body. A single resource of a directory is a few kilobytes.
const maxBodySize = 1 << 20

type handler struct {
	basePath     string
	uc           scim.UseCases
	authenticate token.AuthenticateSubject
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec := &statusRecorder{ResponseWriter: w}
	defer func() {
		if rec.status >= 400 {
			h.uc.Status.Fail(scim.Failure{At: time.Now(), Method: r.Method, Path: r.URL.Path, Status: rec.status, Detail: rec.detail})
		}
	}()

	subject, ok := h.subject(r)
	if !ok {
		h.fail(rec, pscim.NewError(http.StatusUnauthorized, "", "a valid bearer token with the permission "+string(scim.PermProvision)+" is required"))
		return
	}

	// only the directory counts, not anybody on the internet
	h.uc.Status.Request(time.Now())

	base := baseURL(r, h.basePath)
	resource, id, _ := strings.Cut(strings.Trim(strings.TrimPrefix(r.URL.Path, "/"+h.basePath), "/"), "/")

	switch resource {
	case "Users":
		h.serveResource(rec, r, subject, base+"/Users", id, resourceHandlers{
			create:  h.uc.CreateUser,
			find:    h.uc.FindUser,
			replace: h.uc.ReplaceUser,
			patch:   h.uc.PatchUser,
			delete:  h.uc.DeleteUser,
			list:    h.uc.ListUsers,
		})
	case "Groups":
		h.serveResource(rec, r, subject, base+"/Groups", id, resourceHandlers{
			create:      h.uc.CreateGroup,
			find:        h.uc.FindGroup,
			replace:     h.uc.ReplaceGroup,
			patch:       h.uc.PatchGroup,
			delete:      h.uc.DeleteGroup,
			list:        h.uc.ListGroups,
			patchNoBody: true,
		})
	case "ServiceProviderConfig":
		h.write(rec, http.StatusOK, pscim.ServiceProviderConfig(base))
	case "ResourceTypes":
		h.writeList(rec, pscim.ResourceTypes(base))
	case "Schemas":
		h.writeList(rec, pscim.Schemas())
	default:
		h.fail(rec, pscim.NewError(http.StatusNotFound, "", "unknown endpoint "+r.URL.Path))
	}
}

type resourceHandlers struct {
	create  func(permission.Auditable, pscim.Resource) (pscim.Resource, error)
	find    func(permission.Auditable, string) (pscim.Resource, error)
	replace func(permission.Auditable, string, pscim.Resource) (pscim.Resource, error)
	patch   func(permission.Auditable, string, pscim.PatchRequest) (pscim.Resource, error)
	delete  func(permission.Auditable, string) error
	list    func(permission.Auditable, pscim.Query) (pscim.ListResponse, error)
	// patchNoBody answers a successful PATCH with 204, as Microsoft Entra ID expects it for groups.
	patchNoBody bool
}

func (h *handler) serveResource(w *statusRecorder, r *http.Request, subject auth.Subject, location string, id string, rh resourceHandlers) {
	switch {
	case id == "" && r.Method == http.MethodGet:
		query, err := pscim.ParseQuery(r.URL.Query())
		if err != nil {
			h.fail(w, err)
			return
		}

		res, err := rh.list(subject, query)
		if err != nil {
			h.fail(w, err)
			return
		}

		for _, item := range res.Resources {
			setLocation(item, location)
		}

		h.write(w, http.StatusOK, res)
	case id == "" && r.Method == http.MethodPost:
		body, err := readResource(r)
		if err != nil {
			h.fail(w, err)
			return
		}

		res, err := rh.create(subject, body)
		if err != nil {
			h.fail(w, err)
			return
		}

		w.Header().Set("Location", setLocation(res, location))
		h.write(w, http.StatusCreated, res)
	case id != "" && r.Method == http.MethodGet:
		res, err := rh.find(subject, id)
		if err != nil {
			h.fail(w, err)
			return
		}

		query, err := pscim.ParseQuery(r.URL.Query())
		if err != nil {
			h.fail(w, err)
			return
		}

		setLocation(res, location)
		h.write(w, http.StatusOK, pscim.Project(res, query.Attributes, query.ExcludedAttributes))
	case id != "" && r.Method == http.MethodPut:
		body, err := readResource(r)
		if err != nil {
			h.fail(w, err)
			return
		}

		res, err := rh.replace(subject, id, body)
		if err != nil {
			h.fail(w, err)
			return
		}

		setLocation(res, location)
		h.write(w, http.StatusOK, res)
	case id != "" && r.Method == http.MethodPatch:
		buf, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodySize))
		if err != nil {
			h.fail(w, pscim.NewError(http.StatusBadRequest, "invalidSyntax", "cannot read the request body"))
			return
		}

		patch, err := pscim.ParsePatch(buf)
		if err != nil {
			h.fail(w, err)
			return
		}

		res, err := rh.patch(subject, id, patch)
		if err != nil {
			h.fail(w, err)
			return
		}

		if rh.patchNoBody {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		setLocation(res, location)
		h.write(w, http.StatusOK, res)
	case id != "" && r.Method == http.MethodDelete:
		if err := rh.delete(subject, id); err != nil {
			h.fail(w, err)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	default:
		h.fail(w, pscim.NewError(http.StatusMethodNotAllowed, "", r.Method+" is not supported here"))
	}
}

// subject authenticates the bearer token of the request.
func (h *handler) subject(r *http.Request) (auth.Subject, bool) {
	scheme, plaintext, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(plaintext) == "" {
		return nil, false
	}

	subject, err := h.authenticate(token.Plaintext(strings.TrimSpace(plaintext)))
	if err != nil || subject == nil || !subject.Valid() || !subject.HasPermission(scim.PermProvision) {
		return nil, false
	}

	return subject, true
}

func (h *handler) write(w *statusRecorder, status int, v any) {
	if err := pscim.WriteJSON(w, status, v); err != nil {
		slog.Error("scim: cannot write response", "err", err)
	}
}

func (h *handler) writeList(w *statusRecorder, list []pscim.Resource) {
	h.write(w, http.StatusOK, pscim.ListResponse{TotalResults: len(list), StartIndex: 1, ItemsPerPage: len(list), Resources: list})
}

func (h *handler) fail(w *statusRecorder, err error) {
	e := pscim.AsError(err)
	if e.Status >= 500 {
		slog.Error("scim: request failed", "err", err)
	}

	w.detail = e.Detail
	pscim.WriteError(w, e)
}

func readResource(r *http.Request) (pscim.Resource, error) {
	buf, err := io.ReadAll(io.LimitReader(r.Body, maxBodySize+1))
	if err != nil || len(buf) > maxBodySize {
		return nil, pscim.NewError(http.StatusBadRequest, "invalidSyntax", "cannot read the request body")
	}

	return pscim.ParseResource(buf)
}

// setLocation sets meta.location of the resource and returns it.
func setLocation(res pscim.Resource, collection string) string {
	id, _ := res["id"].(string)
	location := collection + "/" + id
	if meta, ok := res["meta"].(map[string]any); ok {
		meta["location"] = location
	}

	return location
}

// baseURL returns the public address of the endpoints as the client has called them.
func baseURL(r *http.Request, basePath string) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}

	host := r.Host
	if fwd := r.Header.Get("X-Forwarded-Host"); fwd != "" {
		host = strings.TrimSpace(strings.Split(fwd, ",")[0])
	}

	return scheme + "://" + host + "/" + basePath
}

// statusRecorder notes the status and the error detail of a response for the status page.
type statusRecorder struct {
	http.ResponseWriter
	status int
	detail string
}

func (s *statusRecorder) WriteHeader(status int) {
	if s.status == 0 {
		s.status = status
	}

	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}

	return s.ResponseWriter.Write(b)
}
