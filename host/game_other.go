//go:build !windows

package main

import "errors"

func prepareGame(pw, ph int) (Rect, Toucher, error) {
	return Rect{}, nil, errors.New("game mode needs Windows")
}

type engineInfo struct {
	Installed  bool   `json:"installed"`
	Installing bool   `json:"installing"`
	Msg        string `json:"msg"`
}

func engineState() engineInfo { return engineInfo{Msg: "only on Windows"} }
func installEngine()          {}
func setDPIAware()            {}
