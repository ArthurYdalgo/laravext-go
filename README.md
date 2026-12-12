<p align="center">
<a href="https://laravext.dev" target="_blank">
  <img width="150" src="https://github.com/ArthurYdalgo/laravext/blob/main/docs/static/images/logo/laravext.png?raw=true"/></a>
</p>

<p align="center">
<a href="https://pkg.go.dev/github.com/arthurydalgo/laravext-go"><img src="https://pkg.go.dev/badge/github.com/arthurydalgo/laravext-go.svg" alt="Go Reference"></a>
<a href="https://github.com/ArthurYdalgo/laravext-go/tags"><img src="https://img.shields.io/github/v/tag/ArthurYdalgo/laravext-go?label=version" alt="Latest Version"></a>
<a href="https://github.com/ArthurYdalgo/laravext-go/blob/main/go.mod"><img src="https://img.shields.io/github/go-mod/go-version/ArthurYdalgo/laravext-go" alt="Go Version"></a>

</p>

# Laravext for Go

Welcome to the Laravext for Go repo!

This is the [Laravel for Go](https://github.com/laravel/go) port of Laravext: file-based routing from a nexus directory of React or Vue pages, strands, and the server side of the protocol spoken by `@laravext/react` and `@laravext/vue3`. The JSON it sends matches the PHP package, so the clients work unchanged.

Here are some useful links:
- [Documentation](https://laravext.dev)
- [Go Package Reference](https://pkg.go.dev/github.com/arthurydalgo/laravext-go)
- [Go React Starter Kit Repo](https://github.com/ArthurYdalgo/laravext-go-react-starter-kit)
- [Docs/NPM Packages Repo](https://github.com/ArthurYdalgo/laravext)
- [Packagist Repo (PHP package)](https://github.com/ArthurYdalgo/laravext-packagist)
- [NPM @laravext/vue3](https://www.npmjs.com/package/@laravext/vue3)
- [NPM @laravext/react](https://www.npmjs.com/package/@laravext/react)
- [Youtube](https://www.youtube.com/@laravext)
- [Discord](https://dsc.gg/laravext)

## Documentation

The documentation is available at [laravext.dev](https://laravext.dev). It's written for the PHP package, but the nexus conventions, the frontend side and the configuration variables are the same here, so most of it applies as is. What's specific to Go (setup, route options, strands as view functions) is covered below, and the [differences from the PHP package](#differences-from-the-php-package) are listed at the end. If you find any errors, or have any suggestions, feel free to open an issue or a PR.

## Installation

```sh
go get github.com/arthurydalgo/laravext-go
```

On the frontend, install `@laravext/react` or `@laravext/vue3` as described in the [quickstart guide](https://laravext.dev/docs/quickstart), then wire up the Go side as shown below. If you'd rather start from something that already works, the [Laravext Go React Starter Kit](https://github.com/ArthurYdalgo/laravext-go-react-starter-kit) has authentication, settings and a dashboard set up with Laravext for Go, React, TypeScript and Tailwind.

## Setup

Embed the nexus directory so the binary carries its routes:

```go
// resources/nexus.go
package resources

//go:embed all:js/nexus
var nexus embed.FS

var Nexus, _ = fs.Sub(nexus, "js/nexus")
var Laravext = laravext.New(Nexus)
```

Install the package and its middleware:

```go
// bootstrap/app.go
Packages: []laravel.Package{resources.Laravext},
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Web.Append(auth.Session[models.User]{})
	m.Web.Append(laravext.Middleware{Share: share})
},

func share(r *web.Request) (laravext.Props, error) {
	return laravext.Props{"name": config.From(r).App.Name}, nil
}
```

Register the pages:

```go
// routes/web.go
func Web(route *routing.Router, cfg *config.Config) {
	resources.Laravext.Routes(route)
}
```

The root view (`resources/views/app.html` by default) receives:

| Field | Content |
| --- | --- |
| `.Nexus` | The nexus section, with the page's `loading.html` skeleton inside |
| `.NexusStart`, `.NexusEnd` | Its tags, to put your own skeleton between them |
| `.Scripts` | The script that sets `window.__laravext` |
| `.Head` | The head tags of the request |
| `.Page`, `.PageData`, `.Props`, `.SharedProps` | The page data, for the view's own use |
| `.Data` | What handlers passed with `laravext.ViewData` |

```html
<!DOCTYPE html>
<html>
<head>
    {{vite "resources/js/app.jsx"}}
    {{.Head}}
</head>
<body>
    {{.Nexus}}
    {{.Scripts}}
</body>
</html>
```

## Routing

The nexus directory follows the PHP package's conventions:

- `page`, `layout`, `middleware` and `error` files with one of the configured extensions, and `loading.html` as the server skeleton.
- `(group)` directories add no segment; `((group))` directories add their name as a segment.
- `{param}` directories are route parameters, read with `r.PathValue("param")` and sent as `route_params`.
- Only group directories pass their conventions (all but `page`) to their subdirectories.
- Routes are named after their segments (`/settings/profile` is `settings.profile`) unless `RouteNaming` is off.

Two pages resolving to the same URI fail at boot, as do duplicate routes in Laravel for Go: its router has no overriding. To give a page a handler of its own, use the route options instead of registering the URI twice:

```go
resources.Laravext.Routes(route,
	laravext.Except("/dashboard", "/settings"),
	laravext.Handle("/login", auth.ShowLogin),
)

resources.Laravext.Routes(route.Middleware(auth.Authenticate{}), laravext.Only("/dashboard", "/settings"))
```

`Only` and `Except` take URIs and match everything under them. A handler renders with `laravext.Render`, and keeps its page's conventions:

```go
func ShowLogin(r *web.Request) *web.Response {
	return laravext.Render(laravext.Props{"canResetPassword": true})
}
```

A route registered on its own, with `route.Get`, finds its page by its URI just the same. Options change the conventions of one response:

```go
laravext.Render(props,
	laravext.WithLayout("(app)/settings/layout.jsx"),
	laravext.WithRootView("admin"),
	laravext.WithViewSkeleton("skeletons/profile", data),
	laravext.WithoutConventions(),
)
```

`Nexus` registers one page, like `Route::nexus` in PHP. It renders the page with no props when the handler is nil, and its route takes `Name`, `Middleware`, `Without`, `Where`, `WithHead`, `Limits` and `Timeout`:

```go
resources.Laravext.Nexus(route, "/", nil).Name("home")
resources.Laravext.Nexus(guest, "/reset-password/{token}", nil).Name("password.reset")
resources.Laravext.Nexus(authenticated, "/verify-email", verification.Notice).Name("verification.notice")
```

`resources.Laravext.Pages()` lists every page with its URI, name and conventions.

## Localized routing

With localization on, `Routes` and `Nexus` also register each page at its translated URI in every locale but the default one, and the names and middleware you give a page apply to all of its routes:

```go
laravext.New(Nexus, func(cfg *laravext.Config) {
	cfg.Localization.Enabled = true
	cfg.Localization.Locales = []string{"en", "pt", "es"}
	cfg.Localization.Lang = Lang // an fs.FS with pt/routes.json and es/routes.json
})
```

```json
{
    "dashboard": "painel",
    "reset-password/{token}": "redefinir-senha/{token}",
    "settings/profile": "configuracoes/perfil"
}
```

`/dashboard` is then also served at `/pt/painel`, named `pt.dashboard`. The keys are URIs without their leading slash (`/` for the root page), and a page without a translation gets no route in that locale. `Translations` takes them as a map instead, and wins over the files. `Prefix` (on unless set) starts each URI with its locale, and `RouteName` changes how the routes are named. Two routes resolving to the same URI fail at boot.

A route registered with `route.Get` isn't localized; register pages with `Nexus` to localize them.

## Shared props and view data

`Middleware.Share` returns the props of every page. Middleware and handlers add more with `laravext.Share(r, key, value)`, and pass data to the root view with `laravext.ViewData(r, key, value)`.

## Strands

Views render strands, components mounted outside the nexus, with:

```html
{{strand "PrivacyToggle" "initialState" .User.Private}}

{{startStrand "NavBar" .NavBar}}
    <nav>Loading...</nav>
{{endStrand}}
```

The data is one value, or names and values in pairs. It is JSON with `<`, `>`, `&` and `'` escaped, then HTML-escaped into the attribute.

## Server-side rendering

With `LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_ENABLED=true`, full page loads are posted as `{"html": ...}` to `LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_URL` (`http://localhost:13714/render`), and its answer is sent instead. Only the headers in `LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_FORWARDED_HEADERS` (`Cookie,Accept-Language,User-Agent`) go with it. A failing or slow server (5 seconds) is reported, and the page is sent unrendered for the client to render. `laravext.WithoutSSR(r)` skips it for one request.

## Configuration

The variables are the PHP package's, so a `.env` carries over. `LARAVEXT_FILE_EXTENSIONS` and `LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_FORWARDED_HEADERS` are config keys without a variable in PHP.

| Variable | Default | |
| --- | --- | --- |
| `LARAVEXT_ROOT_VIEW` | `app` | The root view |
| `LARAVEXT_VERSION` | Vite manifest hash | The asset version; a client with another one reloads the page |
| `LARAVEXT_FORCE_PAGE_VISIT` | `false` | Answer visits with full page loads |
| `LARAVEXT_ROUTER_URL_INTENDED_IS_ENABLED` | `true` | Send and pull the session's `url.intended` |
| `LARAVEXT_ROUTER_IS_CASE_SENSITIVE` | `false` | Keep the case of directories in URIs |
| `LARAVEXT_ROUTER_ROUTE_NAMING_IS_ENABLED` | `true` | Name the routes |
| `LARAVEXT_FILE_EXTENSIONS` | `jsx,tsx,js,ts,vue` | Extensions of convention files |
| `LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_ENABLED` | `false` | Render full page loads on the SSR server |
| `LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_URL` | `http://localhost:13714/render` | |
| `LARAVEXT_JAVASCRIPT_SERVER_SIDE_RENDERING_FORWARDED_HEADERS` | `Cookie,Accept-Language,User-Agent` | |
| `APP_LOCALES` | `APP_LOCALE` | The locales of localized routing, separated by commas |
| `APP_LOCALE` | `en` | The default locale, whose routes are the pages' own URIs |

Functions passed to `laravext.New` run after the environment is read, and win over it:

```go
laravext.New(Nexus, func(cfg *laravext.Config) {
	cfg.SSR.Timeout = 2 * time.Second
})
```

`Middleware.RootView` and `Middleware.Version` override the root view and version per request.

## Differences from the PHP package

- Routes can't be overridden by registering a URI twice; use `Only`, `Except` and `Handle`. For the same reason, two localized routes resolving to one URI fail at boot instead of the later one winning.
- Route translations come from JSON files in an `fs.FS`, or a map, instead of `lang/{locale}/routes.php`, and `RouteName` replaces the `RouteLocalizer` class.
- Conventions come from the embedded file system, so there is no routing cache to warm or clear.
- Strands are view functions instead of Blade directives.
- The intended URL is read from the session key `url.intended`, as `auth` writes it.
