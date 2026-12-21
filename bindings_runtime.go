//go:build !bindings

package main

// extraBindings is empty in the running application: the child window facade
// is bound only inside the child editor process.
func extraBindings() []interface{} {
	return nil
}
