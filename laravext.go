// Package laravext implements Laravext for Laravel for Go: file-based routing
// from a nexus directory of React or Vue pages, and the server side of the
// protocol that the @laravext/react and @laravext/vue3 clients speak.
//
// Embed the nexus directory and install the package:
//
//	//go:embed all:js/nexus
//	var nexus embed.FS
//
//	var Nexus, _ = fs.Sub(nexus, "js/nexus")
//	var Laravext = laravext.New(Nexus)
//
//	// bootstrap/app.go
//	Packages: []laravel.Package{resources.Laravext},
//	Middleware: func(m *laravel.Middleware, cfg *config.Config) {
//		m.Web.Append(auth.Session[models.User]{})
//		m.Web.Append(laravext.Middleware{Share: share})
//	},
//
//	// routes/web.go
//	resources.Laravext.Routes(route)
package laravext

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Config holds the package's settings. [Laravext.Register] reads them from
// the environment, then applies the functions passed to [New].
type Config struct {
	// RootView is the view rendered on full page visits. LARAVEXT_ROOT_VIEW
	// sets it, and it defaults to "app".
	RootView string
	// Version is the asset version. When the client's version differs, its
	// next visit becomes a full page load. LARAVEXT_VERSION sets it, and when
	// empty, the hash of the Vite manifest is used.
	Version string
	// ForcePageVisit makes every visit a full page load.
	// LARAVEXT_FORCE_PAGE_VISIT sets it.
	ForcePageVisit bool
	// URLIntended sends the session's intended URL, pulling it from the
	// session, so the client's visit function can redirect there.
	// LARAVEXT_ROUTER_URL_INTENDED_IS_ENABLED sets it, and it is on unless set.
	URLIntended bool
	// CaseSensitive keeps the case of the nexus directories in route URIs,
	// which are lowercased otherwise. LARAVEXT_ROUTER_IS_CASE_SENSITIVE sets
	// it.
	CaseSensitive bool
	// RouteNaming names each route after its URI's segments, such as
	// "settings.profile". LARAVEXT_ROUTER_ROUTE_NAMING_IS_ENABLED sets it,
	// and it is on unless set.
	RouteNaming bool
	// Extensions are the file extensions of page, layout, middleware, and
	// error files. LARAVEXT_FILE_EXTENSIONS sets them, separated by commas.
	Extensions []string
	SSR        SSRConfig
	// Localization registers each page at its translated URIs too.
	Localization LocalizationConfig
}

// SSRConfig holds the server-side rendering settings.
type SSRConfig struct {
	// Enabled sends each full page load to the SSR server.
	// LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_ENABLED sets it.
	Enabled bool
	// URL is the SSR server's render endpoint.
	// LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_URL sets it, and it defaults
	// to http://localhost:13714/render.
	URL string
	// ForwardedHeaders are the request headers sent to the SSR server.
	// LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_FORWARDED_HEADERS sets them,
	// separated by commas.
	ForwardedHeaders []string
	// Timeout is how long a page waits for the SSR server before it's sent
	// without server-side rendering.
	Timeout time.Duration
}

func defaults() Config {
	return Config{
		RootView:    "app",
		URLIntended: true,
		RouteNaming: true,
		Extensions:  []string{"jsx", "tsx", "js", "ts", "vue"},
		SSR: SSRConfig{
			URL:              "http://localhost:13714/render",
			ForwardedHeaders: []string{"Cookie", "Accept-Language", "User-Agent"},
			Timeout:          5 * time.Second,
		},
		Localization: LocalizationConfig{
			DefaultLocale:   "en",
			Prefix:          true,
			TranslationFile: "routes",
			RouteName:       defaultRouteName,
		},
	}
}

// Laravext is the package. Install it with laravel.Options.Packages, and
// register its routes with [Laravext.Routes].
type Laravext struct {
	fsys      fs.FS
	configure []func(cfg *Config)

	mu           sync.RWMutex
	cfg          Config
	pages        []Page
	byURI        map[string]*Page
	translations map[string]map[string]string
}

// New returns the package for the nexus directory fsys. Each configure
// function changes the settings that the package read from the environment.
func New(fsys fs.FS, configure ...func(cfg *Config)) *Laravext {
	return &Laravext{fsys: fsys, configure: configure}
}

// Register installs the package in an application. It parses the nexus
// directory, so a mistake in it stops the application from starting.
func (l *Laravext) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := defaults()
	cfg.RootView = env.String("LARAVEXT_ROOT_VIEW", cfg.RootView)
	cfg.Version = env.String("LARAVEXT_VERSION", cfg.Version)
	cfg.ForcePageVisit = env.Bool("LARAVEXT_FORCE_PAGE_VISIT", cfg.ForcePageVisit)
	cfg.URLIntended = env.Bool("LARAVEXT_ROUTER_URL_INTENDED_IS_ENABLED", cfg.URLIntended)
	cfg.CaseSensitive = env.Bool("LARAVEXT_ROUTER_IS_CASE_SENSITIVE", cfg.CaseSensitive)
	cfg.RouteNaming = env.Bool("LARAVEXT_ROUTER_ROUTE_NAMING_IS_ENABLED", cfg.RouteNaming)
	if extensions := env.List("LARAVEXT_FILE_EXTENSIONS"); len(extensions) > 0 {
		cfg.Extensions = extensions
	}
	cfg.SSR.Enabled = env.Bool("LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_ENABLED", cfg.SSR.Enabled)
	cfg.SSR.URL = env.String("LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_URL", cfg.SSR.URL)
	if headers := env.List("LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_FORWARDED_HEADERS"); len(headers) > 0 {
		cfg.SSR.ForwardedHeaders = headers
	}
	cfg.Localization.DefaultLocale = env.String("APP_LOCALE", cfg.Localization.DefaultLocale)
	cfg.Localization.Locales = env.List("APP_LOCALES")

	if err := l.load(cfg); err != nil {
		return err
	}

	app.Services(l)
	app.ViewFuncs(func(context.Context) template.FuncMap { return viewFuncs })

	return nil
}

