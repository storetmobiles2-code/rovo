//go:build !testhooks

package app

import "net/http"

// TesthooksHandler is nil in normal builds: there is no /_test/* surface, whatever the
// configuration says.
func (a *App) TesthooksHandler() http.Handler { return nil }
