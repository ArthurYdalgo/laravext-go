package laravext

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"strings"

	"go.laravel.com/vite"
	"go.laravel.com/web"
)

// Props are the props of a page, by name. Values may be anything that
// encodes to JSON, including models.
type Props map[string]any

// Middleware enables Laravext responses on the routes it wraps. Append it to
// the web middleware group after the authentication middleware:
//
//	m.Web.Append(laravext.Middleware{Share: share})
//
// Every field is optional.
type Middleware struct {
	// RootView is the view rendered on full page visits, receiving a [Root].
	// When empty, the RootView setting is used.
	RootView string
	// Share returns the shared props of every page, such as the signed-in
	// user. It runs before the handler, and an error it returns fails the
	// request.
	Share func(r *web.Request) (Props, error)
	// Version returns the asset version. When nil, the Version setting is
	// used, or the hash of the Vite manifest when that's empty.
	Version func(r *web.Request) string
}

type contextKey struct{}

type state struct {
	laravext *Laravext
	rootView string
	shared   Props
	version  string
	viewData map[string]any
	noSSR    bool
}

// Handle attaches the shared props to r and runs next.
func (m Middleware) Handle(r *web.Request, next web.Next) *web.Response {
	l := From(r)
	cfg, _, _ := l.loaded()

	shared := Props{}
	if m.Share != nil {
		props, err := m.Share(r)
		if err != nil {
			return web.Fail(err)
		}
		maps.Copy(shared, props)
	}

	st := &state{
		laravext: l,
		rootView: cmp.Or(m.RootView, cfg.RootView, "app"),
		shared:   shared,
		version:  m.version(r, cfg),
		viewData: map[string]any{},
	}
	res := next(r.WithContext(context.WithValue(r.Context(), contextKey{}, st)))
	vary(res)

	return res
}

func (m Middleware) version(r *web.Request, cfg Config) string {
	if m.Version != nil {
		return m.Version(r)
	}
	if cfg.Version != "" {
		return cfg.Version
	}
	hash, _ := vite.From(r).ManifestHash()

	return hash
}

func vary(res *web.Response) {
	for _, value := range res.Header.Values("Vary") {
		for name := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(name), headerLaravext) {
				return
			}
		}
	}
	res.Header.Add("Vary", headerLaravext)
}

func from(r *web.Request, caller string) (*state, error) {
	st, ok := r.Context().Value(contextKey{}).(*state)
	if !ok {
		return nil, fmt.Errorf("laravext.%s: %s %s has no Laravext: add laravext.Middleware to its route's middleware", caller, r.Method, r.URL.Path)
	}

	return st, nil
}

func mustFrom(r *web.Request, caller string) *state {
	st, err := from(r, caller)
	if err != nil {
		panic(err)
	}

	return st
}

// Share adds a shared prop to the page rendered by r, such as from a route
// group's middleware. It panics if the route doesn't have [Middleware].
func Share(r *web.Request, key string, value any) {
	mustFrom(r, "Share").shared[key] = value
}

// ViewData adds a value to [Root.Data] for the root view of the page
// rendered by r, such as a theme class for the <html> element. The client
// doesn't receive it. It panics if the route doesn't have [Middleware].
func ViewData(r *web.Request, key string, value any) {
	mustFrom(r, "ViewData").viewData[key] = value
}

// WithoutSSR renders the page of r without server-side rendering, even when
// it's enabled. It panics if the route doesn't have [Middleware].
func WithoutSSR(r *web.Request) {
	mustFrom(r, "WithoutSSR").noSSR = true
}