// From returns the Laravext that ctx's application installed. It panics if
// the application didn't list the package in laravel.Options.Packages.
func From(ctx context.Context) *Laravext {
	return laravel.ServicesOf[*Laravext](ctx)
}

func (l *Laravext) load(cfg Config) error {
	for _, change := range l.configure {
		change(&cfg)
	}
	if len(cfg.Localization.Locales) == 0 {
		cfg.Localization.Locales = []string{cfg.Localization.DefaultLocale}
	}
	cfg.Localization.TranslationFile = cmp.Or(cfg.Localization.TranslationFile, "routes")
	if cfg.Localization.RouteName == nil {
		cfg.Localization.RouteName = defaultRouteName
	}

	pages, err := parse(l.fsys, cfg.Extensions, cfg.CaseSensitive)
	if err != nil {
		return err
	}
	var translations map[string]map[string]string
	if cfg.Localization.Enabled {
		if translations, err = cfg.Localization.translations(); err != nil {
			return err
		}
	}
	byURI := make(map[string]*Page, len(pages))
	for i := range pages {
		byURI[pages[i].URI] = &pages[i]
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg, l.pages, l.byURI, l.translations = cfg, pages, byURI, translations

	return nil
}

// loaded returns the settings and pages, parsing the nexus directory with
// the configure functions alone if Register hasn't run yet.
func (l *Laravext) loaded() (Config, []Page, map[string]*Page) {
	l.mu.RLock()
	if l.byURI != nil {
		defer l.mu.RUnlock()
		return l.cfg, l.pages, l.byURI
	}
	l.mu.RUnlock()

	if err := l.load(defaults()); err != nil {
		panic(err)
	}

	return l.loaded()
}

// Pages returns the pages the nexus directory defines, sorted by URI.
func (l *Laravext) Pages() []Page {
	_, pages, _ := l.loaded()

	return slices.Clone(pages)
}

// localeTranslations returns the URI translations of each locale other
// than the default one, or nil when localized routing is off.
func (l *Laravext) localeTranslations() map[string]map[string]string {
	l.loaded()
	l.mu.RLock()
	defer l.mu.RUnlock()

	return l.translations
}

// page returns the page whose route has the URI pattern uri.
func (l *Laravext) page(uri string) *Page {
	_, _, byURI := l.loaded()

	return byURI[uri]
}

// RouteOption changes which pages [Laravext.Routes] registers, and how.
type RouteOption func(o *routeOptions)

type routeOptions struct {
	only     []string
	except   []string
	handlers map[string]web.Handler
}

// Only registers just the pages whose URI is one of uris or under one of
// them, so Only("/settings") registers /settings and /settings/profile.
func Only(uris ...string) RouteOption {
	return func(o *routeOptions) { o.only = append(o.only, uris...) }
}

// Except skips the pages whose URI is one of uris or under one of them.
func Except(uris ...string) RouteOption {
	return func(o *routeOptions) { o.except = append(o.except, uris...) }
}

// Handle registers the page at uri with handler instead of rendering it with
// no props, such as to load its props from the database. The handler
// returns [Render], which knows the page's conventions:
//
//	l.Routes(route, laravext.Handle("/login", login.Create))
func Handle(uri string, handler web.Handler) RouteOption {
	return func(o *routeOptions) {
		if o.handlers == nil {
			o.handlers = map[string]web.Handler{}
		}
		o.handlers[uri] = handler
	}
}

// Routes registers a GET route for each page of the nexus directory on
// route, named after its URI's segments unless RouteNaming is off. To put
// pages behind middleware, register them on a router that has it:
//
//	l.Routes(route, laravext.Except("/dashboard", "/settings"))
//	l.Routes(route.Middleware(auth.Authenticate{}), laravext.Only("/dashboard", "/settings"))
//
// A URI can be registered once, so give a page that needs its own handler
// to [Handle] rather than registering it again with route.Get.
func (l *Laravext) Routes(route *routing.Router, options ...RouteOption) {
	var o routeOptions
	for _, option := range options {
		option(&o)
	}

	cfg, pages, _ := l.loaded()
	for uri := range o.handlers {
		if !slices.ContainsFunc(pages, func(p Page) bool { return p.URI == uri }) {
			panic(fmt.Sprintf("laravext.Handle: no page in the nexus directory has the URI %s", uri))
		}
	}

	for i := range pages {
		page := &pages[i]
		if (len(o.only) > 0 && !under(page.URI, o.only)) || under(page.URI, o.except) {
			continue
		}

		registered := l.register(route, page.URI, page, o.handlers[page.URI])
		if cfg.RouteNaming && page.Name != "" {
			registered.Name(page.Name)
		}
	}
}

func under(uri string, prefixes []string) bool {
	for _, prefix := range prefixes {
		prefix = "/" + strings.Trim(prefix, "/")
		if uri == prefix || prefix == "/" || strings.HasPrefix(uri, prefix+"/") {
			return true
		}
	}

	return false
}

type pageKey struct{}

// withPage tells Render which page a route renders, whatever prefix the
// route's router added to its URI.
func withPage(page *Page, handler web.Handler) web.Handler {
	return func(r *web.Request) *web.Response {
		// Respond finishes the response with this request, so Render, which
		// waits for the request its response is finished with, sees the page.
		return handler.Respond(r.WithContext(context.WithValue(r.Context(), pageKey{}, page)))
	}
}
