package laravext_test

import (
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	laravext "github.com/arthurydalgo/laravext-go"
)

var nexus = fstest.MapFS{
	"page.tsx":                                {Data: []byte("")},
	"layout.tsx":                              {Data: []byte("")},
	"(guest)/layout.tsx":                      {Data: []byte("")},
	"(guest)/loading.html":                    {Data: []byte("<p>Loading...</p>")},
	"(guest)/login/page.tsx":                  {Data: []byte("")},
	"(guest)/reset-password/{token}/page.tsx": {Data: []byte("")},
	"(app)/middleware.tsx":                    {Data: []byte("")},
	"(app)/dashboard/page.tsx":                {Data: []byte("")},
	"(app)/settings/layout.tsx":               {Data: []byte("")},
	"(app)/settings/page.tsx":                 {Data: []byte("")},
	"(app)/settings/profile/page.tsx":         {Data: []byte("")},
	"((docs))/intro/page.jsx":                 {Data: []byte("")},
	"Blog/Post/page.vue":                      {Data: []byte("")},
	"Blog/Post/notes.md":                      {Data: []byte("")},
}

var views = fstest.MapFS{
	"app.html":      {Data: []byte(`<html><head>{{.Head}}</head><body data-page="{{.Page}}">{{.Nexus}}{{.Scripts}}</body></html>`)},
	"admin.html":    {Data: []byte(`<html><body class="admin">{{.NexusStart}}<i>{{.Data.theme}}</i>{{.NexusEnd}}{{.Scripts}}</body></html>`)},
	"strand.html":   {Data: []byte(`{{strand "Counter" "title" .Title "count" 2}}{{startStrand "Nav" .}}<nav></nav>{{endStrand}}{{strand "Empty"}}`)},
	"skeleton.html": {Data: []byte(`<p>Hello {{.}}</p>`)},
}

type app struct {
	configure  []func(cfg *laravext.Config)
	middleware laravext.Middleware
	routes     func(l *laravext.Laravext, route *routing.Router)
	env        map[string]string
}

func newApp(t *testing.T, a app) *webtest.Client {
	t.Helper()
	l := laravext.New(nexus, a.configure...)
	if a.middleware.Version == nil {
		a.middleware.Version = func(*web.Request) string { return "v1" }
	}
	if a.routes == nil {
		a.routes = func(l *laravext.Laravext, route *routing.Router) { l.Routes(route) }
	}

	var with []laraveltest.Option
	if a.env != nil {
		with = append(with, laraveltest.Env(a.env))
	}

	return laraveltest.New(t, laravel.Options{
		Config:   laraveltest.Config(),
		Packages: []laravel.Package{l},
		Views:    views,
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Web.Append(a.middleware)
		},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) { a.routes(l, route) }},
	}, with...).Client
}

func visit(client *webtest.Client) *webtest.Client {
	return client.WithHeader("X-Laravext", "true").
		WithHeader("X-Laravext-Version", "v1").
		WithHeader("X-Laravext-Root-View", "app").
		WithHeader("X-Requested-With", "XMLHttpRequest")
}

type pageData struct {
	Nexus struct {
		Page           *string        `json:"page"`
		Props          map[string]any `json:"props"`
		ServerSkeleton *string        `json:"server_skeleton"`
		Middleware     *string        `json:"middleware"`
		Layout         *string        `json:"layout"`
		Error          *string        `json:"error"`
	} `json:"nexus"`
	RootView    string            `json:"root_view"`
	SharedProps map[string]any    `json:"shared_props"`
	RouteParams map[string]string `json:"route_params"`
	QueryParams map[string]any    `json:"query_params"`
	RouteName   *string           `json:"route_name"`
	URL         string            `json:"url"`
	Path        string            `json:"path"`
	Version     *string           `json:"version"`
	URLIntended *string           `json:"url_intended"`
}

type answer struct {
	Action   string   `json:"action"`
	URL      string   `json:"url"`
	Path     string   `json:"path"`
	PageData pageData `json:"laravext_page_data"`
}

var script = regexp.MustCompile(`<script id="laravext-scripts">window.__laravext = (.*?);</script>`)

// scriptPageData reads the page data the root view hands to the client.
func scriptPageData(t *testing.T, body string) pageData {
	t.Helper()
	match := script.FindStringSubmatch(body)
	if match == nil {
		t.Fatalf("no laravext script in %s", body)
	}
	var data struct {
		PageData pageData `json:"page_data"`
	}
	if err := json.Unmarshal([]byte(match[1]), &data); err != nil {
		t.Fatalf("decoding %s: %v", match[1], err)
	}

	return data.PageData
}

