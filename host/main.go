// PlayBridge host: streams this PC's screen to a phone over Wi-Fi and takes its touch/keyboard input.
package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	setDPIAware()
	background := len(os.Args) > 1 && os.Args[1] == "--background"
	ui := fmt.Sprintf("http://127.0.0.1:%d/", UIPort)

	uiLn, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", UIPort))
	if err != nil {
		// Another copy runs. Same version: just show its window. Older version: ask it to quit
		// and take over, so an update never leaves the old program serving the old window.
		if v := runningVersion(ui); v == AppVersion {
			if !background {
				openWindow(ui)
			}
			return
		}
		localClient.Post(ui+"api/quit", "text/plain", nil)
		for i := 0; i < 30 && err != nil; i++ {
			time.Sleep(200 * time.Millisecond)
			uiLn, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", UIPort))
		}
		if err != nil {
			showError("نسخه قبلی PlayBridge هنوز باز است. آن را از Task Manager ببندید و دوباره اجرا کنید.")
			return
		}
	}
	ensureFirewall()
	if err := ensureFFmpeg(); err != nil {
		showError(err.Error())
		return
	}
	if f, err := os.OpenFile(filepath.Join(dataDir(), "host.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
		log.SetOutput(f)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", TCPPort))
	if err != nil {
		log.Fatal(err)
	}
	srv := NewServer(loadStore())
	go pickEncoder()
	go discovery()
	go announce()
	go srv.Serve(ln)
	if !background {
		openWindow(ui)
	}
	log.Fatal(http.Serve(uiLn, uiHandler(srv)))
}

var AppVersion = "0.5.8"

func runningVersion(ui string) string {
	r, err := localClient.Get(ui + "api/version")
	if err != nil {
		return ""
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 64))
	return strings.TrimSpace(string(b))
}

// localClient talks to our own UI port; it must never go through a system proxy.
var localClient = &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
