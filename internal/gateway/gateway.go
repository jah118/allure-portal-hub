// Package gateway serves the report origin: the native Allure Storage publishing protocol for CI,
// authorized by project tokens, and read-only access to published reports.
package gateway

import (
	"net/http"
	"net/http/httputil"
	"net/url"

	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/publication"
	"allure-portal-hub/internal/storage"
	"allure-portal-hub/internal/store"
)

type Gateway struct {
	// config is shared with the caller so configuration changes apply to later requests.
	config      *config.Config
	store       *store.Store
	storage     *storage.Client
	publication *publication.Service
	proxy       *httputil.ReverseProxy
}

func New(c *config.Config, svc *publication.Service) (*Gateway, error) {
	target, err := url.Parse(c.StorageURL)
	if err != nil {
		return nil, err
	}
	return &Gateway{
		config:      c,
		store:       svc.Store,
		storage:     svc.Storage,
		publication: svc,
		proxy:       newProxy(target, svc.Storage.HTTP.Transport),
	}, nil
}

// Handler routes the report origin. The Storage protocol paths are fixed by the Allure CI client.
func (g *Gateway) Handler() http.Handler {
	// CI publishing: the native Storage protocol plus the metadata extension. Every /api/ path except
	// ping needs a project token, so unknown endpoints reveal nothing to anonymous callers.
	publishing := http.NewServeMux()
	exclusive := g.publication.Exclusive
	g.publish(publishing, "GET /api/history", exclusive, g.history)
	g.publish(publishing, "POST /api/reports", exclusive, g.createReport)
	g.publish(publishing, "PUT /api/reports/{id}", exclusive, g.updateReport)
	g.publish(publishing, "PUT /api/reports/{id}/files", unlocked, g.uploadReportFile)
	g.publish(publishing, "PUT /api/assets", unlocked, g.uploadAsset)
	g.publish(publishing, "POST /api/reports/{id}/metadata", exclusive, g.saveMetadata)
	g.publish(publishing, "POST /api/reports/{id}/complete", exclusive, g.completeReport)
	g.publish(publishing, "POST /api/report/{id}/delete", exclusive, g.deleteDraft)
	g.publish(publishing, "/", exclusive, func(w http.ResponseWriter, r *http.Request, _ publisher) {
		httpjson.Error(w, http.StatusNotFound, "unsupported publishing endpoint")
	})

	// Published reports, read-only.
	reports := http.NewServeMux()
	reports.HandleFunc("GET /{$}", g.home)
	reports.Handle("GET /reports/tree", g.proxy)
	reports.HandleFunc("GET /-/view/{id}", g.viewer)
	reports.HandleFunc("GET /-/viewer.css", viewerAsset("viewer.css", "text/css; charset=utf-8"))
	reports.HandleFunc("GET /-/viewer.js", viewerAsset("viewer.js", "text/javascript; charset=utf-8"))
	reports.HandleFunc("GET /assets/{path...}", g.asset)
	reports.HandleFunc("GET /{id}", g.report)
	reports.HandleFunc("GET /{id}/{path...}", g.report)
	reports.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			httpjson.Error(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		httpjson.Error(w, http.StatusNotFound, "not found")
	})

	mux := http.NewServeMux()
	mux.Handle("GET /api/ping", g.proxy)
	mux.Handle("/api/", publishing)
	mux.Handle("/", reports)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
