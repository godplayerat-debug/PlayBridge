//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strconv"
)

// Test source on non-Windows so the whole pipeline can be exercised in CI.
func captureArgs(o StreamOpts) []string {
	if os.Getenv("PB_X11") != "" {
		return []string{"-f", "x11grab", "-framerate", strconv.Itoa(o.FPS), "-i", os.Getenv("PB_X11")}
	}
	size := "1920x1080"
	if r := o.Region; r != nil {
		size = strconv.Itoa(r.W) + "x" + strconv.Itoa(r.H)
	}
	return []string{"-re", "-f", "lavfi", "-i", "testsrc2=s=" + size + ":r=" + strconv.Itoa(o.FPS)}
}

func ffmpegPath() string       { return "ffmpeg" }
func hideWindow(cmd *exec.Cmd) {}