func value(s *string) string {
	if s == nil {
		return "<nil>"
	}

	return *s
}

func TestThePagesFollowTheNexusDirectory(t *testing.T) {
	type want struct{ name, page, layout, middleware, skeleton string }
	pages := map[string]want{
		"/":                       {"", "page.tsx", "layout.tsx", "", ""},
		"/login":                  {"login", "(guest)/login/page.tsx", "(guest)/layout.tsx", "", "<p>Loading...</p>"},
		"/reset-password/{token}": {"reset-password.token", "(guest)/reset-password/{token}/page.tsx", "(guest)/layout.tsx", "", "<p>Loading...</p>"},
		"/dashboard":              {"dashboard", "(app)/dashboard/page.tsx", "", "(app)/middleware.tsx", ""},
		"/settings":               {"settings", "(app)/settings/page.tsx", "(app)/settings/layout.tsx", "(app)/middleware.tsx", ""},
		// A directory that isn't a group keeps its layout to its own page.
		"/settings/profile": {"settings.profile", "(app)/settings/profile/page.tsx", "", "(app)/middleware.tsx", ""},
		"/docs/intro":       {"docs.intro", "((docs))/intro/page.jsx", "", "", ""},
		"/blog/post":        {"blog.post", "Blog/Post/page.vue", "", "", ""},
	}

	got := laravext.New(nexus).Pages()
	if len(got) != len(pages) {
		t.Fatalf("got %d pages, want %d: %+v", len(got), len(pages), got)
	}
	for _, page := range got {
		w, ok := pages[page.URI]
		if !ok {
			t.Errorf("unexpected page %s", page.URI)
			continue
		}
		c := page.Conventions
		if page.Name != w.name || c.Page != w.page || c.Layout != w.layout || c.Middleware != w.middleware || c.ServerSkeleton != w.skeleton {
			t.Errorf("%s: got %+v, want %+v", page.URI, page, w)
		}
	}
}

func TestTheCaseOfDirectoriesIsKeptWhenCaseSensitive(t *testing.T) {
	for _, page := range laravext.New(nexus, func(cfg *laravext.Config) { cfg.CaseSensitive = true }).Pages() {
		if page.Conventions.Page == "Blog/Post/page.vue" && page.URI != "/Blog/Post" {
			t.Fatalf("got %s", page.URI)
		}
	}
}

func TestAFullPageLoadRendersTheRootView(t *testing.T) {
	client := newApp(t, app{})

	res := client.Get("/login?next=%2Fhome").AssertOK().
		AssertHeaderContains("Vary", "X-Laravext").
		AssertSee(`<section section-type="laravext-nexus-section"><p>Loading...</p></section>`).
		AssertSee(`data-page="(guest)/login/page.tsx"`)

	data := scriptPageData(t, res.Body)
	if value(data.Nexus.Page) != "(guest)/login/page.tsx" || value(data.Nexus.Layout) != "(guest)/layout.tsx" || value(data.Nexus.ServerSkeleton) != "<p>Loading...</p>" {
		t.Errorf("nexus: %+v", data.Nexus)
	}
	if data.RootView != "app" || value(data.RouteName) != "login" || data.Path != "/login" || value(data.Version) != "v1" {
		t.Errorf("page data: %+v", data)
	}
	if !strings.HasSuffix(data.URL, "/login") || data.QueryParams["next"] != "/home" {
		t.Errorf("url %q, query %v", data.URL, data.QueryParams)
	}
	if data.Nexus.Middleware != nil || data.Nexus.Error != nil || data.URLIntended != nil {
		t.Errorf("unexpected conventions: %+v", data.Nexus)
	}
}

