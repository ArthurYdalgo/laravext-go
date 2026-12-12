package laravext_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	laravext "github.com/arthurydalgo/laravext-go"
)

var portuguese = map[string]map[string]string{
	"pt": {
		"/":                      "/",
		"login":                  "entrar",
		"reset-password/{token}": "redefinir-senha/{token}",
		"settings/profile":       "configuracoes/perfil",
	},
}

func localized(change ...func(cfg *laravext.LocalizationConfig)) func(cfg *laravext.Config) {
	return func(cfg *laravext.Config) {
		cfg.Localization.Enabled = true
		cfg.Localization.Locales = []string{"en", "pt"}
		cfg.Localization.Translations = portuguese
		for _, c := range change {
			c(&cfg.Localization)
		}
	}
}

func visitedPage(t *testing.T, client *webtest.Client, uri string) pageData {
	t.Helper()

	return visit(client).Get(uri).AssertOK().JSON[answer]().PageData
}

func TestPagesAreRegisteredAtTheirTranslatedURIs(t *testing.T) {
	client := newApp(t, app{configure: []func(cfg *laravext.Config){localized()}})

	login := visitedPage(t, client, "/pt/entrar")
	if value(login.Nexus.Page) != "(guest)/login/page.tsx" || value(login.Nexus.Layout) != "(guest)/layout.tsx" || value(login.RouteName) != "pt.login" {
		t.Errorf("/pt/entrar: %+v, route %s", login.Nexus, value(login.RouteName))
	}

	reset := visitedPage(t, client, "/pt/redefinir-senha/abc")
	if reset.RouteParams["token"] != "abc" || value(reset.RouteName) != "pt.reset-password.token" {
		t.Errorf("/pt/redefinir-senha/abc: params %v, route %s", reset.RouteParams, value(reset.RouteName))
	}

	// The root page has no name, so its localized route has none either.
	if root := visitedPage(t, client, "/pt"); value(root.Nexus.Page) != "page.tsx" || root.RouteName != nil {
		t.Errorf("/pt: %+v, route %s", root.Nexus, value(root.RouteName))
	}

	if login := visitedPage(t, client, "/login"); value(login.RouteName) != "login" {
		t.Errorf("/login: route %s", value(login.RouteName))
	}
}

func TestPagesWithoutATranslationStayInTheDefaultLocale(t *testing.T) {
	client := newApp(t, app{configure: []func(cfg *laravext.Config){localized()}})

	client.Get("/dashboard").AssertOK()
	client.Get("/pt/dashboard").AssertNotFound()
}

func TestLocalizedURIsCanLeaveOutTheLocale(t *testing.T) {
	client := newApp(t, app{configure: []func(cfg *laravext.Config){localized(func(c *laravext.LocalizationConfig) {
		c.Prefix = false
		c.Translations = map[string]map[string]string{"pt": {"login": "entrar"}}
	})}})

	if data := visitedPage(t, client, "/entrar"); value(data.RouteName) != "pt.login" {
		t.Errorf("/entrar: route %s", value(data.RouteName))
	}
	client.Get("/pt/entrar").AssertNotFound()
}

func TestTranslationsAreReadFromTheLangFiles(t *testing.T) {
	lang := fstest.MapFS{
		"pt/routes.json": {Data: []byte(`{"login": "entrar", "dashboard": "painel"}`)},
		"es/routes.json": {Data: []byte(`{"login": "iniciar-sesion"}`)},
	}
	client := newApp(t, app{configure: []func(cfg *laravext.Config){localized(func(c *laravext.LocalizationConfig) {
		c.Locales = []string{"en", "pt", "es"}
		c.Lang = lang
		c.Translations = map[string]map[string]string{"pt": {"dashboard": "/quadro/"}}
	})}})

	client.Get("/pt/entrar").AssertOK()
	client.Get("/es/iniciar-sesion").AssertOK()
	client.Get("/pt/quadro").AssertOK()
	client.Get("/pt/painel").AssertNotFound()
}

func TestAMalformedLangFileStopsTheApplication(t *testing.T) {
	defer func() {
		if err, _ := recover().(error); err == nil || !strings.Contains(err.Error(), "pt/routes.json") {
			t.Fatalf("got %v, want an error naming pt/routes.json", err)
		}
	}()

	laravext.New(nexus, localized(func(c *laravext.LocalizationConfig) {
		c.Lang = fstest.MapFS{"pt/routes.json": {Data: []byte(`["login"]`)}}
	})).Pages()
}

func TestTheRouteNameFunctionNamesLocalizedRoutes(t *testing.T) {
	client := newApp(t, app{configure: []func(cfg *laravext.Config){localized(func(c *laravext.LocalizationConfig) {
		c.RouteName = func(locale, uri, name string) string { return name + "." + locale + ":" + uri }
	})}})

	if data := visitedPage(t, client, "/pt/entrar"); value(data.RouteName) != "login.pt:/pt/entrar" {
		t.Errorf("route %s", value(data.RouteName))
	}
}

func TestLocalizationIsOffUnlessEnabled(t *testing.T) {
	client := newApp(t, app{configure: []func(cfg *laravext.Config){localized(func(c *laravext.LocalizationConfig) {
		c.Enabled = false
	})}})

	client.Get("/pt/entrar").AssertNotFound()
}

func TestTheEnvironmentSetsTheLocales(t *testing.T) {
	client := newApp(t, app{
		env: map[string]string{"APP_LOCALE": "pt", "APP_LOCALES": "pt,en"},
		configure: []func(cfg *laravext.Config){func(cfg *laravext.Config) {
			cfg.Localization.Enabled = true
			cfg.Localization.Translations = map[string]map[string]string{"en": {"login": "sign-in"}}
		}},
	})

	if data := visitedPage(t, client, "/en/sign-in"); value(data.RouteName) != "en.login" {
		t.Errorf("route %s", value(data.RouteName))
	}
}

type tag string

func (t tag) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r).WithHeader("X-Tag", string(t))
}

func TestNexusRegistersAPageInEveryLocale(t *testing.T) {
	client := newApp(t, app{
		configure: []func(cfg *laravext.Config){localized()},
		routes: func(l *laravext.Laravext, route *routing.Router) {
			l.Nexus(route, "/", nil).Name("home")
			l.Nexus(route, "settings/profile", func(*web.Request) *web.Response {
				return laravext.Render(laravext.Props{"tab": "profile"})
			}).Name("settings.profile").Middleware(tag("profile"))
		},
	})

	if root := visitedPage(t, client, "/pt"); value(root.RouteName) != "pt.home" || value(root.Nexus.Page) != "page.tsx" {
		t.Errorf("/pt: %+v, route %s", root.Nexus, value(root.RouteName))
	}

	for uri, name := range map[string]string{"/settings/profile": "settings.profile", "/pt/configuracoes/perfil": "pt.settings.profile"} {
		res := visit(client).Get(uri).AssertOK().AssertHeader("X-Tag", "profile")
		data := res.JSON[answer]().PageData
		if value(data.RouteName) != name || data.Nexus.Props["tab"] != "profile" || value(data.Nexus.Middleware) != "(app)/middleware.tsx" {
			t.Errorf("%s: %+v, route %s", uri, data.Nexus, value(data.RouteName))
		}
	}

	client.Get("/login").AssertNotFound()
}

func TestNexusNeedsAPageOrAHandler(t *testing.T) {
	defer func() {
		if message, _ := recover().(string); !strings.Contains(message, "/missing") {
			t.Fatalf("got %q, want a panic naming /missing", message)
		}
	}()

	laravext.New(nexus).Nexus(routing.New(), "/missing", nil)
}
