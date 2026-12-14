package portal

import (
	"context"
	"errors"
	"net/http"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

// userInput is a submitted account. An empty password keeps the current one on update.
type userInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Enabled  bool   `json:"enabled"`
}

// saveUser creates (id "") or updates an account. Only administrators manage people.
func (p *Portal) saveUser(ctx context.Context, admin model.User, id string, in userInput) (model.User, error) {
	if !admin.IsAdmin() {
		return model.User{}, fail(http.StatusForbidden, "administrator required")
	}
	create := id == ""
	if create {
		id = model.ID()
	}
	u := model.User{ID: id, Username: in.Username, Role: in.Role, Enabled: in.Enabled}
	if !model.ValidUsername(u.Username) || (u.Role != model.RoleAdmin && u.Role != model.RoleDeveloper) {
		return u, fail(http.StatusBadRequest, "invalid username or role")
	}
	if create || in.Password != "" {
		hash, err := auth.Password(in.Password)
		if err != nil {
			return u, fail(http.StatusBadRequest, err.Error())
		}
		u.PasswordHash = hash
	}
	// Callers hold the publishing lock (see Portal.manage), so the name cannot be taken in between.
	if other, err := p.store.UserByName(ctx, u.Username); err == nil && other.ID != id {
		return u, fail(http.StatusConflict, "username is already in use")
	}
	err := p.store.SaveUser(ctx, u, create)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return u, fail(http.StatusNotFound, "user not found")
	case errors.Is(err, store.ErrConflict):
		return u, fail(http.StatusConflict, "the last administrator must remain enabled")
	}
	return u, err
}

// Admin user API.

func (p *Portal) listUsers(w http.ResponseWriter, r *http.Request, user model.User) {
	if !user.IsAdmin() {
		httpjson.Error(w, http.StatusForbidden, "administrator required")
		return
	}
	users, err := p.store.Users(r.Context())
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot list users")
		return
	}
	httpjson.Write(w, http.StatusOK, users)
}

func (p *Portal) createUser(w http.ResponseWriter, r *http.Request, user model.User) {
	p.writeUser(w, r, user, "", http.StatusCreated)
}

func (p *Portal) updateUser(w http.ResponseWriter, r *http.Request, user model.User) {
	p.writeUser(w, r, user, r.PathValue("id"), http.StatusOK)
}

// writeUser applies the fields present in the body; on update, absent fields keep their values,
// as project updates do.
func (p *Portal) writeUser(w http.ResponseWriter, r *http.Request, admin model.User, id string, status int) {
	var in userInput
	if id != "" && admin.IsAdmin() {
		current, err := p.store.User(r.Context(), id)
		if err != nil {
			httpjson.Error(w, http.StatusNotFound, "user not found")
			return
		}
		in = userInput{Username: current.Username, Role: current.Role, Enabled: current.Enabled}
	}
	if !httpjson.Decode(w, r, &in, httpjson.MaxBody) {
		return
	}
	u, err := p.saveUser(r.Context(), admin, id, in)
	if err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, status, u)
}

// User forms.

func userForm(r *http.Request) userInput {
	return userInput{
		Username: r.PostFormValue("username"),
		Password: r.PostFormValue("password"),
		Role:     r.PostFormValue("role"),
		Enabled:  r.PostFormValue("enabled") == "on",
	}
}

func (p *Portal) createUserForm(w http.ResponseWriter, r *http.Request, admin model.User) {
	p.submitUserForm(w, r, admin, "")
}

func (p *Portal) updateUserForm(w http.ResponseWriter, r *http.Request, admin model.User) {
	p.submitUserForm(w, r, admin, r.PathValue("id"))
}

// submitUserForm saves a person and, on failure, shows the administration page with the
// submitted values (never the password) in place.
func (p *Portal) submitUserForm(w http.ResponseWriter, r *http.Request, admin model.User, id string) {
	in := userForm(r)
	_, err := p.saveUser(r.Context(), admin, id, in)
	if err == nil {
		http.Redirect(w, r, adminPath, http.StatusSeeOther)
		return
	}
	data, loadErr := p.adminData(r.Context(), admin)
	if loadErr != nil {
		p.formFailed(w, r, err, "", page{})
		return
	}
	submitted := model.User{ID: id, Username: in.Username, Role: in.Role, Enabled: in.Enabled}
	if id == "" {
		data.AddingUser, data.NewUser = true, submitted
	}
	for i := range data.Users {
		if data.Users[i].ID == id {
			data.Users[i] = submitted
		}
	}
	p.formFailed(w, r, err, "admin", data)
}
