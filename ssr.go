package laravext

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"

	"go.laravel.com/web"
)

// serverRender sends the page to the SSR server that @laravext/react/server
// or @laravext/vue3/server serves, which renders the nexus and strands into
// the document. A server that is down, slow, or fails leaves the page to the
// client.
func serverRender(r *web.Request, cfg SSRConfig, document []byte) []byte {
	rendered, err := postDocument(r, cfg, document)
	if err != nil {
		r.Report(fmt.Errorf("laravext: server-side rendering at %s failed, so the page renders in the browser: %w", cfg.URL, err))
		return document
	}

	return rendered
}

func postDocument(r *web.Request, cfg SSRConfig, document []byte) ([]byte, error) {
	payload, err := encode(map[string]string{"html": string(document)})
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(r.Context(), cfg.Timeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	for _, name := range cfg.ForwardedHeaders {
		for _, value := range r.Header.Values(name) {
			request.Header.Add(name, value)
		}
	}

	reply, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer reply.Body.Close()

	body, err := io.ReadAll(reply.Body)
	if err != nil {
		return nil, err
	}
	if reply.StatusCode < 200 || reply.StatusCode > 299 {
		return nil, fmt.Errorf("the server answered %s: %s", reply.Status, bytes.TrimSpace(body))
	}

	return body, nil
}
