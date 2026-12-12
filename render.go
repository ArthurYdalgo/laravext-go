package laravext

import (
	"cmp"
	"html/template"
	"maps"
	"regexp"
	"strings"

	"go.laravel.com/head"
	"go.laravel.com/view"
	"go.laravel.com/web"
)

const (
	headerLaravext = "X-Laravext"
	headerVersion  = "X-Laravext-Version"
	headerRootView = "X-Laravext-Root-View"
)

// Option changes the page that [Render] renders.
type Option func(o *options)

type options struct {
	conventions  Conventions
	rootView     string
	skeleton     *template.HTML
	viewSkeleton string
	skeletonData any
	ignore       bool
	routeParams  map[string]string
	queryParams  map[string]any
}

// WithPage renders the page file at path, relative to the nexus directory.
func WithPage(path string) Option {
	return func(o *options) { o.conventions.Page = path }
}

// WithLayout wraps the page in the layout file at path.
func WithLayout(path string) Option {
	return func(o *options) { o.conventions.Layout = path }
}

// WithMiddleware wraps the page in the middleware file at path.
func WithMiddleware(path string) Option {
	return func(o *options) { o.conventions.Middleware = path }
}

// WithError wraps the page in the error file at path.
func WithError(path string) Option {
	return func(o *options) { o.conventions.Error = path }
}

// WithSkeleton shows html inside the nexus section until the page renders.
func WithSkeleton(html template.HTML) Option {
	return func(o *options) { o.skeleton = &html }
}

// WithViewSkeleton renders the view name with data as the page's skeleton.
func WithViewSkeleton(name string, data any) Option {
	return func(o *options) { o.viewSkeleton, o.skeletonData = name, data }
}

// WithRootView renders the page in the root view name rather than the
// middleware's.
func WithRootView(name string) Option {
	return func(o *options) { o.rootView = name }
}

// WithoutConventions ignores the conventions of the route's page, so only
// the ones given as options apply.
func WithoutConventions() Option {
	return func(o *options) { o.ignore = true }
}

// WithRouteParams adds route parameters to the page data, over the route's.
func WithRouteParams(params map[string]string) Option {
	return func(o *options) { o.routeParams = params }
}

// WithQueryParams adds query parameters to the page data, over the
// request's.
func WithQueryParams(params map[string]any) Option {
	return func(o *options) { o.queryParams = params }
}

// Nexus is the nexus part of the page data.
type Nexus struct {
	Page           *string `json:"page"`
	Props          Props   `json:"props"`
	ServerSkeleton *string `json:"server_skeleton"`
	Middleware     *string `json:"middleware"`
	Layout         *string `json:"layout"`
	Error          *string `json:"error"`
}

// PageData is what the client reads as laravext().page_data.
type PageData struct {
	Nexus       Nexus             `json:"nexus"`
	RootView    string            `json:"root_view"`
	SharedProps Props             `json:"shared_props"`
	RouteParams map[string]string `json:"route_params"`
	QueryParams map[string]any    `json:"query_params"`
	RouteName   *string           `json:"route_name"`
	URL         string            `json:"url"`
	Path        string            `json:"path"`
	Version     *string           `json:"version"`
	URLIntended *string           `json:"url_intended"`
}

// Root is the data of the root view, rendered on full page visits:
//
//	<!DOCTYPE html>
//	<html lang="en">
//		<head>
//			{{viteReactRefresh}}
//			{{vite "resources/js/app.jsx"}}
//			{{.Head}}
//		</head>
//		<body>
//			{{.Nexus}}
//			{{.Scripts}}
//		</body>
//	</html>
type Root struct {
	// Page is the page file, such as "(guest)/login/page.tsx".
	Page     string
	PageData PageData
	// Props and SharedProps are the page's own props and the shared ones.
	Props       Props
	SharedProps Props
	// Head is the page's head metadata from the head package.
	Head template.HTML
	// Nexus is the section the page renders into, holding its skeleton.
	Nexus template.HTML
	// NexusStart and NexusEnd open and close that section, for a root view
	// that renders a skeleton of its own between them.
	NexusStart template.HTML
	NexusEnd   template.HTML
	// Scripts is the script element that hands the page data to the client.
	Scripts template.HTML
	// Data holds the values given to [ViewData].
	Data map[string]any
}

// Render returns the response for the page of the route, with props. The
// route's page and its layout, middleware, error, and skeleton come from the
// nexus directory, and options replace them:
//
//	return laravext.Render(laravext.Props{"canResetPassword": true})
//
// Full page visits receive the root view, and visits by the client's visit
// function receive the page data as JSON. Calling Render on a route without
// [Middleware] fails the response with a 500 error.
func Render(props Props, opts ...Option) *web.Response {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	props = maps.Clone(props)
	if props == nil {
		props = Props{}
	}

	return web.HTML("").Then(func(r *web.Request, res *web.Response) error {
		return render(r, res, props, o)
	})
}