func TestAVisitReceivesThePageDataAsJSON(t *testing.T) {
	client := newApp(t, app{})

	res := visit(client).Get("/reset-password/abc?email=a%40b.c&tag=x&tag=y").AssertOK().
		AssertHeader("X-Laravext", "true").
		AssertHeader("X-Laravext-Version", "v1").
		AssertHeader("X-Laravext-Root-View", "app").
		AssertHeader("Cache-Control", "no-cache, no-store, must-revalidate").
		AssertHeaderContains("Content-Type", "application/json")

	got := res.JSON[answer]()
	if got.Action != "render" || got.Path != "/reset-password/abc?email=a%40b.c&tag=x&tag=y" {
		t.Errorf("answer: %+v", got)
	}
	data := got.PageData
	if value(data.Nexus.Page) != "(guest)/reset-password/{token}/page.tsx" || data.Nexus.ServerSkeleton != nil {
		t.Errorf("nexus: %+v", data.Nexus)
	}
	if data.RouteParams["token"] != "abc" || value(data.RouteName) != "reset-password.token" {
		t.Errorf("route: %v %v", data.RouteParams, value(data.RouteName))
	}
	if data.QueryParams["email"] != "a@b.c" {
		t.Errorf("query: %v", data.QueryParams)
	}
	if tags, _ := data.QueryParams["tag"].([]any); len(tags) != 2 {
		t.Errorf("repeated query parameter: %v", data.QueryParams["tag"])
	}
}

func TestAVisitWithOtherAssetsOrRootViewReloadsThePage(t *testing.T) {
	client := newApp(t, app{})

	for name, c := range map[string]*webtest.Client{
		"version":   visit(client).WithHeader("X-Laravext-Version", "v0"),
		"root view": visit(client).WithHeader("X-Laravext-Root-View", "admin"),
	} {
		t.Run(name, func(t *testing.T) {
			got := c.Get("/dashboard").AssertOK().AssertHeader("X-Laravext", "true").JSON[answer]()
			if got.Action != "redirect" || !strings.HasSuffix(got.URL, "/dashboard") {
				t.Errorf("answer: %+v", got)
			}
		})
	}
}

func TestForcePageVisitAnswersVisitsWithTheRootView(t *testing.T) {
	client := newApp(t, app{configure: []func(*laravext.Config){func(cfg *laravext.Config) { cfg.ForcePageVisit = true }}})

	visit(client).Get("/dashboard").AssertOK().AssertHeaderMissing("X-Laravext").AssertSee("laravext-nexus-section")
}

func TestTheEnvironmentConfiguresThePackage(t *testing.T) {
	var forwarded http.Header
	ssr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded = r.Header.Clone()
		_, _ = io.WriteString(w, "<html>rendered</html>")
	}))
	defer ssr.Close()

	client := newApp(t, app{env: map[string]string{
		"LARAVEXT_FORCE_PAGE_VISIT":                                   "true",
		"LARAVEXT_ROUTER_ROUTE_NAMING_IS_ENABLED":                     "false",
		"LARAVEXT_ROUTER_IS_CASE_SENSITIVE":                           "true",
		"LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_ENABLED":           "true",
		"LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_URL":               ssr.URL,
		"LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_FORWARDED_HEADERS": "X-Tenant",
	}})

	client.Get("/blog/post").AssertNotFound()
	client.Get("/Blog/Post").AssertOK()

	visit(client).WithHeader("X-Tenant", "acme").Get("/dashboard").AssertOK().AssertSee("<html>rendered</html>")
	if forwarded.Get("X-Tenant") != "acme" || forwarded.Get("Accept-Language") != "" {
		t.Errorf("forwarded headers: %v", forwarded)
	}

	ssr.Close()
	data := scriptPageData(t, visit(client).Get("/dashboard").AssertOK().Body)
	if data.RouteName != nil {
		t.Errorf("route name %q", value(data.RouteName))
	}
}

func TestTheIntendedURLCanBeLeftInTheSession(t *testing.T) {
	client := newApp(t, app{env: map[string]string{"LARAVEXT_ROUTER_URL_INTENDED_IS_ENABLED": "false"}})

	if data := visit(client).Get("/dashboard").AssertOK().JSON[answer]().PageData; data.URLIntended != nil {
		t.Errorf("url intended %q", value(data.URLIntended))
	}
}

