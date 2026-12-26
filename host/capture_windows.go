package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
)

var (
	capOnce sync.Once
	useGDI  bool
)

// DXGI desktop duplication (ddagrab) is fast; GDI grab is the fallback for
// remote desktop sessions and old drivers where DXGI is unavailable.
func captureArgs(o StreamOpts) []string {
	capOnce.Do(func() {
		cmd := exec.Command(ffmpegPath(), "-hide_banner", "-loglevel", "error", "-f", "lavfi",
			"-i", "ddagrab=output_idx=0:framerate=10,hwdownload,format=bgra", "-frames:v", "1", "-f", "null", "-")
		hideWindow(cmd)
		useGDI = cmd.Run() != nil
		log.Println("capture: gdi =", useGDI)
	})
	fps := strconv.Itoa(o.FPS)
	mouse := "1"
	if o.Region != nil {
		mouse = "0" // game mode: no PC cursor over the game
	}
	if useGDI {
		a := []string{"-f", "gdigrab", "-framerate", fps, "-draw_mouse", mouse}
		if r := o.Region; r != nil {
			a = append(a, "-offset_x", strconv.Itoa(r.X), "-offset_y", strconv.Itoa(r.Y), "-video_size", fmt.Sprintf("%dx%d", r.W, r.H))
		}
		return append(a, "-i", "desktop")
	}
	src := "ddagrab=output_idx=0:framerate=" + fps + ":draw_mouse=" + mouse
	if r := o.Region; r != nil {
		src += fmt.Sprintf(":offset_x=%d:offset_y=%d:video_size=%dx%d", r.X, r.Y, r.W, r.H)
	}
	return []string{"-f", "lavfi", "-i", src + ",hwdownload,format=bgra"}
}

func ffmpegPath() string {
	exe, _ := os.Executable()
	p := filepath.Join(filepath.Dir(exe), "ffmpeg.exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return "ffmpeg.exe"
}

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
