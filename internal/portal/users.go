package portal

import (
	"context"
	"net/http"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/model"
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
	if create || in.Password != "" {
		hash, err := auth.Password(in.Password)
		if err != nil {
			return u, fail(http.StatusBadRequest, err.Error())
		}
		u.PasswordHash = hash
	}
	if err := p.store.SaveUser(ctx, u, create); err != nil {
		return u, fail(http.StatusBadRequest, "cannot save user: check unique username, role, and last administrator")
	}
	return u, nil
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

func (p *Portal) writeUser(w http.ResponseWriter, r *http.Request, admin model.User, id string, status int) {
	var in userInput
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
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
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
