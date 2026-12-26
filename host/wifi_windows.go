package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// joinWifi connects this PC to the phone's hotspot with netsh (no admin needed for a user profile).
func joinWifi(ssid, pass string) error {
	if ssid == "" || len(pass) < 8 {
		return errors.New("نام شبکه و رمز (حداقل ۸ حرف) را وارد کنید")
	}
	var esc strings.Builder
	xml.EscapeText(&esc, []byte(ssid))
	var pesc strings.Builder
	xml.EscapeText(&pesc, []byte(pass))
	profile := fmt.Sprintf(`<?xml version="1.0"?>
<WLANProfile xmlns="http://www.microsoft.com/networking/WLAN/profile/v1">
<name>%[1]s</name><SSIDConfig><SSID><name>%[1]s</name></SSID></SSIDConfig>
<connectionType>ESS</connectionType><connectionMode>manual</connectionMode>
<MSM><security><authEncryption><authentication>WPA2PSK</authentication><encryption>AES</encryption><useOneX>false</useOneX></authEncryption>
<sharedKey><keyType>passPhrase</keyType><protected>false</protected><keyMaterial>%[2]s</keyMaterial></sharedKey></security></MSM>
</WLANProfile>`, esc.String(), pesc.String())
	f := filepath.Join(os.TempDir(), "playbridge-wifi.xml")
	if err := os.WriteFile(f, []byte(profile), 0o600); err != nil {
		return err
	}
	defer os.Remove(f)
	run := func(args ...string) (string, error) {
		c := exec.Command("netsh", args...)
		hideWindow(c)
		out, err := c.CombinedOutput()
		return string(out), err
	}
	if out, err := run("wlan", "add", "profile", "filename="+f, "user=current"); err != nil {
		return fmt.Errorf("کارت وای‌فای پیدا نشد یا خاموش است (%s)", strings.TrimSpace(out))
	}
	if out, err := run("wlan", "connect", "name="+ssid, "ssid="+ssid); err != nil {
		return fmt.Errorf("اتصال نشد: %s", strings.TrimSpace(out))
	}
	for i := 0; i < 15; i++ { // wait for an address on the new network
		time.Sleep(time.Second)
		out, _ := run("wlan", "show", "interfaces")
		if strings.Contains(out, ssid) && (strings.Contains(out, "connected") || strings.Contains(out, "متصل")) {
			return nil
		}
	}
	return errors.New("به شبکه گوشی وصل نشد؛ رمز را بررسی کنید")
}
