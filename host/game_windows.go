package main

import (
	"bufio"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

//go:embed assets/scrcpy-server
var scrcpyServerJar []byte

const ldInstallerURL = "https://setup.ldrescdn.com/download/LDPlayer9.exe?n=LDPlayer9_ens_1001_ld.exe"

var (
	gUser32          = syscall.NewLazyDLL("user32.dll")
	pShowWindow      = gUser32.NewProc("ShowWindow")
	pSetWindowPos    = gUser32.NewProc("SetWindowPos")
	pSetForeground   = gUser32.NewProc("SetForegroundWindow")
	pGetWindowRect   = gUser32.NewProc("GetWindowRect")
	pGetSystemMetric = gUser32.NewProc("GetSystemMetrics")
	pIsWindow        = gUser32.NewProc("IsWindow")
	pSetDpiCtx       = gUser32.NewProc("SetProcessDpiAwarenessContext")
)

// setDPIAware makes window rectangles and capture use the same (physical) pixels.
func setDPIAware() {
	if pSetDpiCtx.Find() == nil {
		pSetDpiCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	}
}

// ---- finding LDPlayer -------------------------------------------------------------------

func ldConsoleIn(dir string) string {
	for _, n := range []string{"ldconsole.exe", "dnconsole.exe"} {
		p := filepath.Join(dir, n)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func findLD() (dir, console string) {
	var cands []string
	for _, root := range []string{`HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
		`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall`} {
		cmd := exec.Command("reg", "query", root, "/s", "/f", "LDPlayer")
		hideWindow(cmd)
		out, _ := cmd.Output()
		for _, l := range strings.Split(string(out), "\n") {
			l = strings.TrimSpace(l)
			for _, key := range []string{"InstallLocation", "DisplayIcon", "UninstallString"} {
				if strings.HasPrefix(l, key) {
					if i := strings.Index(l, "REG_SZ"); i > 0 {
						v := strings.Trim(strings.TrimSpace(l[i+6:]), `"`)
						if strings.HasSuffix(strings.ToLower(v), ".exe") || strings.Contains(v, ".exe,") {
							v = filepath.Dir(strings.SplitN(v, ",", 2)[0])
						}
						cands = append(cands, v)
					}
				}
			}
		}
	}
	for _, d := range "CDEFGH" {
		for _, sub := range []string{`LDPlayer\LDPlayer9`, `Program Files\LDPlayer\LDPlayer9`, `LDPlayer9`, `leidian\LDPlayer9`} {
			cands = append(cands, string(d)+`:\`+sub)
		}
	}
	for _, c := range cands {
		if strings.Contains(strings.ToLower(c), "ldplayer9") || strings.Contains(strings.ToLower(c), "ldplayer") {
			if con := ldConsoleIn(c); con != "" {
				return c, con
			}
		}
	}
	return "", ""
}

func ldRun(console string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, console, args...)
	hideWindow(cmd)
	out, err := cmd.Output()
	return string(out), err
}

type ldInst struct {
	top, bind uintptr
	running   bool
	w, h, dpi int
}

// list2: index,title,top hwnd,bind hwnd,running,pid,vbox pid,width,height,dpi
func ldInfo(console string) (ldInst, error) {
	out, err := ldRun(console, "list2")
	if err != nil {
		return ldInst{}, err
	}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(l), ",")
		if len(f) >= 10 && f[0] == "0" {
			n := func(i int) int { v, _ := strconv.Atoi(strings.TrimSpace(f[i])); return v }
			return ldInst{top: uintptr(n(2)), bind: uintptr(n(3)), running: n(4) == 1, w: n(7), h: n(8), dpi: n(9)}, nil
		}
	}
	return ldInst{}, errors.New("no instance 0")
}

// ---- preparing a game session -----------------------------------------------------------

var gameMu sync.Mutex
var gameStatus = "" // shown on the PC window

func setGameStatus(s string) { gameMu.Lock(); gameStatus = s; gameMu.Unlock(); log.Println("game:", s) }

func prepareGame(pw, ph int) (Rect, Toucher, error) {
	dir, con := findLD()
	if con == "" {
		return Rect{}, nil, ErrNeedsEngine
	}
	ww, wh := landscapeSize(pw, ph)
	info, err := ldInfo(con)
	if err != nil {
		ldRun(con, "add") // fresh install without an instance
		if info, err = ldInfo(con); err != nil {
			return Rect{}, nil, fmt.Errorf("موتور بازی پاسخ نداد: %v", err)
		}
	}
	// LDPlayer keeps ADB closed by default; open "local connection" (needs a restart of the engine)
	adbOff := !ldAdbOn(dir)
	// match the phone's screen shape (needs a restart of the engine)
	if info.w != ww || info.h != wh || adbOff {
		setGameStatus("تنظیم صفحه موتور بازی برای گوشی…")
		if info.running {
			ldRun(con, "quit", "--index", "0")
			waitFor(30*time.Second, func() bool { i, _ := ldInfo(con); return !i.running })
		}
		if adbOff {
			ensureLDAdb(dir) // written while the engine is off, so it is not overwritten
		}
		ldRun(con, "modify", "--index", "0", "--resolution", fmt.Sprintf("%d,%d,240", ww, wh), "--autorotate", "0")
		info.running = false
	}
	if !info.running {
		setGameStatus("روشن کردن موتور بازی…")
		ldRun(con, "launch", "--index", "0")
		if !waitFor(120*time.Second, func() bool { i, _ := ldInfo(con); return i.running && i.bind != 0 }) {
			return Rect{}, nil, errors.New("موتور بازی روشن نشد")
		}
	}
	adb := filepath.Join(dir, "adb.exe")
	serial := "emulator-5554"
	run := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, adb, append([]string{"-s", serial}, args...)...)
		hideWindow(cmd)
		out, _ := cmd.CombinedOutput()
		return strings.TrimSpace(string(out))
	}
	setGameStatus("منتظر بالا آمدن اندروید…")
	if !waitFor(240*time.Second, func() bool {
		c := exec.Command(adb, "connect", "127.0.0.1:5555")
		hideWindow(c)
		c.Run()
		for _, sr := range []string{"emulator-5554", "127.0.0.1:5555"} {
			serial = sr
			if run("shell", "getprop", "sys.boot_completed") == "1" {
				return true
			}
		}
		return false
	}) {
		return Rect{}, nil, errors.New("اندروید موتور بازی بالا نیامد")
	}

	// bring the engine window up, top-left, so its screen is fully visible for capture
	info, _ = ldInfo(con)
	pShowWindow.Call(info.top, 9)                              // SW_RESTORE
	pSetWindowPos.Call(info.top, 0, 0, 0, 0, 0, 0x0001|0x0040) // SWP_NOSIZE|SWP_SHOWWINDOW
	pSetForeground.Call(info.top)
	time.Sleep(600 * time.Millisecond)
	var r [4]int32
	pGetWindowRect.Call(info.bind, uintptr(unsafe.Pointer(&r[0])))
	sw, _, _ := pGetSystemMetric.Call(0)
	sh, _, _ := pGetSystemMetric.Call(1)
	x0, y0 := max(int(r[0]), 0), max(int(r[1]), 0)
	x1, y1 := min(int(r[2]), int(sw)), min(int(r[3]), int(sh))
	rect := Rect{X: x0, Y: y0, W: (x1 - x0) &^ 1, H: (y1 - y0) &^ 1}
	if rect.W < 64 || rect.H < 64 {
		return Rect{}, nil, errors.New("پنجره موتور بازی پیدا نشد")
	}

	// Android display size in its current orientation
	aw, ah := androidSize(run("shell", "wm", "size"), ww, wh, rect.W > rect.H)

	setGameStatus("وصل کردن لمس…")
	ctl, err := startScrcpy(adb, serial, aw, ah)
	if err != nil {
		return Rect{}, nil, fmt.Errorf("کنترل لمسی وصل نشد: %v", err)
	}
	setGameStatus("در حال بازی")
	log.Printf("game: window %+v android %dx%d", rect, aw, ah)
	landscape := rect.W > rect.H
	redial := func() (*scrcpyCtl, error) {
		// LDPlayer restarted the adb server (or Android): get the device back fast
		if !waitFor(240*time.Second, func() bool {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			c := exec.CommandContext(ctx, adb, "connect", "127.0.0.1:5555")
			hideWindow(c)
			c.Run()
			cancel()
			for _, sr := range []string{"127.0.0.1:5555", "emulator-5554"} {
				serial = sr
				if run("shell", "getprop", "sys.boot_completed") == "1" {
					return true
				}
			}
			return false
		}) {
			return nil, errors.New("android not back")
		}
		w, h := androidSize(run("shell", "wm", "size"), ww, wh, landscape)
		return startScrcpy(adb, serial, w, h)
	}
	for id := 0; id < 10; id++ { // start clean: no finger left pressed from an earlier session
		ctl.Touch(1, uint8(id), 0, 0)
	}
	lt := newLiveToucher(ctl, redial)
	lt.diag = func() {
		c := exec.Command(adb, "devices")
		hideWindow(c)
		out, _ := c.CombinedOutput()
		log.Printf("game: adb devices: %q", strings.TrimSpace(string(out)))
		log.Printf("game: on device: %q", run("shell", "ps -A | grep -i -E 'app_process|scrcpy' ; getprop sys.boot_completed"))
	}
	return rect, lt, nil
}

// ensureLDAdb sets "basicSettings.adbDebug": 1 in instance 0's config; true when it changed.
func ldAdbOn(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "vms", "config", "leidian0.config"))
	if err != nil {
		return true // unknown layout: do not force restarts
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return true
	}
	v, _ := m["basicSettings.adbDebug"].(float64)
	return v == 1
}

func ensureLDAdb(dir string) bool {
	p := filepath.Join(dir, "vms", "config", "leidian0.config")
	b, err := os.ReadFile(p)
	if err != nil {
		log.Println("game: config:", err)
		return false
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	if v, ok := m["basicSettings.adbDebug"].(float64); ok && v == 1 {
		return false
	}
	m["basicSettings.adbDebug"] = 1
	out, _ := json.MarshalIndent(m, "", "    ")
	if err := os.WriteFile(p, out, 0o644); err != nil {
		log.Println("game: config write:", err)
		return false
	}
	log.Println("game: ADB debugging switched on")
	return true
}

// androidSize reads "wm size" and turns it to the orientation of the picture.
func androidSize(sz string, dw, dh int, landscape bool) (int, int) {
	aw, ah := dw, dh
	for _, l := range strings.Split(sz, "\n") {
		if i := strings.LastIndex(l, ":"); i > 0 {
			var a, b int
			if n, _ := fmt.Sscanf(strings.TrimSpace(l[i+1:]), "%dx%d", &a, &b); n == 2 {
				aw, ah = a, b // "Override size" comes after "Physical size" and wins
			}
		}
	}
	if (aw > ah) != landscape {
		aw, ah = ah, aw
	}
	return aw, ah
}

func waitFor(d time.Duration, f func() bool) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if f() {
			return true
		}
		time.Sleep(time.Second)
	}
	return false
}

func startScrcpy(adb, serial string, w, h int) (*scrcpyCtl, error) {
	jar := filepath.Join(os.TempDir(), "playbridge-scrcpy.jar")
	if err := os.WriteFile(jar, scrcpyServerJar, 0o644); err != nil {
		return nil, err
	}
	a := func(args ...string) (string, error) {
		cmd := exec.Command(adb, append([]string{"-s", serial}, args...)...)
		hideWindow(cmd)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	if out, err := a("push", jar, "/data/local/tmp/playbridge-scrcpy.jar"); err != nil {
		return nil, fmt.Errorf("push: %s", out)
	}
	var rb [4]byte
	rand.Read(rb[:])
	scid := fmt.Sprintf("%08x", binary.BigEndian.Uint32(rb[:])&0x7fffffff)
	portS, err := a("forward", "tcp:0", "localabstract:scrcpy_"+scid)
	if err != nil {
		return nil, fmt.Errorf("forward: %s", portS)
	}
	port := strings.TrimSpace(portS)
	srv := exec.Command(adb, "-s", serial, "shell",
		"CLASSPATH=/data/local/tmp/playbridge-scrcpy.jar", "app_process", "/", "com.genymobile.scrcpy.Server", scrcpyVersion,
		"scid="+scid, "log_level=info", "tunnel_forward=true", "video=false", "audio=false", "control=true",
		"cleanup=true", "send_device_meta=false", "send_dummy_byte=true", "clipboard_autosync=false")
	hideWindow(srv)
	srv.Stdout = logWriter{"scrcpy"}
	srv.Stderr = logWriter{"scrcpy"}
	if err := srv.Start(); err != nil {
		return nil, err
	}
	stop := func() {
		srv.Process.Kill()
		a("forward", "--remove", "tcp:"+port)
	}
	for i := 0; i < 30; i++ {
		time.Sleep(300 * time.Millisecond)
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 2*time.Second)
		if err != nil {
			continue
		}
		// with adb forward the dial always succeeds; the server's dummy byte proves it is there
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		var one [1]byte
		if _, err := io.ReadFull(c, one[:]); err != nil {
			c.Close()
			continue
		}
		c.SetReadDeadline(time.Time{})
		if tc, ok := c.(*net.TCPConn); ok {
			tc.SetNoDelay(true)
		}
		return newScrcpyCtl(c, w, h, stop), nil
	}
	stop()
	return nil, errors.New("scrcpy-server did not answer")
}

// ---- installing the engine --------------------------------------------------------------

type engineInfo struct {
	Installed  bool   `json:"installed"`
	Installing bool   `json:"installing"`
	Msg        string `json:"msg"`
}

var eng struct {
	sync.Mutex
	installing bool
	msg        string
}

func engineState() engineInfo {
	_, con := findLD()
	eng.Lock()
	defer eng.Unlock()
	gameMu.Lock()
	gs := gameStatus
	gameMu.Unlock()
	if con != "" {
		eng.installing = false
		m := "موتور بازی اندروید آماده است"
		if gs != "" {
			m = gs
		}
		return engineInfo{Installed: true, Msg: m}
	}
	return engineInfo{Installing: eng.installing, Msg: eng.msg}
}

// installEngine downloads the official LDPlayer 9 installer and opens it.
func installEngine() {
	eng.Lock()
	if eng.installing {
		eng.Unlock()
		return
	}
	eng.installing = true
	eng.msg = "در حال دانلود موتور بازی…"
	eng.Unlock()
	go func() {
		setMsg := func(m string) { eng.Lock(); eng.msg = m; eng.Unlock() }
		fail := func(m string) { eng.Lock(); eng.installing = false; eng.msg = m; eng.Unlock() }
		dst := filepath.Join(dataDir(), "LDPlayer9-setup.exe")
		if st, err := os.Stat(dst); err == nil && st.Size() > 20<<20 {
			goto run
		}
		{
			resp, err := http.Get(ldInstallerURL)
			if err != nil || resp.StatusCode != 200 {
				fail("دانلود نشد؛ اینترنت یا VPN را بررسی کنید و دوباره بزنید")
				return
			}
			defer resp.Body.Close()
			f, err := os.Create(dst)
			if err != nil {
				fail(err.Error())
				return
			}
			total := resp.ContentLength
			var done int64
			br := bufio.NewReaderSize(resp.Body, 1<<20)
			buf := make([]byte, 1<<20)
			for {
				n, err := br.Read(buf)
				if n > 0 {
					f.Write(buf[:n])
					done += int64(n)
					if total > 0 {
						setMsg(fmt.Sprintf("در حال دانلود موتور بازی… %d%%", done*100/total))
					}
				}
				if err == io.EOF {
					break
				}
				if err != nil {
					f.Close()
					fail("دانلود قطع شد؛ دوباره بزنید")
					return
				}
			}
			f.Close()
		}
	run:
		setMsg("نصب‌کننده باز شد؛ «نصب» را بزنید. بعد از نصب اینجا خودکار آماده می‌شود.")
		// the installer needs administrator rights: ShellExecute "runas" shows Windows' own prompt
		verb, _ := syscall.UTF16PtrFromString("runas")
		file, _ := syscall.UTF16PtrFromString(dst)
		r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0,
			uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, 1)
		if r <= 32 {
			fail("اجازه نصب داده نشد؛ دوباره بزنید و در پنجره ویندوز Yes را انتخاب کنید")
			return
		}
		for i := 0; i < 600; i++ { // up to 10 minutes for the install to finish
			if _, c := findLD(); c != "" {
				eng.Lock()
				eng.installing = false
				eng.Unlock()
				return
			}
			time.Sleep(time.Second)
		}
		fail("نصب تمام نشد؛ دوباره امتحان کنید")
	}()
}
