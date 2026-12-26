//go:build !windows

package main

import "errors"

func joinWifi(ssid, pass string) error { return errors.New("only on Windows") }
