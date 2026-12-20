package portal

import (
	"context"
	"errors"
	"net/http"
	"time"

	"allure-portal-hub/internal/httpjson"
)

func (p *Portal) Health(w http.ResponseWriter, r *http.Request) {
	if err := p.CheckHealth(r.Context()); err != nil {
		httpjson.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]bool{"ok": true})
}

// CheckHealth reports whether the registry database and Storage both answer.
func (p *Portal) CheckHealth(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if p.store.DB.PingContext(ctx) != nil {
		return errors.New("database unavailable")
	}
	if _, err := p.storage.JSON(ctx, http.MethodGet, "/api/ping", "", nil, nil); err != nil {
		return errors.New("storage unavailable")
	}
	return nil
}
