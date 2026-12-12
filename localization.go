package laravext

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"strings"
	"time"

	"go.laravel.com/head"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// LocalizationConfig holds the localized routing settings. With Enabled on,
// each page is also registered at its translated URI for every locale other
// than DefaultLocale, as the PHP package's localization does.
type LocalizationConfig struct {
	// Enabled turns localized routing on.
	Enabled bool
	// Locales are the application's locales. APP_LOCALES sets them,
	// separated by commas, and they default to DefaultLocale alone.
	Locales []string
	// DefaultLocale is the locale of the pages' own URIs, which gets no
	// localized routes. APP_LOCALE sets it, and it defaults to "en".
	DefaultLocale string
	// Prefix starts each localized URI with its locale, as in
	// /pt/configuracoes/perfil. It is on unless set.
	Prefix bool
	// Translations maps each locale to its URI translations, keyed by the
	// URI without its leading slash ("/" for the root page):
	//
	//	"pt": {"settings/profile": "configuracoes/perfil"}
	//
	// A page whose URI has no translation for a locale gets no route in it.
	// Translations win over the ones read from Lang.
	Translations map[string]map[string]string
	// Lang holds a translation file for each locale at
	// {locale}/{TranslationFile}.json, a JSON object of URI translations
	// like the ones in Translations. A locale may have no file.
	Lang fs.FS
	// TranslationFile is the name of the translation files in Lang, without
	// the .json extension. It defaults to "routes".
	TranslationFile string
	// RouteName returns the name of a page's route in locale, given its
	// localized URI and the name of its default route, or "" to leave it
	// unnamed. It defaults to locale + "." + name, as in
	// "pt.settings.profile".
	RouteName func(locale, uri, name string) string
}

func defaultRouteName(locale, _, name string) string {
	if name == "" {
		return ""
	}

	return locale + "." + name
}

// translations returns the URI translations of each locale other than the
// default one, read from Lang and then from Translations.
func (c LocalizationConfig) translations() (map[string]map[string]string, error) {
	all := map[string]map[string]string{}
	for _, locale := range c.Locales {
		if locale == c.DefaultLocale {
			continue
		}

		translated := map[string]string{}
		if c.Lang != nil {
			file := path.Join(locale, c.TranslationFile+".json")
			data, err := fs.ReadFile(c.Lang, file)
			switch {
			case errors.Is(err, fs.ErrNotExist):
			case err != nil:
				return nil, fmt.Errorf("laravext: reading %s: %w", file, err)
			default:
				var read map[string]string
				if err := json.Unmarshal(data, &read); err != nil {
					return nil, fmt.Errorf("laravext: %s must be a JSON object of URI translations: %w", file, err)
				}
				maps.Copy(translated, read)
			}
		}
		maps.Copy(translated, c.Translations[locale])

		all[locale] = map[string]string{}
		for uri, to := range translated {
			all[locale][translationKey(uri)] = strings.Trim(to, "/")
		}
	}

	return all, nil
}

func translationKey(uri string) string {
	if key := strings.Trim(uri, "/"); key != "" {
		return key
	}

	return "/"
}

// Route is a page's route, together with its localized routes. Its methods
// change all of them, the way chaining onto Route::nexus does in PHP.
type Route struct {
	// Default is the route at the page's own URI, for the default locale.
	Default *routing.Route
	// Localized are the page's routes in the other locales, by locale.
	Localized map[string]*routing.Route

	routeName func(locale, uri, name string) string
	uris      map[string]string
}

// Name names the default route name, and each localized route the name
// that the RouteName setting returns, such as "pt.settings.profile".
func (r *Route) Name(name string) *Route {
	r.Default.Name(name)
	for locale, route := range r.Localized {
		if localized := r.routeName(locale, r.uris[locale], name); localized != "" {
			route.Name(localized)
		}
	}

	return r
}

// Middleware appends middleware to every route of the page.
func (r *Route) Middleware(middleware ...web.Middleware) *Route {
	return r.each(func(route *routing.Route) { route.Middleware(middleware...) })
}

// Without excludes middleware from every route of the page.
func (r *Route) Without(middleware ...web.Middleware) *Route {
	return r.each(func(route *routing.Route) { route.Without(middleware...) })
}

// Where constrains a parameter on every route of the page.
func (r *Route) Where(name string, constraint routing.Constraint) *Route {
	return r.each(func(route *routing.Route) { route.Where(name, constraint) })
}

// WithHead merges h into the head metadata of every route of the page.
func (r *Route) WithHead(h head.Head) *Route {
	return r.each(func(route *routing.Route) { route.WithHead(h) })
}

// Limits sets the request limits of every route of the page.
func (r *Route) Limits(limits web.Limits) *Route {
	return r.each(func(route *routing.Route) { route.Limits(limits) })
}

// Timeout sets the timeout of every route of the page.
func (r *Route) Timeout(timeout time.Duration) *Route {
	return r.each(func(route *routing.Route) { route.Timeout(timeout) })
}

func (r *Route) each(change func(route *routing.Route)) *Route {
	change(r.Default)
	for _, route := range r.Localized {
		change(route)
	}

	return r
}

// Nexus registers a GET route for the page at uri on route, like
// Route::nexus in PHP. The handler renders the page with [Render], or it's
// rendered with no props when handler is nil:
//
//	resources.Laravext.Nexus(route, "/", nil).Name("home")
//	resources.Laravext.Nexus(guest, "/login", sessions.Create).Name("login")
//
// With localized routing on, the page is also registered at its translated
// URI in each locale, and the returned [Route] changes all of its routes.
// Nexus panics if no page has the URI and handler is nil.
func (l *Laravext) Nexus(route *routing.Router, uri string, handler web.Handler) *Route {
	uri = "/" + strings.Trim(uri, "/")
	page := l.page(uri)
	if page == nil && handler == nil {
		panic(fmt.Sprintf("laravext.Nexus: no page in the nexus directory has the URI %s", uri))
	}

	return l.register(route, uri, page, handler)
}

// register adds the routes of the page at uri: its own and, with localized
// routing on, its translated ones.
func (l *Laravext) register(route *routing.Router, uri string, page *Page, handler web.Handler) *Route {
	cfg, _, _ := l.loaded()
	if handler == nil {
		handler = func(*web.Request) *web.Response { return Render(nil) }
	}
	if page != nil {
		handler = withPage(page, handler)
	}

	registered := &Route{
		Default:   route.Get(uri, handler),
		Localized: map[string]*routing.Route{},
		routeName: cfg.Localization.RouteName,
		uris:      map[string]string{},
	}
	if !cfg.Localization.Enabled {
		return registered
	}

	key := translationKey(uri)
	translations := l.localeTranslations()
	for _, locale := range cfg.Localization.Locales {
		translated, ok := translations[locale][key]
		if !ok {
			continue
		}
		if cfg.Localization.Prefix {
			translated = locale + "/" + translated
		}
		localized := "/" + strings.Trim(translated, "/")

		registered.Localized[locale] = route.Get(localized, handler)
		registered.uris[locale] = localized
	}

	return registered
}
