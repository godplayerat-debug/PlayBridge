package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// Set at build time: sha256 of the real ffmpeg.exe.
var ffmpegSHA = ""

// ensureFFmpeg rebuilds ffmpeg.exe from the small download parts
// (ffmpeg-1.pbpart, ffmpeg-2.pbpart, ...) placed next to PlayBridge.exe.
func ensureFFmpeg() error {
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	target := filepath.Join(dir, "ffmpeg.exe")
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	var parts []string
	for i := 1; ; i++ {
		p := filepath.Join(dir, fmt.Sprintf("ffmpeg-%d.pbpart", i))
		if _, err := os.Stat(p); err != nil {
			break
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return fmt.Errorf("فایل‌های ffmpeg-1.pbpart تا ffmpeg-4.pbpart را کنار PlayBridge.exe بگذارید")
	}
	pr, pw := io.Pipe()
	go func() {
		for _, p := range parts {
			f, err := os.Open(p)
			if err != nil {
				pw.CloseWithError(err)
				return
			}
			_, err = io.Copy(pw, f)
			f.Close()
			if err != nil {
				pw.CloseWithError(err)
				return
			}
		}
		pw.Close()
	}()
	zr, err := gzip.NewReader(pr)
	if err != nil {
		return fmt.Errorf("بخش‌های ffmpeg ناقص است؛ دوباره دانلود کنید")
	}
	tmp := target + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), zr)
	out.Close()
	if err != nil || (ffmpegSHA != "" && hex.EncodeToString(h.Sum(nil)) != ffmpegSHA) {
		os.Remove(tmp)
		return fmt.Errorf("یکی از بخش‌های ffmpeg (%d بخش پیدا شد) ناقص یا جا افتاده است؛ همه را دوباره دانلود کنید", len(parts))
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	for _, p := range parts {
		os.Remove(p)
	}
	return nil
}

func showError(msg string) {
	u := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
	t, _ := syscall.UTF16PtrFromString(msg)
	c, _ := syscall.UTF16PtrFromString("PlayBridge")
	u.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x10)
}
