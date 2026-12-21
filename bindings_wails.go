//go:build bindings

package main

import "atlas/internal/editorwindow"

// extraBindings makes the narrow child window bridge discoverable by
// `wails generate module`. It is only compiled into the bindings helper
// executable; the running parent application does not expose this facade.
func extraBindings() []interface{} {
	return []interface{}{new(editorwindow.Facade)}
}