func render(r *web.Request, res *web.Response, props Props, o options) error {
	st, err := from(r, "Render")
	if err != nil {
		return err
	}
	cfg, _, _ := st.laravext.loaded()

	conventions := Conventions{}
	if !o.ignore {
		if page := routePage(r, st.laravext); page != nil {
			conventions = page.Conventions
		}
	}
	conventions = merge(conventions, o.conventions)
	if o.skeleton != nil {
		conventions.ServerSkeleton = string(*o.skeleton)
	}
	if o.viewSkeleton != "" {
		skeleton, err := view.Render(r, o.viewSkeleton, o.skeletonData)
		if err != nil {
			return err
		}
		conventions.ServerSkeleton = string(skeleton)
	}

	rootView := cmp.Or(o.rootView, st.rootView)
	data := pageData(r, st, cfg, conventions, props, rootView, o)

	if r.Header.Get(headerLaravext) != "" && !cfg.ForcePageVisit {
		return visit(r, res, data, st.version, rootView)
	}

	body, err := rootHTML(r, st, data, conventions)
	if err != nil {
		return err
	}
	if cfg.SSR.Enabled && !st.noSSR {
		body = serverRender(r, cfg.SSR, body)
	}
	res.Body = body

	return nil
}

// visit answers the client's visit function: with the page data, or with a
// redirect to a full page load when the assets or the root view changed.
func visit(r *web.Request, res *web.Response, data PageData, version, rootView string) error {
	res.Header.Set("Content-Type", "application/json")
	res.Header.Set(headerLaravext, "true")
	res.Header.Set(headerVersion, version)
	res.Header.Set(headerRootView, rootView)
	res.Header.Set("Cache-Control", "no-cache, no-store, must-revalidate")
	res.Header.Set("Pragma", "no-cache")
	res.Header.Set("Expires", "0")

	var answer any
	if r.Header.Get(headerVersion) != version || r.Header.Get(headerRootView) != rootView {
		answer = map[string]any{"action": "redirect", "url": r.FullURL()}
	} else {
		path := data.Path
		if r.URL.RawQuery != "" {
			path += "?" + r.URL.RawQuery
		}
		data.Nexus.ServerSkeleton = nil
		answer = map[string]any{"action": "render", "laravext_page_data": data, "path": path}
	}

	encoded, err := encode(answer)
	if err != nil {
		return err
	}
	res.Body = encoded

	return nil
}

func pageData(r *web.Request, st *state, cfg Config, c Conventions, props Props, rootView string, o options) PageData {
	shared := maps.Clone(st.shared)

	routeParams := map[string]string{}
	for _, name := range parameters(r.Route().URI) {
		routeParams[name] = r.PathValue(name)
	}
	maps.Copy(routeParams, o.routeParams)

	queryParams := map[string]any{}
	for key, values := range r.URL.Query() {
		if len(values) == 1 {
			queryParams[key] = values[0]
		} else {
			queryParams[key] = values
		}
	}
	maps.Copy(queryParams, o.queryParams)

	var intended *string
	if cfg.URLIntended && r.HasSession() {
		if value, ok := r.Session().Pull[string]("url.intended"); ok {
			intended = &value
		}
	}

	return PageData{
		Nexus: Nexus{
			Page:           optional(c.Page),
			Props:          props,
			ServerSkeleton: optional(c.ServerSkeleton),
			Middleware:     optional(c.Middleware),
			Layout:         optional(c.Layout),
			Error:          optional(c.Error),
		},
		RootView:    rootView,
		SharedProps: shared,
		RouteParams: routeParams,
		QueryParams: queryParams,
		RouteName:   optional(r.Route().Name),
		URL:         baseURL(r),
		Path:        cmp.Or(r.URL.Path, "/"),
		Version:     optional(st.version),
		URLIntended: intended,
	}
}

func baseURL(r *web.Request) string {
	full, _, _ := strings.Cut(r.FullURL(), "?")

	return full
}

func rootHTML(r *web.Request, st *state, data PageData, c Conventions) ([]byte, error) {
	encoded, err := encode(map[string]any{"page_data": data})
	if err != nil {
		return nil, err
	}
	tags, err := head.Tags(r)
	if err != nil {
		return nil, err
	}

	start := template.HTML(`<section section-type="laravext-nexus-section">`)
	end := template.HTML(`</section>`)

	return view.Render(r, data.RootView, Root{
		Page:        c.Page,
		PageData:    data,
		Props:       data.Nexus.Props,
		SharedProps: data.SharedProps,
		Head:        template.HTML(strings.Join(tags, "\n")),
		Nexus:       start + template.HTML(c.ServerSkeleton) + end,
		NexusStart:  start,
		NexusEnd:    end,
		Scripts:     template.HTML(`<script id="laravext-scripts">window.__laravext = ` + string(encoded) + `;</script>`),
		Data:        st.viewData,
	})
}

// routePage returns the page of the route r matched: the one Routes
// registered it for, or else the page with the route's URI.
func routePage(r *web.Request, l *Laravext) *Page {
	if page, ok := r.Context().Value(pageKey{}).(*Page); ok {
		return page
	}

	return l.page(r.Route().URI)
}

var parameter = regexp.MustCompile(`\{([A-Za-z0-9_]+)(?::[^}]*)?(?:\.\.\.|\?)?\}`)

// parameters returns the names of the parameters in a route's URI pattern.
func parameters(uri string) []string {
	var names []string
	for _, match := range parameter.FindAllStringSubmatch(uri, -1) {
		names = append(names, match[1])
	}

	return names
}

func optional(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

var unsafeJSON = strings.NewReplacer("<", `\u003c`, ">", `\u003e`, "&", `\u0026`, "'", `\u0027`, "\u2028", `\u2028`, "\u2029", `\u2029`)

// encode returns value as JSON the way Laravel encodes responses, safe to
// put in a script element or an HTML attribute. The escaped characters can
// only appear inside JSON strings.
func encode(value any) ([]byte, error) {
	res := web.JSON(value)
	if err := res.Cause(); err != nil {
		return nil, err
	}

	return []byte(unsafeJSON.Replace(string(res.Body))), nil
}
