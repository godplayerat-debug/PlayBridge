package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func autostartOn() bool {
	cmd := exec.Command("reg", "query", runKey, "/v", "PlayBridge")
	hideWindow(cmd)
	return cmd.Run() == nil
}

func setAutostart(on bool) {
	exe, _ := os.Executable()
	var cmd *exec.Cmd
	if on {
		cmd = exec.Command("reg", "add", runKey, "/v", "PlayBridge", "/t", "REG_SZ", "/d", `"`+exe+`" --background`, "/f")
	} else {
		cmd = exec.Command("reg", "delete", runKey, "/v", "PlayBridge", "/f")
	}
	hideWindow(cmd)
	cmd.Run()
}

// openWindow shows the UI as its own app window (Edge/Chrome app mode), else the default browser.
func openWindow(url string) {
	for _, b := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Google\Chrome\Application\chrome.exe`),
		filepath.Join(os.Getenv("LocalAppData"), `Google\Chrome\Application\chrome.exe`),
	} {
		if _, err := os.Stat(b); err == nil {
			if exec.Command(b, "--app="+url, "--user-data-dir="+filepath.Join(dataDir(), "ui"), "--window-size=460,720").Start() == nil {
				return
			}
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// 1 ms timer resolution: capture pacing and network sends wake on time (less jitter)
func init() { syscall.NewLazyDLL("winmm.dll").NewProc("timeBeginPeriod").Call(1) }
