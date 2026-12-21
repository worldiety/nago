// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"
	"github.com/gorilla/websocket"
	"github.com/laher/mergefs"
	"github.com/vearutop/statigz"
	"github.com/worldiety/option"
	"go.wdy.de/nago/application/image/http"
	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/logging"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/core"
	http2 "go.wdy.de/nago/presentation/core/http"
	"go.wdy.de/nago/presentation/core/http/gorilla"
	"go.wdy.de/nago/presentation/proto"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/program"
)

// RootViewMeta is the metadata attached to a root view at registration time. See [Purpose] and [NoLoginReturn].
type RootViewMeta struct {
	// Purpose describes, in one sentence and in the user's terms, what a person does on this screen. Empty
	// when the registration did not state one.
	Purpose string
	// NoLoginReturn excludes the root view from the return after the sign-in, see [NoLoginReturn].
	NoLoginReturn bool
}

// RootViewOption augments a root view registration with metadata. See [Purpose] and [NoLoginReturn].
type RootViewOption func(*RootViewMeta)

// Purpose states, in one sentence, what a user does on this screen - "review and settle open invoices", not
// "invoice list component".
//
// It is attached to the registration rather than to a menu entry because the registration is the only
// declaration every root view has: not every screen appears in a menu, and menus are rearranged freely.
//
// Its first consumer is the AI assistant, which tells the model where the user currently stands (see
// uicompletion.WindowContext). Applications that describe their screens here get that for free instead of
// maintaining a second, hand-written map of routes that inevitably drifts from the real ones.
func Purpose(text string) RootViewOption {
	return func(m *RootViewMeta) {
		m.Purpose = text
	}
}

// NoLoginReturn lets a user, who signs in by the login of the scaffold on this page, continue on the start page. By
// default, the sign-in leads back to the page with its parameters. Use it for a page, which makes no sense after the
// sign-in, e.g. the one of a link, which works only once.
func NoLoginReturn() RootViewOption {
	return func(m *RootViewMeta) {
		m.NoLoginReturn = true
	}
}

// RootView registers a factory to create a [core.View] within a [core.Scope].
// For example, a web browser will create at least a single ViewRoot for each open tab.
// Note, that leading or succeeding slashes in the factory ids are not allowed, otherwise you can
// use them in arbitrary ways.
// Keep in mind, that web browsers will expose these ids to the user and they become part of your public
// API or contract with the user. A user may bookmark them.
//
// You cannot use path variables. Instead, use [core.Values] to transport a state from one ViewRoot
// (or window) to another.
//
// Optional [RootViewOption]s describe the view; see [Purpose] and [NoLoginReturn].
func (c *Configurator) RootView(viewRootID core.NavigationPath, factory func(wnd core.Window) core.View, opts ...RootViewOption) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	id := proto.RootViewID(viewRootID)
	if !id.Valid() {
		panic(fmt.Errorf("invalid component factory id: %v", id))
	}

	if _, ok := c.factories[id]; ok {
		panic(fmt.Errorf("another factory with id %v has already been registered", id))
	}

	c.factories[id] = factory

	if len(opts) > 0 {
		var meta RootViewMeta
		for _, opt := range opts {
			opt(&meta)
		}

		if c.rootViewMeta == nil {
			c.rootViewMeta = map[proto.RootViewID]RootViewMeta{}
		}

		c.rootViewMeta[id] = meta
	}
}

// hasRootView reports whether a root view is registered at the path.
func (c *Configurator) hasRootView(viewRootID core.NavigationPath) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	_, ok := c.factories[proto.RootViewID(viewRootID)]
	return ok
}

func (c *Configurator) RootViewWithDecoration(viewRootID core.NavigationPath, factory func(wnd core.Window) core.View, opts ...RootViewOption) {
	c.RootView(viewRootID, c.DecorateRootView(factory), opts...)
}

// A RootViewInterceptor may replace the view of every root view, e.g. to show a setup page instead of any other
// page as long as an instance has not been set up. It returns false to render the requested root view. It is
// invoked on every render, so it must be cheap.
type RootViewInterceptor func(wnd core.Window) (core.View, bool)