func TestHandlersRenderTheirPagesConventions(t *testing.T) {
	login := func(r *web.Request) *web.Response {
		return laravext.Render(laravext.Props{"canResetPassword": true})
	}
	profile := func(r *web.Request) *web.Response {
		return laravext.Render(laravext.Props{"mustVerifyEmail": false}, laravext.WithLayout("(app)/settings/layout.tsx"))
	}
	client := newApp(t, app{routes: func(l *laravext.Laravext, route *routing.Router) {
		l.Routes(route, laravext.Handle("/login", login), laravext.Except("/settings/profile"))
		// A route registered on its own finds its page by its URI.
		route.Get("/settings/profile", profile).Name("settings.profile")
	}})

	data := visit(client).Get("/login").AssertOK().JSON[answer]().PageData
	if data.Nexus.Props["canResetPassword"] != true || value(data.Nexus.Page) != "(guest)/login/page.tsx" || value(data.Nexus.Layout) != "(guest)/layout.tsx" {
		t.Errorf("login: %+v", data.Nexus)
	}

	data = visit(client).Get("/settings/profile").AssertOK().JSON[answer]().PageData
	if value(data.Nexus.Page) != "(app)/settings/profile/page.tsx" || value(data.Nexus.Layout) != "(app)/settings/layout.tsx" || value(data.Nexus.Middleware) != "(app)/middleware.tsx" {
		t.Errorf("profile: %+v", data.Nexus)
	}
}

func TestOptionsReplaceTheRoutesConventions(t *testing.T) {
	client := newApp(t, app{routes: func(l *laravext.Laravext, route *routing.Router) {
		l.Routes(route, laravext.Handle("/dashboard", func(r *web.Request) *web.Response {
			laravext.ViewData(r, "theme", "dark")
			return laravext.Render(nil, laravext.WithoutConventions(), laravext.WithPage("other/page.tsx"),
				laravext.WithRootView("admin"), laravext.WithError("other/error.tsx"))
		}), laravext.Handle("/settings", func(r *web.Request) *web.Response {
			return laravext.Render(nil, laravext.WithViewSkeleton("skeleton", "Taylor"))
		}))
	}})

	res := client.Get("/dashboard").AssertOK().AssertSee(`<body class="admin"><section section-type="laravext-nexus-section"><i>dark</i></section>`)
	data := scriptPageData(t, res.Body)
	if value(data.Nexus.Page) != "other/page.tsx" || value(data.Nexus.Error) != "other/error.tsx" || data.Nexus.Middleware != nil || data.RootView != "admin" {
		t.Errorf("nexus: %+v, root view %s", data.Nexus, data.RootView)
	}

	client.Get("/settings").AssertOK().AssertSee(`<section section-type="laravext-nexus-section"><p>Hello Taylor</p></section>`)
}

func TestRoutesRegistersPagesOnTheRoutersItsGiven(t *testing.T) {
	protect := func(r *web.Request, next web.Next) *web.Response {
		if r.Header.Get("X-User") == "" {
			return web.Abort(http.StatusUnauthorized)
		}
		return next(r)
	}
	client := newApp(t, app{routes: func(l *laravext.Laravext, route *routing.Router) {
		l.Routes(route, laravext.Except("/dashboard", "/settings"))
		l.Routes(route.Middleware(web.MiddlewareFunc(protect)), laravext.Only("/dashboard", "/settings"))
	}})

	client.Get("/login").AssertOK()
	client.Get("/dashboard").AssertUnauthorized()
	client.Get("/settings/profile").AssertUnauthorized()
	client.WithHeader("X-User", "1").Get("/settings/profile").AssertOK()
}

func TestSharedPropsReachEveryPage(t *testing.T) {
	client := newApp(t, app{
		middleware: laravext.Middleware{Share: func(r *web.Request) (laravext.Props, error) {
			return laravext.Props{"name": "Laravext", "auth": map[string]any{"user": nil}}, nil
		}},
		routes: func(l *laravext.Laravext, route *routing.Router) {
			l.Routes(route.Middleware(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
				laravext.Share(r, "team", "laravel")
				return next(r)
			})))
		},
	})

	shared := visit(client).Get("/dashboard").AssertOK().JSON[answer]().PageData.SharedProps
	if shared["name"] != "Laravext" || shared["team"] != "laravel" {
		t.Errorf("shared props: %v", shared)
	}
}

func TestPropsCantBreakOutOfTheScript(t *testing.T) {
	client := newApp(t, app{routes: func(l *laravext.Laravext, route *routing.Router) {
		l.Routes(route, laravext.Handle("/dashboard", func(r *web.Request) *web.Response {
			return laravext.Render(laravext.Props{"bio": `</script><script>alert("x")</script> & it's`})
		}))
	}})

	res := client.Get("/dashboard").AssertOK().AssertDontSee(`</script><script>alert`)
	if bio := scriptPageData(t, res.Body).Nexus.Props["bio"]; bio != `</script><script>alert("x")</script> & it's` {
		t.Errorf("bio: %v", bio)
	}
}

