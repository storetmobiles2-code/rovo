//go:build testhooks

package app

import (
	"net/http"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/testhooks"
)

// TesthooksHandler returns the /_test/* surface for E2E runs, or nil when no address is
// configured. It exposes the outbox of this process: login codes are sent by the api process, so
// that is the one that serves it. The clock and job controls are not wired and answer 501.
func (a *App) TesthooksHandler() http.Handler {
	cfg := a.Deps.Config
	if cfg.TesthooksAddr == "" {
		return nil
	}
	a.Deps.Services["testhooks"] = &testhooks.Controls{Outbox: a.Outbox}
	mux := http.NewServeMux()
	testhooks.Mount(mux, &testhooks.Config{Addr: cfg.TesthooksAddr, Secret: cfg.TesthooksSecret}, a.Deps)
	return mux
}