// AddRootViewInterceptor installs an interceptor for all root views. Interceptors are asked in the order of their
// installation and the first one wins. They must be installed before the application starts.
func (c *Configurator) AddRootViewInterceptor(interceptor RootViewInterceptor) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.rootViewInterceptors = append(c.rootViewInterceptors, interceptor)
}

// RootViewMetaOf returns the metadata registered for the given root view. The zero value is returned for a
// view that was registered without any [RootViewOption], which is the normal case. Like for the view itself, a path
// without a registration of its own belongs to the wildcard, which matches it.
func (c *Configurator) RootViewMetaOf(viewRootID core.NavigationPath) RootViewMeta {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	id := proto.RootViewID(viewRootID)
	if _, ok := c.factories[id]; !ok {
		for pattern, meta := range c.rootViewMeta {
			if pattern.IsWildcard() && pattern.Matches(id) {
				return meta
			}
		}
	}

	return c.rootViewMeta[id]
}

// RootViewMetas returns the metadata of all root views that were registered with one.
func (c *Configurator) RootViewMetas() map[proto.RootViewID]RootViewMeta {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	return maps.Clone(c.rootViewMeta)
}

// RootViews returns the list of registered root views.
func (c *Configurator) RootViews() map[proto.RootViewID]func(wnd core.Window) core.View {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	return maps.Clone(c.factories)
}

// Serve registers the given filesystem to be served by the application.
// See also [Configurator.Filesystems].
func (c *Configurator) Serve(fsys fs.FS) *Configurator {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.fsys = append(c.fsys, fsys)
	return c
}

// Filesystems returns the list of file systems that are served by the application at the point of calling.
// See also [Configurator.Serve].
func (c *Configurator) Filesystems() []fs.FS {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	return slices.Clone(c.fsys)
}

// sharedStream is a stream of [core.Window.AsURI] with the owner, who may follow its link.
type sharedStream struct {
	open  func() (io.Reader, error)
	owner core.LinkOwner
}

// linkTransferLimit bounds the transfer of a download or a shared stream. A transfer may take hours, e.g. a zip of
// files from an S3 store, and is not cut when its window goes away, thus it is aborted at its first write after this
// limit. A source, which stops delivering without writing, is not aborted.
var linkTransferLimit = 24 * time.Hour

// limitTransfer aborts the response at its first write after [linkTransferLimit]. The returned function lifts the
// limit again, which the server would otherwise keep for the next request of a kept-alive connection.
func limitTransfer(w http.ResponseWriter) (lift func()) {
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Now().Add(linkTransferLimit)); err != nil {
		slog.Error("cannot limit the transfer of a link", "err", err)
		return func() {}
	}

	return func() {
		_ = rc.SetWriteDeadline(time.Time{})
	}
}

func nameAndMime(options core.ExportFilesOptions) (name, mimetype string) {
	total := len(options.Files)
	if total == 0 {
		return
	}

	if total > 1 {
		mimetype = "application/zip"
		name = "files.zip"
		return
	}

	if len(options.Files) == 1 {
		name = options.Files[0].Name()
		mimetype, _ = options.Files[0].MimeType()
		if mimetype == "" {
			mimetype = mime.TypeByExtension(filepath.Ext(name))
		}

		return
	}

	return
}

// NewInProcessApplication applies the configured migrations and creates the core application without any HTTP
// server or websocket endpoints. Windows are connected directly using [core.Application.Connect] and an
// in-process [core.EventChannel]. This is intended for in-process drivers like the nagotest package.
// The returned application must be released using [core.Application.Destroy], which also releases this
// Configurator.
func (c *Configurator) NewInProcessApplication() (*core.Application, error) {
	if mg := c.migrations; mg != nil {
		if err := mg.Apply(c.Context()); err != nil {
			return nil, fmt.Errorf("cannot apply migrations: %w", err)
		}
	}

	app := c.newCoreApplication()
	app.AddDestructor(c.done)
	return app, nil
}

// NewHTTPHandler applies the configured migrations and creates the HTTP handler of the application including all
// endpoints and the websocket, without starting a server. This is intended for embedding or tests, e.g. using
// httptest. The returned application must be released using [core.Application.Destroy], which also releases
// this Configurator.
func (c *Configurator) NewHTTPHandler() (http.Handler, *core.Application, error) {
	if mg := c.migrations; mg != nil {
		if err := mg.Apply(c.Context()); err != nil {
			return nil, nil, fmt.Errorf("cannot apply migrations: %w", err)
		}
	}

	handler := c.newHandler()
	app := c.app.Load()
	app.AddDestructor(c.done)
	return handler, app, nil
}

