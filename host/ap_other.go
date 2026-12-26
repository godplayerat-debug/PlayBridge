//go:build !windows

package main

func apStart()                {}
func apStop()                 {}
func apState() map[string]any { return map[string]any{"on": false, "status": "only on Windows"} }
func ensureFirewall()         {}
