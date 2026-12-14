// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package application

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"go.wdy.de/nago/application/admin"
	"go.wdy.de/nago/application/backup"
	httpimage "go.wdy.de/nago/application/image/http"
	"go.wdy.de/nago/application/migration"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/application/theme"
	uiuser "go.wdy.de/nago/application/user/ui"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/blob"
	"go.wdy.de/nago/pkg/data/json"
	"go.wdy.de/nago/pkg/events"
	"go.wdy.de/nago/pkg/ndb"
	"go.wdy.de/nago/pkg/sitemap"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

type EntityStorageFactory interface {
	EntityStore(bucketName string) (blob.Store, error)
}

type BlobStorageFactory interface {
	BlobStore(bucketName string) (blob.Store, error)
}

type Configurator struct {
	stores                     *LocalStores
	storesMutex                sync.Mutex
	ndbMutex                   sync.Mutex
	ndbs                       map[string]*ndb.DB // cache of opened ndb databases, keyed by resolved absolute path
	origCtx                    context.Context
	mutCtx                     atomic.Pointer[context.Context] // we are in the configuration phase and chaining the contexts over complicates things
	done                       context.CancelFunc
	logger                     *slog.Logger
	debug                      atomic.Bool
	fsys                       []fs.FS
	host                       string
	port                       int
	scheme                     string
	applicationID              core.ApplicationID
	applicationName            string
	applicationVersion         string
	applicationSemanticVersion string
	pwaIcon                    core.URI
	dataDir                    string
	restoreMutex               sync.Mutex
	restoreChecked             map[string]bool // the data directories, whose pending restore has been completed
	restart                    atomic.Bool     // Run starts the application again, see requestRestart
	backupSourcesMutex         sync.Mutex
	addedBackupSources         []backup.Source // the sources of the application, see AddBackupSource
	factories                  map[proto.RootViewID]func(wnd core.Window) core.View
	rootViewMeta               map[proto.RootViewID]RootViewMeta
	rootViewInterceptors       []RootViewInterceptor
	onWindowCreatedObservers   []core.OnWindowCreatedObserver
	destructorsMutex           sync.Mutex
	destructors                []func()                         // guarded by destructorsMutex
	app                        atomic.Pointer[core.Application] // nil until the application has been built
	themeMutex                 sync.Mutex                       // orders building the application and theme updates
	themeDefaults              atomic.Pointer[theme.Colors]     // proposal of the application, see SetThemeDefaults
	rawEndpoint                []rawEndpoint
	colorSets                  map[core.ColorScheme]map[core.NamespaceName]core.ColorSet
	appIconUri                 proto.URI
	fps                        int

	mutex                  sync.Mutex
	systemServices         []core.CtxOption
	systemServicesModified atomic.Bool
	mailManagement         *MailManagement
	mailManagementMutator  func(*MailManagement)
	userManagement         *UserManagement
	roleManagement         *RoleManagement
	settingsManagement     *SettingsManagement
	adminManagement        *AdminManagement
	adminManagementGroups  []func(uid auth.Subject) admin.Group
	adminManagementMutator func(m *AdminManagement)
	accountSections        []uiuser.AccountSections
	profileSections        []uiuser.ProfileSections
	sessionManagement      *SessionManagement
	permissionManagement   *PermissionManagement
	groupManagement        *GroupManagement
	imageManagement        *ImageManagement
	imageAccess            httpimage.Access
	backupManagement       *BackupManagement
	secretManagement       *SecretManagement
	templateManagement     *TemplateManagement
	themeManagement        *ThemeManagement
	tokenManagement        *TokenManagement
	decorator              Decorator
	eventBus               events.EventBus
	contextPath            atomic.Pointer[string]
	cookiePolicy           cookiePolicy
	embeddablePages        []proto.RootViewID
	noFooter               []core.NavigationPath
	bodyFullSize           []core.NavigationPath
	migrations             *migration.Migrations
	rdb                    *rebac.DB
	oneShot                bool

	sitemap *sitemap.Sitemap
}