// newCoreApplication creates the transport independent core application and assigns it to c.app.
func (c *Configurator) newCoreApplication() *core.Application {
	if _, ok := c.factories["_"]; !ok {
		c.RootView("_", func(wnd core.Window) core.View {
			return c.DecorateRootView(func(wnd core.Window) core.View {
				return alert.NotFound()
			})(wnd)
		})
	}

	interceptors := slices.Clone(c.rootViewInterceptors)
	factories := map[proto.RootViewID]core.ComponentFactory{}
	for id, f := range c.factories {
		factories[id] = func(scope core.Window) core.View {
			for _, intercept := range interceptors {
				if view, ok := intercept(scope); ok {
					return view
				}
			}

			return f(scope)
		}
	}

	sessionMgmt, err := c.SessionManagement()
	if err != nil {
		panic(fmt.Errorf("session management is not optional anymore: %v", err))
	}

	tmpDir := filepath.Join(c.dataDir, dataDirTmp)
	slog.Info("tmp directory updated", "dir", tmpDir)
	key, err := c.MasterKey()
	if err != nil {
		panic(fmt.Errorf("could not get master key: %v", err))
	}

	getAnonUser := std.Must(c.UserManagement()).UseCases.GetAnonUser // user management is also not optional anymore

	app2 := core.NewApplication(
		c.Context(),
		tmpDir,
		factories,
		c.onWindowCreatedObservers,
		c.fps,
		sessionMgmt.UseCases.FindUserSessionByID,
		key,
		c.eventBus,
		getAnonUser,
		sessionMgmt.UseCases.Logout,
	)
	app2.SetDebug(c.IsDebug())
	app2.AddDestructor(func() {
		if err := c.stores.Close(); err != nil {
			slog.Error("cannot close stores", "err", err.Error())
		}
	})

	app2.SetID(c.applicationID)
	for scheme, m := range c.colorSets {
		for _, set := range m {
			app2.UpdateColorSet(scheme, set)
		}
	}

	app2.SetName(c.applicationName)
	app2.SetVersion(c.applicationVersion)
	app2.SetAppIcon(core.URI(c.appIconUri))

	// Goroutines of the application, e.g. a scheduler, may already update the theme. Publishing the application,
	// reading the stored theme and applying it happen under the same lock as such an update, so an update is
	// either read here or applied afterwards, and never lost.
	themes := option.Must(c.ThemeManagement())
	c.themeMutex.Lock()
	c.app.Store(app2)
	colors := option.Must(themes.UseCases.ReadColors(user.SU()))
	app2.UpdateColorSet(core.Dark, colors.Dark)
	app2.UpdateColorSet(core.Light, colors.Light)

	fonts := option.Must(themes.UseCases.ReadFonts(user.SU()))
	app2.UpdateFonts(fonts)
	c.themeMutex.Unlock()

	// TODO we are in a weired order here
	app2.AddDestructor(c.callDestructors)

	return app2
}

