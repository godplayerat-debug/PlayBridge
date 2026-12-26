//go:build !windows

package main

func ensureFFmpeg() error  { return nil }
func showError(msg string) {}
