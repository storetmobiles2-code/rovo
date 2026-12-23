//go:build !testhooks

package app

import (
	"strings"
	"testing"

	platform "github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/config"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/testhooks"
)

// A normal (production) build has no test-control surface even when it is configured (charter §4).
func TestNoTesthooksInNormalBuilds(t *testing.T) {
	a := &App{Deps: &platform.Deps{Config: &config.Config{TesthooksAddr: ":9191", TesthooksSecret: strings.Repeat("x", 16)}}}
	if testhooks.Enabled || a.TesthooksHandler() != nil {
		t.Fatal("test hooks are compiled into a normal build")
	}
}