func (c *Configurator) newHandler() http.Handler {
	app2 := c.newCoreApplication()

	downloadStreams := map[string]sharedStream{}
	var downloadFilesMutex sync.Mutex

	r := chi.NewRouter()

	app2.SetOnSendFiles(func(scope *core.Scope, token string, options core.ExportFilesOptions) error {
		if len(options.Files) == 0 {
			return fmt.Errorf("no files to send")
		}

		name, mimetype := nameAndMime(options)

		scope.Publish(&proto.SendMultipleRequested{
			Resources: []proto.Resource{
				{
					Name:     proto.Str(name),
					URI:      proto.URI("/api/ora/v1/download?token=" + url.QueryEscape(token)),
					MimeType: proto.Str(mimetype),
				},
			},
		})

		return nil
	})

	app2.SetOnShareStream(func(scope *core.Scope, f func() (io.Reader, error)) (core.URI, error) {
		downloadFilesMutex.Lock()
		defer downloadFilesMutex.Unlock()

		token := string(proto.NewScopeID())

		scope.AddOnDestroyObserver(func() {
			downloadFilesMutex.Lock()
			defer downloadFilesMutex.Unlock()
			delete(downloadStreams, token)
		})

		uri := core.URI("/api/ora/v1/share?token=" + token)
		downloadStreams[token] = sharedStream{open: f, owner: scope.LinkOwner()}
		return uri, nil
	})

	if c.IsDebug() {
		r.Use(
			cors.Handler(cors.Options{
				AllowedOrigins: []string{"http://*"},
				AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
				AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
				ExposedHeaders: []string{"Link"},
				// no page of another origin reads a response with the session of the user, e.g. another port of the
				// same machine; the development server of the frontend proxies /api and /wire, see vite.config.ts
				AllowCredentials: false,
				MaxAge:           300, // Maximum value not ignored by any of major browsers
			}),
		)
		c.defaultLogger().Warn("using debug cors settings")
	}
	r.Use(
		c.loggerMiddleware,
	)

	r.Mount("/api/nago/v1/instance", http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		type instanceResponse struct {
			ID string `json:"id"`
		}

		v := instanceResponse{ID: app2.Instance()}
		if err := json.NewEncoder(writer).Encode(v); err != nil {
			slog.Error("cannot encode instance response", "err", err.Error())
			return
		}

	}))

	// the translated programs of components like threejs and canvas2, see package program
	r.Mount(program.BundlePath, program.SessionHandler(func(r *http.Request) string {
		id, _ := c.sessionIDOf(r)
		return id
	}))

	// Serve the configured application icon under the static favicon paths referenced by index.html.
	faviconHandler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if c.appIconUri == "" {
			http.NotFound(writer, request)
			return
		}

		http.Redirect(writer, request, string(c.appIconUri), http.StatusFound)
	})
	r.Mount("/favicon.svg", faviconHandler)
	r.Mount("/favicon.ico", faviconHandler)

	if len(c.fsys) > 0 {
		c.defaultLogger().Info("serving fsys assets")
		assets := statigz.FileServer(mergefs.Merge(c.fsys...).(mergefs.MergedFS), statigz.EncodeOnInit)
		embeddablePages := slices.Clone(c.embeddablePages)
		r.Mount("/", http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			switch id, migrate := c.sessionIDOf(request); {
			case isForeignFrameNavigation(request) && embeddable(embeddablePages, request.URL.Path):
				// only this navigation tells that the page is embedded, thus its answer always issues the embedded
				// cookie and must not come from the cache without asking, see Configurator.EmbeddablePages
				writer.Header().Set("Cache-Control", "no-cache")
				if cookie := c.newEmbeddedSessionCookie(request); cookie != nil {
					http.SetCookie(writer, cookie)
				}
			case migrate:
				http.SetCookie(writer, c.newSessionCookie(request, id))
				http.SetCookie(writer, expiredPlainSessionCookie())
			case id == "" && mayIssueSessionCookie(request):
				http.SetCookie(writer, c.newSessionCookie(request, string(proto.NewScopeID())))
			}

			if strings.HasPrefix(request.URL.Path, "/api/doc") {
				assets.ServeHTTP(writer, request)
				return
			}

			dir := filepath.Dir(request.URL.Path)
			/*if strings.HasPrefix(base,"index"){
				request.URL.Path = "/"
			}*/

			if dir != "" &&
				!(strings.HasPrefix(dir, "/modern") || strings.HasPrefix(dir, "/legacy")) {
				request.URL.Path = "/"
				assets.ServeHTTP(writer, request)
				return
			}

			assets.ServeHTTP(writer, request)
		}))

	}

	// The former endpoint /api/nago/v1/session/restore set the session cookie to any id encrypted with the master
	// key, which the frontend kept in its local storage during an http flow. Since the cookie is SameSite=Lax, it is
	// sent on the redirect back from an identity provider, so the workaround is gone. It undermined the http-only
	// cookie and accepted ids without expiry.

	r.Mount("/api/nago/v1/manifest.json", http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		type icon struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		}

		type manifest struct {
			Name            string `json:"name"`
			ShortName       string `json:"short_name"`
			StartUrl        string `json:"start_url"`
			Display         string `json:"display"`
			BackgroundColor string `json:"background_color"`
			ThemeColor      string `json:"theme_color"`

			Icons []icon `json:"icons"`
		}

		buf, err := json.Marshal(manifest{
			Name:      c.applicationName,
			ShortName: c.applicationName,
			StartUrl:  "/",
			Display:   "standalone",
			Icons: []icon{
				{
					Src:   string(c.pwaIcon),
					Sizes: "512x512",
					Type:  "image/png",
				},
			},
		})

		if err != nil {
			slog.Error("failed to marshal manifest", "err", err.Error())
		}

		writer.Header().Add("Content-Type", "application/manifest+json")
		writer.Write(buf)
	}))

	r.Mount("/api/ora/v1/share", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		downloadFilesMutex.Lock()
		download, ok := downloadStreams[token]
		downloadFilesMutex.Unlock()

		// like a download, the stream belongs to the session and the user of its window
		requester, _ := c.sessionIDOf(r)
		if !ok || !app2.MayFollow(download.owner, session.ID(requester)) {
			// TODO how to make DOS or id brute force attacks harder?
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}

		defer limitTransfer(w)()
		reader, err := download.open()
		if errors.Is(err, fs.ErrNotExist) {
			// the content is gone or not offered anymore, which is no failure of the server
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("cannot open shared stream", "token", token, "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		defer core.Release(reader)

		// a stream may be the file of a user, e.g. an SVG, which must not run in the origin of the application, if
		// someone opens its address as a page
		mediaType := "application/octet-stream"
		if mt, ok := reader.(core.ReaderWithMimeType); ok && mt.MimeType() != "" {
			mediaType = mt.MimeType()
		}
		http2.IsolateContent(w.Header(), mediaType)

		w.Header().Set("Cache-Control", "No-Store")

		// a seekable stream answers range requests, without which e.g. Safari plays no video at all
		if seeker, ok := reader.(io.ReadSeeker); ok {
			http.ServeContent(w, r, "", time.Time{}, seeker)
			return
		}

		if _, err := io.Copy(w, reader); err != nil {
			slog.Error("cannot write shared stream", "token", token, "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}

	}))

	r.Mount("/api/ora/v1/download", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// a refusal of another session or user answers like an unknown token, see core.LinkOwner
		requester, _ := c.sessionIDOf(r)
		options, ok := app2.Download(r.URL.Query().Get("token"), session.ID(requester))
		if !ok {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}

		defer limitTransfer(w)()

		now := time.Now()
		name, mimetype := nameAndMime(options)
		multiple := len(options.Files) > 1
		if multiple {
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
			w.Header().Set("Content-Type", "application/zip")
			zipWriter := zip.NewWriter(w)
			defer zipWriter.Close()

			for _, file := range options.Files {
				header := &zip.FileHeader{
					Name:     file.Name(),
					Method:   zip.Deflate,
					Modified: now,
				}
				f, err := zipWriter.CreateHeader(header)
				if err != nil {
					slog.Error("failed to open create zip file entry", "file", file.Name(), "err", err)
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}

				if _, err := file.Transfer(f); err != nil {
					slog.Error("failed to write file body into zip entry", "file", file.Name(), "err", err)
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			}

			return
		}

		// single file case, push file
		if len(options.Files) > 0 {
			file := options.Files[0]
			w.Header().Set("Content-Type", mimetype)
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))

			if _, err := file.Transfer(w); err != nil {
				slog.Error("cannot write pull file", "file", file.Name, "err", err)
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			}

			return
		}

	}))

	r.Mount("/api/ora/v1/upload", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// only the session, which owns the window, may upload into it, see core.Application.ConnectSession
		requester, _ := c.sessionIDOf(r)
		uploadHandler(func(scopeID proto.ScopeID, uploadID string) (core.ImportFilesOptions, bool) {
			return app2.ImportFilesOptions(scopeID, uploadID, session.ID(requester))
		})(w, r)
	}))

	images := option.Must(c.ImageManagement())
	if c.imageAccess == nil {
		r.Mount(httpimage.Endpoint, httpimage.NewHandler(images.UseCases.LoadBestFit))
	} else {
		sessions := std.Must(c.SessionManagement())
		users := std.Must(c.UserManagement())
		r.Mount(httpimage.Endpoint, http2.NewSessionSubjectHandlerFunc(
			func(r *http.Request) session.ID {
				id, _ := c.sessionIDOf(r)
				return session.ID(id)
			},
			sessions.UseCases.FindUserSessionByID,
			users.UseCases.SubjectFromUser,
			users.UseCases.GetAnonUser,
			httpimage.NewSubjectHandler(images.UseCases.LoadBestFit, c.imageAccess),
		))
	}

	if c.sitemap != nil {
		r.Mount("/sitemap.xml", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")

			buf, err := xml.MarshalIndent(c.sitemap, "", "  ")
			if err != nil {
				slog.Error("failed to marshal sitemap", "err", err)
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
				return
			}

			if _, err := w.Write([]byte(xml.Header)); err != nil {
				slog.Error("failed to write sitemap xml header", "err", err)
				return
			}

			if _, err := w.Write(buf); err != nil {
				slog.Error("failed to write sitemap body", "err", err)
			}
		}))
	}

	httpWire := newHTTPWire(c, app2)
	r.Mount("/wire", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c.contextPath.Load() == nil {
			c.contextPath.Store(&r.Host)
		}

		if httpWire.serve(w, r) {
			return
		}

		logger := logging.FromContext(r.Context())
		//logger.Info("wire is called, before upgrade")
		queryParams := r.URL.Query()
		scopeID := queryParams.Get("_sid")
		_ = logger
		var upgrader = websocket.Upgrader{
			CheckOrigin:       c.checkWireOrigin,
			EnableCompression: true,
		} // use default options
		sessionID, cookies := c.wireSession(r)
		var responseHeader http.Header
		for _, cookie := range cookies {
			if responseHeader == nil {
				responseHeader = http.Header{}
			}

			responseHeader.Add("Set-Cookie", cookie.String())
		}

		conn, err := upgrader.Upgrade(w, r, responseHeader)
		if err != nil {
			log.Print("upgrade:", err)
			slog.Info("http websocket upgrade failed", "err", err, "id", logging.Secret(string(scopeID)))
			return
		}
		defer conn.Close()

		conn.EnableWriteCompression(true)

		//logger.Info("wire upgrade to websocket success", "id", scopeID)

		// todo new
		defer func() {
			if r := recover(); r != nil {
				fmt.Println(r)
				debug.PrintStack()
			}
		}()
		channel := gorilla.NewWebsocketChannel(conn)
		// the session comes from the http-only cookie, which the client cannot override over the wire, and only the
		// session, which created a window, may connect to it again
		scope, ok := app2.ConnectSession(channel, proto.ScopeID(scopeID), session.ID(sessionID))
		if !ok {
			// nothing of the window is sent: the browser loads the page again and gets a window of its own
			if err := core.RequestReload(channel); err != nil {
				slog.Info("cannot request a reload of a refused websocket", "err", err, "id", logging.Secret(scopeID))
			}

			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "window of another session"), time.Now().Add(time.Second))
			return
		}

		// a scope expires a minute after the last message, see core.Scope.Tick, and the ping of the frontend is
		// throttled in a background tab, so the pongs of the browser keep the scope of an open connection alive
		stopKeepAlive := channel.KeepAlive(wireKeepAlive, scope.Tick)
		defer stopKeepAlive()
		//defer scope.Destroy() we don't want that, the client cannot recover through a new channel otherwise

		if err := channel.Loop(); err != nil {
			//slog.Error("websocket channel loop failed", slog.Any("err", err), "id", scopeID)
			scope.Disconnect(channel) // we cannot use that anymore, so clean it up, unless the client already reconnected
			return
		}

	}))

	for _, endpoint := range c.rawEndpoint {
		if endpoint.method == "" {
			r.Mount(endpoint.pattern, endpoint.handler)
		} else {
			r.Method(endpoint.method, endpoint.pattern, endpoint.handler)
		}
	}

	for _, route := range r.Routes() {
		slog.Info("routes", "route", route.Pattern)
	}

	return r
}