// NewConfigurator returns a configurator, whose stores remain open until the application created from it is destroyed.
// See [Configure] to run an application. A test uses the package nagotest instead, which closes them.
func NewConfigurator() *Configurator {
	printEnv()

	ctx, done := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)

	var buildInfo string
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				buildInfo = setting.Value
				break
			}
		}
	}

	if buildInfo == "" {
		buildInfo = fmt.Sprintf("%s %s", runtime.GOOS, runtime.GOARCH)
	}

	// the following line initializes the mutable, shared, singleton context value lookup to avoid o(n) context lookup regression
	ctx = core.WithContext(ctx, core.ContextValue("_nago", true))

	cfg := &Configurator{
		colorSets: map[core.ColorScheme]map[core.NamespaceName]core.ColorSet{
			core.Dark:  {},
			core.Light: {},
		},
		applicationSemanticVersion: "0.0.0",

		fps:                10,
		origCtx:            ctx,
		done:               done,
		factories:          map[proto.RootViewID]func(wnd core.Window) core.View{},
		applicationName:    filepath.Base(os.Args[0]),
		applicationVersion: buildInfo,
		eventBus:           events.NewEventBus(),
	}

	cfg.debug.Store(strings.Contains(strings.ToLower(runtime.GOOS), "windows") || strings.Contains(strings.ToLower(runtime.GOOS), "darwin"))

	cfg.cookiePolicy = determineCookiePolicy()

	cfg.AddContextValue(core.ContextValue("", cfg.eventBus))
	cfg.publishRootViewPurposes()

	return cfg
}

func printEnv() {
	for _, s := range os.Environ() {
		slog.Info(maskEnv(s))
	}
}

// secretEnvHints are case-insensitive parts of environment variable names, whose values must not be logged.
// Harmless names like KEYBOARD_LAYOUT or PWD are masked as well, which only hides their value.
var secretEnvHints = []string{"secret", "token", "key", "pass", "pw", "credential", "auth", "dsn", "cert", "private", "cookie", "session", "email"}

