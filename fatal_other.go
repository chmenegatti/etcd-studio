//go:build !windows

package main

// showFatal: fora do Windows o erro já vai para o stderr.
func showFatal(string) {}
