//go:build !windows

package main

import "log"

func autostartOn() bool     { return false }
func setAutostart(on bool)  {}
func openWindow(url string) { log.Println("UI:", url) }
