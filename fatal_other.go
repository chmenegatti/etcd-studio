//go:build !windows && !linux

package main

// showFatal: no macOS o erro já vai para o stderr.
func showFatal(string) {}