func TestStrandsEncodeTheirData(t *testing.T) {
	client := newApp(t, app{routes: func(l *laravext.Laravext, route *routing.Router) {
		route.Get("/strands", func(r *web.Request) *web.Response {
			return web.View("strand", map[string]any{"Title": `it's <b>"bold"</b> & more`})
		})
	}})

	body := client.Get("/strands").AssertOK().Body
	strands := regexp.MustCompile(`<section id="([^"]+)" section-type="laravext-strand-section" strand-component="([^"]+)" strand-data="([^"]*)">`).FindAllStringSubmatch(body, -1)
	if len(strands) != 3 {
		t.Fatalf("got %d strands in %s", len(strands), body)
	}

	var counter map[string]any
	if err := json.Unmarshal([]byte(html.UnescapeString(strands[0][3])), &counter); err != nil {
		t.Fatal(err)
	}
	if counter["title"] != `it's <b>"bold"</b> & more` || counter["count"] != float64(2) {
		t.Errorf("counter: %v", counter)
	}
	// Older clients replace single quotes in the attribute before parsing it.
	if strings.Contains(html.UnescapeString(strands[0][3]), "'") || strings.Contains(body, "<b>") {
		t.Errorf("unescaped data: %s", strands[0][3])
	}
	if strands[1][2] != "Nav" || !strings.Contains(body, "<nav></nav></section>") || html.UnescapeString(strands[2][3]) != "{}" {
		t.Errorf("strands: %v", strands)
	}
	if strands[0][1] == strands[1][1] {
		t.Error("strands share an id")
	}
}

func TestTheSSRServerRendersFullPageLoads(t *testing.T) {
	var forwarded http.Header
	ssr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded = r.Header.Clone()
		var payload struct{ HTML string }
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &payload)
		_, _ = io.WriteString(w, strings.Replace(payload.HTML, "<p>Loading...</p>", "<form>Rendered</form>", 1))
	}))
	defer ssr.Close()

	client := newApp(t, app{configure: []func(*laravext.Config){func(cfg *laravext.Config) {
		cfg.SSR.Enabled = true
		cfg.SSR.URL = ssr.URL
	}}})

	client.WithHeader("Accept-Language", "pt-BR").WithHeader("X-Secret", "no").Get("/login").AssertOK().
		AssertSee(`<section section-type="laravext-nexus-section"><form>Rendered</form></section>`)
	if forwarded.Get("Accept-Language") != "pt-BR" || forwarded.Get("X-Secret") != "" {
		t.Errorf("forwarded headers: %v", forwarded)
	}

	visit(client).Get("/login").AssertOK().AssertHeader("X-Laravext", "true")
}

func TestAFailingSSRServerLeavesThePageToTheClient(t *testing.T) {
	ssr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Error rendering page: boom", http.StatusInternalServerError)
	}))
	defer ssr.Close()

	client := newApp(t, app{configure: []func(*laravext.Config){func(cfg *laravext.Config) {
		cfg.SSR.Enabled = true
		cfg.SSR.URL = ssr.URL
	}}})

	res := client.Get("/login").AssertOK().AssertSee("<p>Loading...</p>").AssertDontSee("boom")
	if len(res.Reported) != 1 || !strings.Contains(res.Reported[0].Error(), "500") {
		t.Errorf("reported: %v", res.Reported)
	}
}

func TestRenderNeedsTheMiddleware(t *testing.T) {
	l := laravext.New(nexus)
	client := laraveltest.New(t, laravel.Options{
		Config:   laraveltest.Config(),
		Packages: []laravel.Package{l},
		Views:    views,
		Routes:   laravel.Routes{Web: func(route *routing.Router, _ *config.Config) { l.Routes(route) }},
	}).Client

	client.Get("/login").AssertInternalServerError()
}

func TestPagesOnAPrefixedRouterKeepTheirConventions(t *testing.T) {
	client := newApp(t, app{routes: func(l *laravext.Laravext, route *routing.Router) {
		l.Routes(route.Prefix("/admin"), laravext.Only("/login"))
	}})

	data := visit(client).Get("/admin/login").AssertOK().JSON[answer]().PageData
	if value(data.Nexus.Page) != "(guest)/login/page.tsx" || value(data.Nexus.Layout) != "(guest)/layout.tsx" {
		t.Errorf("nexus: %+v", data.Nexus)
	}
}
