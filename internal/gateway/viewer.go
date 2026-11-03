package gateway

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"
	"net/url"

	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/model"
)

//go:embed web/viewer.html web/viewer.css web/viewer.js
var viewerFiles embed.FS

var viewerTemplate = template.Must(template.ParseFS(viewerFiles, "web/viewer.html"))

func (g *Gateway) viewer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !model.ValidID(id) {
		httpjson.Error(w, http.StatusNotFound, "report not found")
		return
	}
	run, err := g.store.Run(r.Context(), id)
	if err != nil || run.State != model.StateReady {
		httpjson.Error(w, http.StatusNotFound, "report is not published or has expired")
		return
	}
	project, err := g.store.Project(r.Context(), run.ProjectSlug)
	if err != nil || project.Deleting {
		httpjson.Error(w, http.StatusNotFound, "project not found")
		return
	}
	data := struct {
		Name, Branch, ProjectURL, PortalURL, ReportURL string
	}{project.Name, run.Branch,
		g.config.BaseURL + "/p/" + project.Slug + "?branch=" + url.QueryEscape(run.Branch),
		g.config.BaseURL, "/" + id}
	var body bytes.Buffer
	if err := viewerTemplate.Execute(&body, data); err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot render report viewer")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; frame-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	_, _ = w.Write(body.Bytes())
}

func viewerAsset(name, contentType string) http.HandlerFunc {
	body, err := viewerFiles.ReadFile("web/" + name)
	if err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "public,max-age=3600")
		_, _ = w.Write(body)
	}
}
