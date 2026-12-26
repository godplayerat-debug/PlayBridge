package main

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"log"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// PC-made Wi-Fi (Wi-Fi Direct "legacy" access point). Most adapters keep their normal
// Wi-Fi/internet connection while this runs. It lives in a hidden powershell.exe
// (WinRT is only reachable from Windows PowerShell 5.1).
const apScript = `
$ErrorActionPreference='Stop'
try {
 Add-Type -AssemblyName System.Runtime.WindowsRuntime
 [void][Windows.Devices.WiFiDirect.WiFiDirectAdvertisementPublisher,Windows.Devices.WiFiDirect,ContentType=WindowsRuntime]
 [void][Windows.Security.Credentials.PasswordCredential,Windows.Security.Credentials,ContentType=WindowsRuntime]
 $p = New-Object Windows.Devices.WiFiDirect.WiFiDirectAdvertisementPublisher
 $p.Advertisement.IsAutonomousGroupOwnerEnabled = $true
 $p.Advertisement.LegacySettings.IsEnabled = $true
 $p.Advertisement.LegacySettings.Ssid = $env:PB_SSID
 $c = New-Object Windows.Security.Credentials.PasswordCredential
 $c.Password = $env:PB_PASS
 $p.Advertisement.LegacySettings.Passphrase = $c
 $p.Start()
 $last = ''
 while ($true) {
  $s = [string]$p.Status
  if ($s -ne $last) { [Console]::Out.WriteLine("STATUS " + $s); [Console]::Out.Flush(); $last = $s }
  if ($s -eq 'Aborted') { break }
  Start-Sleep -Milliseconds 700
 }
} catch { [Console]::Out.WriteLine("ERROR " + $_.Exception.Message); [Console]::Out.Flush() }
`

var ap struct {
	sync.Mutex
	cmd        *exec.Cmd
	status     string
	ssid, pass string
}

func apCreds() (string, string) {
	f := filepath.Join(dataDir(), "ap.txt")
	if b, err := os.ReadFile(f); err == nil {
		if p := strings.SplitN(strings.TrimSpace(string(b)), "\n", 2); len(p) == 2 {
			return p[0], p[1]
		}
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(9000))
	const abc = "abcdefghijkmnpqrstuvwxyz23456789"
	pw := make([]byte, 10)
	for i := range pw {
		k, _ := rand.Int(rand.Reader, big.NewInt(int64(len(abc))))
		pw[i] = abc[k.Int64()]
	}
	ssid, pass := fmt.Sprintf("PlayBridge-%d", 1000+n.Int64()), string(pw)
	os.WriteFile(f, []byte(ssid+"\n"+pass), 0o600)
	return ssid, pass
}

func encodePS(s string) string {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[i*2:], c)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func apStart() {
	ap.Lock()
	defer ap.Unlock()
	if ap.cmd != nil {
		return
	}
	ap.ssid, ap.pass = apCreds()
	ap.status = "در حال روشن شدن…"
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`),
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodePS(apScript))
	cmd.Env = append(os.Environ(), "PB_SSID="+ap.ssid, "PB_PASS="+ap.pass)
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		ap.status = "روشن نشد: " + err.Error()
		return
	}
	ap.cmd = cmd
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			line := sc.Text()
			log.Println("ap:", line)
			ap.Lock()
			switch {
			case line == "STATUS Started":
				ap.status = "روشن است"
			case strings.HasPrefix(line, "STATUS Aborted"):
				ap.status = "کارت وای‌فای این کامپیوتر این حالت را پشتیبانی نمی‌کند؛ از هات‌اسپات گوشی استفاده کنید"
			case strings.HasPrefix(line, "ERROR"):
				ap.status = "روشن نشد: " + strings.TrimPrefix(line, "ERROR ")
			}
			ap.Unlock()
		}
		cmd.Wait()
		ap.Lock()
		if ap.cmd == cmd {
			ap.cmd = nil
			if ap.status == "روشن است" || ap.status == "در حال روشن شدن…" {
				ap.status = "خاموش"
			}
		}
		ap.Unlock()
	}()
}

func apStop() {
	ap.Lock()
	defer ap.Unlock()
	if ap.cmd != nil && ap.cmd.Process != nil {
		ap.cmd.Process.Kill()
	}
	ap.cmd = nil
	ap.status = "خاموش"
}

func apState() map[string]any {
	ap.Lock()
	defer ap.Unlock()
	return map[string]any{"on": ap.cmd != nil, "status": ap.status, "ssid": ap.ssid, "pass": ap.pass}
}

// ensureFirewall asks once (UAC) to let PlayBridge accept connections on every network
// type: a phone hotspot or our own Wi-Fi is usually classed "Public", where Windows
// blocks incoming connections by default.
func ensureFirewall() {
	// re-run whenever the exe moves (a new version in a new folder was blocked before)
	exe, _ := os.Executable()
	flag := filepath.Join(dataDir(), "firewall.ok")
	if b, err := os.ReadFile(flag); err == nil && string(b) == "2|"+exe {
		return
	}
	// one elevated prompt: allow this program, plus the two ports themselves for any future copy
	cmd := fmt.Sprintf(`/c netsh advfirewall firewall delete rule name="PlayBridge" & `+
		`netsh advfirewall firewall add rule name="PlayBridge" dir=in action=allow program="%s" enable=yes profile=any & `+
		`netsh advfirewall firewall add rule name="PlayBridge" dir=in action=allow protocol=TCP localport=47800 enable=yes profile=any & `+
		`netsh advfirewall firewall add rule name="PlayBridge" dir=in action=allow protocol=UDP localport=47801 enable=yes profile=any`, exe)
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString("cmd.exe")
	params, _ := syscall.UTF16PtrFromString(cmd)
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0,
		uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(params)), 0, 0)
	if r > 32 { // user accepted the prompt
		os.WriteFile(flag, []byte("2|"+exe), 0o600)
	}
}
