package portal

import (
	"errors"
	"log/slog"
	"net/http"

	"allure-portal-hub/internal/httpjson"
)

// apiError is a failure with the HTTP status and message the caller should see. Management
// operations return it so JSON handlers and form handlers report the same outcome.
type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return e.msg }

// Messages shared by several handlers.
const (
	msgSignIn      = "sign in required"
	msgListReports = "cannot list reports"
	msgSaveToken   = "cannot save token"
)

func fail(status int, msg string) error { return &apiError{status: status, msg: msg} }

// storageFailed mirrors httpjson.StorageError for operations that report through apiError.
func storageFailed(err error) error {
	slog.Warn("storage request failed", "error", err)
	return fail(http.StatusBadGateway, "report storage unavailable; retry safely")
}

// errorStatus unpacks an operation error; anything that is not an apiError is an internal error.
func errorStatus(err error) (int, string) {
	if e, ok := errors.AsType[*apiError](err); ok {
		return e.status, e.msg
	}
	slog.Error("management operation failed", "error", err)
	return http.StatusInternalServerError, "internal error"
}

// writeError answers a JSON API request with an operation error.
func writeError(w http.ResponseWriter, err error) {
	status, msg := errorStatus(err)
	httpjson.Error(w, status, msg)
}

// formFailed re-renders a form's page with the submitted values and the error. Authorization
// failures get a bare error page so they never show protected controls.
func (p *Portal) formFailed(w http.ResponseWriter, r *http.Request, err error, view string, data page) {
	status, msg := errorStatus(err)
	if status == http.StatusUnauthorized || status == http.StatusForbidden || view == "" {
		view, data = "error", page{Title: "Could not save changes"}
	}
	data.Status, data.Error = status, msg
	p.render(w, r, view, data)
}