// CtxRootViewPurpose is the context value under which a lookup of registered [RootViewMeta] is published.
//
// It exists so that packages which must not import this one - the AI assistant UI, for instance - can still
// ask what a route is for, using core.FromContext[RootViewPurposeLookup](wnd.Context(), CtxRootViewPurpose).
// defaultMaxUploadBytes limits an upload, whose import has no limit of its own. [core.Window.ImportFiles] sets the
// same default, so it only applies to an import, which has been registered differently.
const defaultMaxUploadBytes = 512 * 1024 * 1024

// multipartOverhead is the room of an upload for the boundaries and the part headers next to the file. The frontend
// sends one file per request, so a few KiB would do, but a long file name must not fail.
const multipartOverhead = 64 * 1024

// uploadHandler receives the files of an import, which a window has requested by [core.Window.ImportFiles]. The
// request may not exceed the MaxBytes of the import, otherwise it is answered with 413 and the import does not
// complete, because the frontend may ignore the limit.
func uploadHandler(importOptions func(scopeID proto.ScopeID, uploadID string) (core.ImportFilesOptions, bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slog.Info("received upload request")
		// we support currently only multipart upload forms
		scopeID := proto.ScopeID(r.Header.Get("x-scope"))
		if len(scopeID) < 32 {
			slog.Error("upload request has a weired x-scope id", "id", logging.Secret(string(scopeID)))
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}

		uploadId := uploadReceiver(r)
		if uploadId == "" {
			slog.Error("upload request has no parseable x-receiver header")
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}

		if !strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
			slog.Error("upload request must be multipart form", "content-type", r.Header.Get("Content-Type"))
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}

		// look up the import before reading the body, so that an unknown import costs no temp space
		importer, ok := importOptions(scopeID, uploadId)
		if !ok {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}

		maxBytes := importer.MaxBytes
		if maxBytes <= 0 {
			maxBytes = defaultMaxUploadBytes
		}

		// The server removes the temporary files only of the request it has created, but the router and the logger
		// hand over copies of it. Deferred, because neither an error nor an import which panics may leave them.
		defer func() {
			if r.MultipartForm == nil {
				return
			}

			if err := r.MultipartForm.RemoveAll(); err != nil {
				slog.Error("cannot remove the temporary files of an upload", "id", uploadId, "err", err)
			}
		}()

		// 1MiB in memory, the rest is in a temporary file until the import completes
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes+multipartOverhead)
		if err := r.ParseMultipartForm(1024 * 1024); err != nil {
			if maxErr, ok := errors.AsType[*http.MaxBytesError](err); ok {
				slog.Error("upload exceeds the limit of its import", "id", uploadId, "limit", maxErr.Limit)
				http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
				return
			}

			slog.Error("cannot parse multipart form", "err", err)
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}

		var files []core.File
		for _, headers := range r.MultipartForm.File {
			// we don't care about specific field names and instead just collect everything what looks like a file
			for _, header := range headers {
				files = append(files, core.NewMultipartFile(header))
			}
		}

		importer.OnCompletion(files)

		slog.Info("multipart upload complete")
	}
}

