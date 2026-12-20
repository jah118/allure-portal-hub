package gateway

import (
	"io/fs"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/model"
)

const msgNotFound = "not found"

// newProxy forwards public report reads to Storage without browser credentials and without letting
// Storage set cookies or CORS grants on the report origin.
func newProxy(target *url.URL, transport http.RoundTripper) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			for _, h := range []string{"Authorization", "Cookie", "Origin", "Referer"} {
				p.Out.Header.Del(h)
			}
		},
		ModifyResponse: func(r *http.Response) error {
			r.Header.Del("Set-Cookie")
			r.Header.Del("Access-Control-Allow-Origin")
			r.Header.Del("Access-Control-Allow-Credentials")
			r.Header.Set("X-Content-Type-Options", "nosniff")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			httpjson.Error(w, http.StatusBadGateway, "report storage unavailable")
		},
	}
}

func (g *Gateway) home(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, g.config.BaseURL, http.StatusFound)
}

func (g *Gateway) asset(w http.ResponseWriter, r *http.Request) {
	if !validPath(r.PathValue("path")) {
		httpjson.Error(w, http.StatusNotFound, msgNotFound)
		return
	}
	g.proxy.ServeHTTP(w, r)
}

// report serves a published report and its files; drafts, failed and expired reports stay hidden.
func (g *Gateway) report(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !model.ValidID(id) {
		httpjson.Error(w, http.StatusNotFound, msgNotFound)
		return
	}
	run, err := g.store.Run(r.Context(), id)
	if err != nil || run.State != model.StateReady {
		httpjson.Error(w, http.StatusNotFound, "report is not published or has expired")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/"+id+"/") && !validPath(strings.TrimSuffix(r.PathValue("path"), "/")) {
		httpjson.Error(w, http.StatusNotFound, msgNotFound)
		return
	}
	g.proxy.ServeHTTP(w, r)
}

// validPath accepts clean relative paths without traversal, drive letters or control characters.
func validPath(v string) bool {
	return v != "." && len(v) <= 2048 && fs.ValidPath(v) && !strings.ContainsAny(v, "\\\x00:\r\n")
}
