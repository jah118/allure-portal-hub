package portal

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"allure-portal-hub/internal/auth"
	"allure-portal-hub/internal/httpjson"
	"allure-portal-hub/internal/model"
	"allure-portal-hub/internal/store"
)

const maxTokenNameBytes = 100

// Token operations. Secrets are returned once and only their hashes are stored.

func (p *Portal) issueToken(ctx context.Context, user model.User, slug, name string) (model.Project, string, model.Token, error) {
	project, err := p.activeProject(ctx, user, slug)
	if err != nil {
		return project, "", model.Token{}, err
	}
	if strings.TrimSpace(name) == "" || len(name) > maxTokenNameBytes {
		return project, "", model.Token{}, fail(http.StatusBadRequest, "token name must contain 1–100 bytes")
	}
	secret, token, err := p.mintToken(ctx, func(hash string) (model.Token, error) {
		return p.store.AddToken(ctx, project.Slug, name, hash)
	})
	return project, secret, token, err
}

// replaceToken gives an existing credential a new secret; the old secret stops working.
func (p *Portal) replaceToken(ctx context.Context, user model.User, slug, id string) (model.Project, string, model.Token, error) {
	project, err := p.activeProject(ctx, user, slug)
	if err != nil {
		return project, "", model.Token{}, err
	}
	tokens, err := p.store.Tokens(ctx, project.Slug)
	if err != nil {
		return project, "", model.Token{}, fail(http.StatusInternalServerError, "cannot list tokens")
	}
	if !slices.ContainsFunc(tokens, func(t model.Token) bool { return t.ID == id }) {
		return project, "", model.Token{}, fail(http.StatusNotFound, "token not found")
	}
	secret, token, err := p.mintToken(ctx, func(hash string) (model.Token, error) {
		return p.store.RotateToken(ctx, project.Slug, id, hash)
	})
	return project, secret, token, err
}

// mintToken creates a Storage secret and saves only its hash.
func (p *Portal) mintToken(ctx context.Context, save func(hash string) (model.Token, error)) (string, model.Token, error) {
	secret, err := p.storage.MintToken(ctx)
	if err != nil {
		return "", model.Token{}, storageFailed(err)
	}
	token, err := save(auth.Hash(secret))
	if err != nil {
		return "", model.Token{}, fail(http.StatusInternalServerError, msgSaveToken)
	}
	return secret, token, nil
}

func (p *Portal) removeToken(ctx context.Context, user model.User, slug, id string) error {
	project, err := p.activeProject(ctx, user, slug)
	if err != nil {
		return err
	}
	if err = p.store.RevokeToken(ctx, project.Slug, id); err != nil {
		return fail(http.StatusNotFound, "token not found")
	}
	return nil
}

// Admin token API.

func (p *Portal) listTokens(w http.ResponseWriter, r *http.Request, user model.User) {
	project, err := p.activeProject(r.Context(), user, r.PathValue("slug"))
	if err != nil {
		writeError(w, err)
		return
	}
	tokens, err := p.store.Tokens(r.Context(), project.Slug)
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, "cannot list tokens")
		return
	}
	httpjson.Write(w, http.StatusOK, tokens)
}

func (p *Portal) createToken(w http.ResponseWriter, r *http.Request, user model.User) {
	var in struct {
		Name string `json:"name"`
	}
	if !httpjson.Decode(w, r, &in, httpjson.MaxBody) {
		return
	}
	_, secret, token, err := p.issueToken(r.Context(), user, r.PathValue("slug"), in.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusCreated, map[string]any{"token": secret, "credential": token})
}

func (p *Portal) rotateToken(w http.ResponseWriter, r *http.Request, user model.User) {
	_, secret, token, err := p.replaceToken(r.Context(), user, r.PathValue("slug"), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"token": secret, "credential": token})
}

func (p *Portal) revokeToken(w http.ResponseWriter, r *http.Request, user model.User) {
	if err := p.removeToken(r.Context(), user, r.PathValue("slug"), r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]bool{"revoked": true})
}

// Token forms. A new secret is shown once on the token page.

func (p *Portal) createTokenForm(w http.ResponseWriter, r *http.Request, user model.User) {
	name := r.PostFormValue("name")
	project, secret, _, err := p.issueToken(r.Context(), user, r.PathValue("slug"), name)
	if err != nil {
		p.projectActionFailed(w, r, user, err, name)
		return
	}
	p.render(w, r, "token", page{Title: "Copy CI token", Project: project, Token: secret})
}

func (p *Portal) rotateTokenForm(w http.ResponseWriter, r *http.Request, user model.User) {
	project, secret, _, err := p.replaceToken(r.Context(), user, r.PathValue("slug"), r.PathValue("id"))
	if err != nil {
		p.projectActionFailed(w, r, user, err, "")
		return
	}
	p.render(w, r, "token", page{Title: "Copy CI token", Project: project, Token: secret})
}

// Shared token (AUTO_CREATE_PROJECTS): one secret that publishes to every project. Only its hash is
// kept, as a setting, so issuing a new one replaces the old.

func (p *Portal) sharedTokenAllowed(w http.ResponseWriter, r *http.Request, user model.User) bool {
	if !p.config.AutoCreateProjects {
		p.deny(w, r, http.StatusNotFound, "not found")
		return false
	}
	if !user.IsAdmin() {
		p.deny(w, r, http.StatusForbidden, "administrator required")
		return false
	}
	return true
}

func (p *Portal) sharedTokenForm(w http.ResponseWriter, r *http.Request, user model.User) {
	if !p.sharedTokenAllowed(w, r, user) {
		return
	}
	secret, err := p.storage.MintToken(r.Context())
	if err != nil {
		p.formFailed(w, r, storageFailed(err), "", page{})
		return
	}
	if err = p.store.SetSetting(r.Context(), store.SharedTokenKey, auth.Hash(secret)); err != nil {
		p.deny(w, r, http.StatusInternalServerError, msgSaveToken)
		return
	}
	p.render(w, r, "token", page{Title: "Copy shared CI token", Token: secret})
}

func (p *Portal) revokeSharedTokenForm(w http.ResponseWriter, r *http.Request, user model.User) {
	if !p.sharedTokenAllowed(w, r, user) {
		return
	}
	if err := p.store.SetSetting(r.Context(), store.SharedTokenKey, ""); err != nil {
		p.deny(w, r, http.StatusInternalServerError, "cannot revoke token")
		return
	}
	http.Redirect(w, r, adminPath, http.StatusSeeOther)
}

func (p *Portal) revokeTokenForm(w http.ResponseWriter, r *http.Request, user model.User) {
	slug := r.PathValue("slug")
	if err := p.removeToken(r.Context(), user, slug, r.PathValue("id")); err != nil {
		p.projectActionFailed(w, r, user, err, "")
		return
	}
	http.Redirect(w, r, adminProjects+slug, http.StatusSeeOther)
}