// uploadReceiver returns the import id of an upload. The frontend percent-encodes it, because a browser sends a
// header value as Latin-1, which turns an id like "Datei wählen" into invalid UTF-8.
func uploadReceiver(r *http.Request) string {
	raw := r.Header.Get("x-receiver")
	id, err := url.PathUnescape(raw)
	if err != nil {
		return raw
	}

	return id
}

// wireKeepAlive is the interval of the websocket pings of the server. A scope expires a minute after its last
// message, so it leaves room for two lost pongs.
const wireKeepAlive = 20 * time.Second

const CtxRootViewPurpose = "nago.rootview.purpose"

// RootViewPurposeLookup answers what the given route is for. The second result is false for routes that were
// registered without a [Purpose], which is the normal case. It is an alias of the plain function type, because
// core.FromContext matches a context value by a type assertion: a package which must not import this one, like the
// AI assistant UI, asks with the same plain function type and finds it.
type RootViewPurposeLookup = func(path core.NavigationPath) (string, bool)

// publishRootViewPurposes makes the registered purposes readable through the window context.
func (c *Configurator) publishRootViewPurposes() {
	c.AddContextValue(core.ContextValue(CtxRootViewPurpose, RootViewPurposeLookup(func(path core.NavigationPath) (string, bool) {
		meta := c.RootViewMetaOf(path)
		return meta.Purpose, meta.Purpose != ""
	})))
}