// envURLCredentials matches the credentials of a URL or DSN, like postgres://user:pass@host or
// user:pass@tcp(host)/db, whose password must not be logged, whatever the name of the variable is.
var envURLCredentials = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)?([^\s:@/]+):([^\s@/]+)@`)

// maskEnv hides the value of an environment variable in the form KEY=VALUE, if its key hints at a secret.
// Otherwise, only passwords within URLs are hidden.
func maskEnv(kv string) string {
	key, value, ok := strings.Cut(kv, "=")
	if !ok || value == "" {
		return kv
	}

	lower := strings.ToLower(key)
	for _, hint := range secretEnvHints {
		if strings.Contains(lower, hint) {
			return key + "=***"
		}
	}

	return key + "=" + envURLCredentials.ReplaceAllString(value, "${1}${2}:***@")
}

type envVarConfig struct {
	key      string
	required bool
	cb       func(envVarConfig, string, *Configurator, *slog.Logger) error
}

var envConfig = []envVarConfig{
	{
		key:      "HOST",
		required: false,
		cb: func(env envVarConfig, s string, cfg *Configurator, logger *slog.Logger) error {
			cfg.SetHost(s)
			return nil
		},
	},
	// deprecated
	{
		key:      "NAGO_HOST",
		required: false,
		cb: func(env envVarConfig, s string, cfg *Configurator, logger *slog.Logger) error {
			cfg.SetHost(s)
			return nil
		},
	},
	{
		key:      "PORT",
		required: false,
		cb: func(env envVarConfig, s string, cfg *Configurator, logger *slog.Logger) error {
			parsed, err := strconv.Atoi(s)
			if err != nil {
				return fmt.Errorf("invalid port value %v in %s: %w", s, env.key, err)
			}
			cfg.port = parsed
			return nil
		},
	},
	// deprecated
	{
		key:      "NAGO_PORT",
		required: false,
		cb: func(env envVarConfig, s string, cfg *Configurator, logger *slog.Logger) error {
			parsed, err := strconv.Atoi(s)
			if err != nil {
				return fmt.Errorf("invalid port value %v in %s: %w", s, env.key, err)
			}
			cfg.port = parsed
			return nil
		},
	},
	{
		key:      "HOSTNAME",
		required: false,
		cb: func(config envVarConfig, s string, cfg *Configurator, logger *slog.Logger) error {
			if s != "" {
				cfg.SetContextPath("https://" + s)
			} else {
				cfg.SetContextPath("http://localhost" + s)
			}

			return nil
		},
	},
}

func (c *Configurator) LoadConfigFromEnv() {
	logger := c.defaultLogger()
	for _, envVar := range envConfig {
		readFromEnv := os.Getenv(envVar.key)
		if readFromEnv == "" {
			if envVar.required {
				panic(fmt.Sprintf("Required environment variable %s not found", envVar.key))
			}
			continue
		}

		if err := envVar.cb(envVar, readFromEnv, c, logger); err != nil {
			panic(fmt.Sprintf("failed to set config from env var %s: %v", envVar.key, err))
		}
	}
}

func (c *Configurator) AddContextValue(opts ...core.CtxOption) *Configurator {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.systemServices = append(c.systemServices, opts...)
	c.systemServicesModified.Store(true)
	return c
}

func (c *Configurator) AddOnWindowCreatedObserver(observer core.OnWindowCreatedObserver) *Configurator {
	c.onWindowCreatedObservers = append(c.onWindowCreatedObservers, observer)
	return c
}

// OnDestroy registers a function, which is called once, when the application is destroyed. It may also be registered
// while the application is already running.
func (c *Configurator) OnDestroy(f func()) {
	c.destructorsMutex.Lock()
	defer c.destructorsMutex.Unlock()

	c.destructors = append(c.destructors, f)
}

// callDestructors calls the functions of [Configurator.OnDestroy], which have not been called yet.
func (c *Configurator) callDestructors() {
	c.destructorsMutex.Lock()
	destructors := c.destructors
	c.destructors = nil
	c.destructorsMutex.Unlock()

	for _, destructor := range destructors {
		destructor()
	}
}

// NoFooter appends the given paths to the internal no footer path list. This is useful to omit the footer
// for technical pages, which are only available after authentication and accepting all legal details and
// to save space and improve readability
func (c *Configurator) NoFooter(p ...core.NavigationPath) *Configurator {
	c.noFooter = append(c.noFooter, p...)
	return c
}

// BodyFullSize appends the given paths to the internal full body width path list.
// This is useful to use the entire screen width. Normally, the body is limited to a certain width to improve
// readability.
func (c *Configurator) BodyFullSize(p ...core.NavigationPath) *Configurator {
	c.bodyFullSize = append(c.bodyFullSize, p...)
	return c
}

func (c *Configurator) GetNoFooter() []core.NavigationPath {
	return c.noFooter
}

// AppIcon sets the icon of the application
//
// Warning: Older Safari versions (< 26) don't support .svg files
func (c *Configurator) AppIcon(ico core.URI) *core.Application {
	c.appIconUri = proto.URI(ico)
	return c.app.Load()
}

// DataDir returns the most private data directory, which is accessible. If not manually set, initialize as follows:
//   - use STATE_DIRECTORY from systemd, if defined or
//   - use user home if available or
//   - use working dir if available or
//   - use temp dir if available
//   - append .nago/<application id>
//   - ensure directory with 0700 to only allow owner to access
func (c *Configurator) DataDir() string {
	if c.dataDir == "" {
		if sysdStateDir, ok := os.LookupEnv("STATE_DIRECTORY"); ok {
			c.dataDir = strings.Split(sysdStateDir, ":")[0]
		}
	}

	if c.dataDir == "" {
		dataDir, err := os.UserHomeDir()
		if err != nil {
			slog.Error("cannot get user home dir", "err", err)
			cwd, err := os.Getwd()
			if err != nil {
				slog.Error("cannot get current working directory", "err", err)
				dataDir = os.TempDir()
			}

			dataDir = cwd
		}

		dataDir = filepath.Join(dataDir, ".nago", string(c.ApplicationID()))

		_ = os.MkdirAll(dataDir, 0700) // security: only owner can read,write,exec
		c.SetDataDir(dataDir)
	}

	c.applyPendingRestore(c.dataDir)
	return c.dataDir
}

func (c *Configurator) SetDataDir(dir string) {
	c.dataDir = dir
	slog.Info("data directory updated", slog.String("dir", c.dataDir))
}

// SetFPS sets the internal application-wide update rate, at which state-induced rendering shall at most happen.
// This will cause a linear overhead depending on the amount of active scopes and states. Default is 10fps, which
// means that the application will check in 100ms slices, if a state has changed within a window and trigger a render.
// The higher the fps, the more CPU cycles will be burned. Keep in mind, that you have a website with a
// high-latency and small throughput channel. If you are unsure, if you need to adjust this, you probably won't need
// it.
func (c *Configurator) SetFPS(fps int) {
	c.fps = fps
}

// ContextPath returns something like localhost:3000 or whatever has been set or autodetected.
// It should contain the primary DNS name and port and eventually a path postfix, whatever is necessary.
// This path may be validated against any requests and is used when generating links.
// If undefined, it is taken from the first http wire request and represents the host part.
func (c *Configurator) ContextPath() string {
	if s := c.contextPath.Load(); s != nil {
		return *s
	}

	return ""
}

func (c *Configurator) ContextPathURI(path string, query core.Values) string {
	p := c.ContextPath()
	if p == "" {
		p = fmt.Sprintf("http://localhost:%d", c.getPort())
	}

	if !strings.HasSuffix(p, "/") {
		p = p + "/"
	}

	path = strings.TrimPrefix(path, "/")

	p += path

	if query != nil {
		p += "?" + query.URLEncode()
	}

	if !strings.HasPrefix(p, "http") {
		p = "http://" + p
	}

	return p
}

func (c *Configurator) SetContextPath(path string) {
	c.contextPath.Store(&path)
}

func (c *Configurator) directory(name string) string {
	name = filepath.Clean(name) // security: avoid path traversal attacks here
	path := filepath.Join(c.DataDir(), name)

	return path
}

// Directory returns an allocated local directory underneath the data dir
func (c *Configurator) Directory(name string) string {
	path := c.directory(name)
	// security: only owner can read,write,exec
	if err := os.MkdirAll(path, 0700); err != nil {
		panic(fmt.Errorf("irrecoverable denied directory access: %w", err))
	}

	slog.Info("directory created", slog.String("path", path))
	return path
}

func (c *Configurator) ApplicationID() core.ApplicationID {
	if c.applicationID == "" {
		panic("application id has not been set")
	}
	return c.applicationID
}

// SetApplicationID should be something like com.example.myapp
func (c *Configurator) SetApplicationID(id core.ApplicationID) {
	if !id.Valid() {
		panic(fmt.Errorf("invalid application id: %v", id))
	}

	c.applicationID = id
	slog.Info("application id updated", slog.String("id", string(id)))
}

// SetName sets the applications name which is used to communicate with the user of the application.
// This is likely not the internal code name, but instead the advertising or marketing product name.
func (c *Configurator) SetName(name string) {
	c.applicationName = name
}

func (c *Configurator) Name() string {
	return c.applicationName
}

// SetVersion sets the applications version to something arbitrary. It is best practice to include information
// about the build environment and git commit hash. This is likely shown in error reports or logs.
// This must not be used as a marketing version for the customer, because a marketing version does not change
// when bug fixes are released. See also [Configurator.SemanticVersion].
func (c *Configurator) SetVersion(version string) {
	c.applicationVersion = version
}

func (c *Configurator) Version() string {
	return c.applicationVersion
}

// SetSemanticVersion updates the version which is communicated towards the customer and should be in SemVer style
// like 1.2.3
func (c *Configurator) SetSemanticVersion(version string) {
	c.applicationSemanticVersion = version
}

func (c *Configurator) SemanticVersion() string {
	return c.applicationSemanticVersion
}

func (c *Configurator) VCSVersion() string {
	return c.applicationVersion
}

// Host returns the host to which the binding should be made. This is different from [Configurator.ContextPath].
func (c *Configurator) getHost() string {
	if c.host != "" {
		return c.host
	}

	return "localhost"
}

func (c *Configurator) SetHost(host string) *Configurator {
	c.host = host
	return c
}

func (c *Configurator) getPort() int {
	if c.port != 0 {
		return c.port
	}

	return 3000
}

func (c *Configurator) getScheme() string {
	if c.scheme != "" {
		return c.scheme
	}

	return "http"
}

// Context returns the applications default context enriched with currently configured context values.
func (c *Configurator) Context() context.Context {
	if c.systemServicesModified.Load() {
		c.mutex.Lock()
		defer c.mutex.Unlock()

		c.mutCtx.Store(new(core.WithContext(c.origCtx, c.systemServices...)))
		c.systemServicesModified.Store(false)
	}

	return *c.mutCtx.Load()
}

// Debug sets the debug flag.
func (c *Configurator) Debug(isDebug bool) *Configurator {
	c.debug.Store(isDebug)
	return c
}

func (c *Configurator) IsDebug() bool {
	return c.debug.Load()
}

func (c *Configurator) EventBus() events.EventBus {

	return c.eventBus
}

// StandardSystems enables the admin center all stuff like user, session, mail, self service etc. systems.
// If you want to customize that, just don't call this and instead configure use each individual system for itself.
func (c *Configurator) StandardSystems() error {
	if _, err := c.ImageManagement(); err != nil {
		return err
	}

	if _, err := c.AdminManagement(); err != nil {
		return err
	}

	if _, err := c.UserManagement(); err != nil {
		return err
	}

	if _, err := c.BackupManagement(); err != nil {
		return err
	}

	if _, err := c.MailManagement(); err != nil {
		return err
	}

	if _, err := c.SecretManagement(); err != nil {
		return err
	}

	if _, err := c.TemplateManagement(); err != nil {
		return err
	}

	if _, err := c.SessionManagement(); err != nil {
		return err
	}

	return nil
}

// Migrations return the nago migrations manager. Even though there is a separate module,
// migrations are always available, and the module is only required if you want the admin user interface for it.
func (c *Configurator) Migrations() (*migration.Migrations, error) {
	if c.migrations == nil {
		store, err := c.EntityStore("nago.migration.history")
		if err != nil {
			return nil, err
		}

		repo := json.NewSloppyJSONRepository[migration.Status, migration.Version](store)
		c.migrations = migration.NewMigrations(repo)
	}

	return c.migrations, nil
}

// OneShot is by default false and starts the nago web server if the application has been
// configured and run. To disable the web server call this and the Run-cycle exits immediately
// by destroying the entire application.
func (c *Configurator) OneShot() {
	c.oneShot = true
}
