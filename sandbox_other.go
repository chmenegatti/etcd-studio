//go:build !linux

package main

// checkWebKitSandbox só tem o que conferir no Linux (WebKitGTK + bubblewrap).
func checkWebKitSandbox() error { return nil }
