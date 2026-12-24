package portal

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/model"
)

//go:embed web
var web embed.FS

// views maps a view name to the layout combined with web/templates/<name>.html.
var views = func() map[string]*template.Template {
	layout := template.Must(template.New("layout.html").Funcs(templateFuncs).ParseFS(web, "web/templates/layout.html"))
	views := map[string]*template.Template{}
	for _, name := range []string{"home", "login", "project", "admin", "edit", "token", "error"} {
		views[name] = template.Must(template.Must(layout.Clone()).ParseFS(web, "web/templates/"+name+".html"))
	}
	// The API viewer has its own layout to isolate its styles from the portal.
	views["docs"] = template.Must(template.ParseFS(web, "web/docs.html"))
	return views
}()

var styleVersion = fmt.Sprintf("%x", sha256.Sum256(mustRead("web/static/style.css")))

var templateFuncs = template.FuncMap{
	"styleVersion": func() string { return styleVersion },
	"date": func(v int64) string {
		if v == 0 {
			return "Never"
		}
		return time.Unix(v, 0).UTC().Format("02 Jan 2006 · 15:04 UTC")
	},
	// query escapes a query value outside URL attributes, where html/template does not.
	"query": url.QueryEscape,
	"short": func(s string) string {
		if len(s) > 10 {
			return s[:10]
		}
		return s
	},
	"reportStatus":     reportStatus,
	"publicationLabel": publicationLabel,
	"publicationNote":  publicationNote,
}

func reportStatus(r model.Run) string {
	if r.State == model.StateReady {
		return r.Summary.Outcome()
	}
	return r.State
}

func publicationLabel(r model.Run) string {
	switch r.State {
	case model.StateReady:
		return r.Summary.Outcome()
	case model.StateDraft:
		return "Uploading"
	case model.StateCompleting:
		return "Confirming publication"
	case model.StateFailed:
		return "Publication failed"
	case model.StateExpired:
		return "Expired"
	case model.StateDeleted:
		return "Deleted"
	case model.StateDeleting:
		return "Deleting"
	default:
		return r.State
	}
}

func publicationNote(r model.Run) string {
	if r.PublicationError != "" {
		return r.PublicationError
	}
	switch r.State {
	case model.StateDraft:
		if time.Since(time.Unix(r.UpdatedAt, 0)) > time.Hour {
			return "No upload activity for over an hour. Check CI; abandoned drafts are removed automatically."
		}
		return "Waiting for CI to finish uploading. Check the CI build if progress stops."
	case model.StateCompleting:
		return "Waiting for Storage confirmation. The hub retries automatically."
	case model.StateFailed:
		return "Check the CI build and retry the publisher. The previous successful report remains available."
	case model.StateExpired:
		return "The report is no longer in Storage. Its history entry remains visible."
	case model.StateDeleting:
		return "Deletion is pending. The hub retries automatically."
	default:
		return ""
	}
}

type projectCard struct {
	Project model.Project
	Latest  *model.Run
}

// page is the data every view renders from; each view uses the fields it needs.
type page struct {
	ReturnTo      string
	CurrentBefore int64
	Title         string
	Error         string
	Status        int

	Session      model.Session
	Version      string
	ReportOrigin string
	// Opt-in open modes, from configuration.
	AnonymousProjects  bool
	AutoCreateProjects bool
	// SharedToken reports whether a shared publishing token is active (admin page).
	SharedToken bool

	// home and admin
	Query      string
	Projects   []projectCard
	Users      []model.User
	AddingUser bool
	NewUser    model.User

	// project
	Project         model.Project
	Runs            []model.Run
	Branch          string
	Branches        []string
	Before          int64
	CanDeleteBranch bool
	HasLatest       bool
	LatestError     string
	ProjectLinks    []model.Project

	// edit and token
	CreateProject   bool
	Tokens          []model.Token
	TokenName       string
	Token           string
	GiteaSetup      string
	WoodpeckerSetup string
	GitLabSetup     string
}

func renderView(w io.Writer, view string, data page) error {
	return views[view].Execute(w, data)
}

func (p *Portal) render(w http.ResponseWriter, r *http.Request, view string, data page) {
	data.Session = session(r)
	if view == "login" {
		data.ReturnTo = loginReturnPath(r.FormValue("next"))
	}
	data.Version, data.ReportOrigin = p.config.Version, p.config.ReportBaseURL
	data.AnonymousProjects, data.AutoCreateProjects = p.config.AnonymousProjects, p.config.AutoCreateProjects
	data.GiteaSetup, data.WoodpeckerSetup, data.GitLabSetup = giteaSetup, woodpeckerSetup, gitlabSetup
	var b bytes.Buffer
	if err := renderView(&b, view, data); err != nil {
		slog.Error("render page", "view", view, "error", err)
		httpjson.Error(w, http.StatusInternalServerError, "cannot render page")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if data.Status != 0 {
		w.WriteHeader(data.Status)
	}
	_, _ = w.Write(b.Bytes())
}

func mustRead(name string) []byte {
	body, err := web.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return body
}

// static serves an embedded file. cacheable files may be cached for an hour; the rest follow the
// portal's no-store default so script changes apply immediately.
func static(name, contentType string, cacheable bool) http.HandlerFunc {
	body := mustRead("web/" + name)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		if cacheable {
			w.Header().Set("Cache-Control", "public,max-age=3600")
		}
		_, _ = w.Write(body)
	}
}
