package portal

import (
	"net/http"
	"strings"

	"allure-portal-hub/internal/api"
	"allure-portal-hub/internal/httpjson"
)

// apiServer implements the generated api.ServerInterface, so every JSON API operation in
// internal/api/openapi.yaml is routed here and a missing handler does not compile.
// Handlers read path values from the request, as the shared form handlers do.
type apiServer struct{ *Portal }

var _ api.ServerInterface = apiServer{}

func (s apiServer) GetSession(w http.ResponseWriter, r *http.Request)   { s.getSession(w, r) }
func (s apiServer) ListProjects(w http.ResponseWriter, r *http.Request) { s.listProjects(w, r) }
func (s apiServer) GetProject(w http.ResponseWriter, r *http.Request, _ api.Slug) {
	s.getProject(w, r)
}
func (s apiServer) ListReports(w http.ResponseWriter, r *http.Request, _ api.Slug, _ api.ListReportsParams) {
	s.listReports(w, r)
}
func (s apiServer) GetLatestReport(w http.ResponseWriter, r *http.Request, _ api.Slug, _ api.GetLatestReportParams) {
	s.getLatest(w, r)
}
func (s apiServer) CreateProject(w http.ResponseWriter, r *http.Request) {
	s.manage(s.createProject)(w, r)
}
func (s apiServer) UpdateProject(w http.ResponseWriter, r *http.Request, _ api.Slug) {
	s.manage(s.updateProject)(w, r)
}
func (s apiServer) DeleteProject(w http.ResponseWriter, r *http.Request, _ api.Slug) {
	s.manage(s.deleteProject)(w, r)
}
func (s apiServer) ListTokens(w http.ResponseWriter, r *http.Request, _ api.Slug) {
	s.manage(s.listTokens)(w, r)
}
func (s apiServer) CreateToken(w http.ResponseWriter, r *http.Request, _ api.Slug) {
	s.manage(s.createToken)(w, r)
}
func (s apiServer) RotateToken(w http.ResponseWriter, r *http.Request, _ api.Slug, _ api.Id) {
	s.manage(s.rotateToken)(w, r)
}
func (s apiServer) RevokeToken(w http.ResponseWriter, r *http.Request, _ api.Slug, _ api.Id) {
	s.manage(s.revokeToken)(w, r)
}
func (s apiServer) DeleteReport(w http.ResponseWriter, r *http.Request, _ api.Slug, _ api.Id) {
	s.manage(s.deleteReport)(w, r)
}
func (s apiServer) DeleteBranchReports(w http.ResponseWriter, r *http.Request, _ api.Slug, _ string) {
	s.manage(s.deleteBranch)(w, r)
}
func (s apiServer) ListUsers(w http.ResponseWriter, r *http.Request) { s.manage(s.listUsers)(w, r) }
func (s apiServer) CreateUser(w http.ResponseWriter, r *http.Request) {
	s.manage(s.createUser)(w, r)
}
func (s apiServer) UpdateUser(w http.ResponseWriter, r *http.Request, _ api.Id) {
	s.manage(s.updateUser)(w, r)
}

// apiRoutes registers the generated routes. OpenAPI path parameters are one segment, but branch
// names contain slashes, so the branch parameter takes the rest of the path.
type apiRoutes struct{ *http.ServeMux }

func (m apiRoutes) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	m.ServeMux.HandleFunc(strings.Replace(pattern, "{branch}", "{branch...}", 1), h)
}

func (p *Portal) registerAPI(mux *http.ServeMux) {
	api.HandlerWithOptions(apiServer{p}, api.StdHTTPServerOptions{
		BaseRouter: apiRoutes{mux},
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpjson.Error(w, http.StatusBadRequest, err.Error())
		},
	})
}
