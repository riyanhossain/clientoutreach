package app

import "github.com/riyanhossain/clientoutreach/internal/fleet/publish"

// Publisher returns the optional social publishing service
// (architecture-fleet §15.3).
func (a *App) Publisher() *publish.Service { return a.publisher }
