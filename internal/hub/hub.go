// Package hub wires the portal and report origins around one publication service.
package hub

import (
	"context"
	"net/http"

	"allure-portal-hub/internal/config"
	"allure-portal-hub/internal/gateway"
	"allure-portal-hub/internal/portal"
	"allure-portal-hub/internal/publication"
	"allure-portal-hub/internal/storage"
	"allure-portal-hub/internal/store"
)

type Hub struct {
	// Config is read on every request, so changes apply to both origins.
	Config      config.Config
	Store       *store.Store
	Storage     *storage.Client
	Publication *publication.Service

	portal  *portal.Portal
	gateway *gateway.Gateway
}

func New(ctx context.Context, c config.Config, s *store.Store, up *storage.Client) (*Hub, error) {
	svc, err := publication.New(ctx, s, up, c.ReconcileItemTimeout, c.DraftTTL)
	if err != nil {
		return nil, err
	}
	h := &Hub{Config: c, Store: s, Storage: up, Publication: svc}
	if h.portal, err = portal.New(&h.Config, svc); err != nil {
		return nil, err
	}
	if h.gateway, err = gateway.New(&h.Config, svc); err != nil {
		return nil, err
	}
	return h, nil
}

// Portal handles the portal origin: pages, the management API and its documentation.
func (h *Hub) Portal() http.Handler { return h.portal.Handler() }

// Reports handles the report origin: CI publishing and published reports.
func (h *Hub) Reports() http.Handler { return h.gateway.Handler() }

// Reconcile runs one background repair pass.
func (h *Hub) Reconcile(ctx context.Context) error { return h.Publication.Reconcile(ctx) }

// Ready checks the same dependencies as the portal health check.
func (h *Hub) Ready(w http.ResponseWriter, r *http.Request) { h.portal.Health(w, r) }
