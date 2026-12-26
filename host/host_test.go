//go:build !windows

package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestSplitterGroupsAccessUnits(t *testing.T) {
	// SPS, PPS, IDR(first_mb=0), P(first_mb=0), P second slice (first_mb!=0), P(first_mb=0)
	stream := []byte{0, 0, 0, 1, 0x67, 1, 0, 0, 1, 0x68, 2, 0, 0, 1, 0x65, 0x88, 0, 0, 1, 0x41, 0x9a,
		0, 0, 1, 0x41, 0x40, 0, 0, 0, 1, 0x41, 0x9b, 7}
	var aus [][]byte
	var s AUSplitter
	for i := range stream { // byte by byte: must not depend on read boundaries
		s.Feed(stream[i:i+1], func(a []byte) { aus = append(aus, a) })
	}
	s.Flush(func(a []byte) { aus = append(aus, a) })
	if len(aus) != 3 {
		t.Fatalf("want 3 AUs, got %d: %x", len(aus), aus)
	}
	if !bytes.Contains(aus[0], []byte{0x67}) || !bytes.Contains(aus[0], []byte{0x65, 0x88}) {
		t.Fatalf("AU0 should hold SPS+PPS+IDR: %x", aus[0])
	}
	if bytes.Count(aus[1], []byte{0, 0, 0, 1}) != 2 {
		t.Fatalf("AU1 should hold two slices: %x", aus[1])
	}
}

func TestFitSize(t *testing.T) {
	cases := [][6]int{{1920, 1080, 2400, 1080, 1920, 1080}, {1920, 1080, 1280, 720, 1280, 720},
		{2560, 1440, 1600, 720, 1280, 720}, {1920, 1200, 1280, 720, 1152, 720}, {1920, 1080, 0, 0, 1280, 720}}
	for _, c := range cases {
		w, h := fitSize(c[0], c[1], c[2], c[3])
		if w != c[4] || h != c[5] {
			t.Errorf("fit %v -> %dx%d", c, w, h)
		}
	}
}

func TestAuthPairingAndTokens(t *testing.T) {
	os.Setenv("XDG_CONFIG_HOME", t.TempDir())
	st := loadStore()
	if _, ok, _ := st.Auth("", "0000x", "a"); ok {
		t.Fatal("bad code accepted")
	}
	code := st.Code()
	tok, ok, _ := st.Auth("", code, "phone")
	if !ok || tok == "" {
		t.Fatal("pair failed")
	}
	if _, ok, _ := st.Auth("", code, "x"); ok {
		t.Fatal("code reused")
	}
	if _, ok, _ := st.Auth(tok, "", ""); !ok {
		t.Fatal("token rejected")
	}
	if _, ok, why := st.Auth("nope", "", ""); ok || why != "unpaired" {
		t.Fatal("unknown token accepted")
	}
	for i := 0; i < 6; i++ {
		st.Auth("", "9999z", "")
	}
	if _, ok, why := st.Auth("", st.Code(), "p"); ok || why != "too many tries" {
		t.Fatal("rate limit missing", why)
	}
	st2 := loadStore() // persisted
	if _, ok, _ := st2.Auth(tok, "", ""); !ok {
		t.Fatal("token not persisted")
	}
}

// End to end: pair, receive real H.264 for ~3 s, decode it with ffmpeg, send input.
func TestEndToEnd(t *testing.T) {
	os.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	srv := NewServer(loadStore())
	go srv.Serve(ln)

	dial := func(h Hello) (net.Conn, *bufio.Reader, Reply) {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(h)
		c.Write(append(b, '\n'))
		br := bufio.NewReader(c)
		line, _ := br.ReadBytes('\n')
		var r Reply
		json.Unmarshal(line, &r)
		return c, br, r
	}
	c0, _, r0 := dial(Hello{V: 1, Name: "x", Code: "abcd"})
	c0.Close()
	if r0.OK {
		t.Fatal("wrong code accepted")
	}
	c, br, r := dial(Hello{V: 1, Name: "Pixel", Code: srv.store.Code(), W: 1280, H: 720, FPS: 30, Kbps: 4000})
	defer c.Close()
	if !r.OK || r.Token == "" || r.W != 1280 || r.H != 720 {
		t.Fatalf("reply %+v", r)
	}
	var video bytes.Buffer
	aus, pings := 0, 0
	deadline := time.Now().Add(4 * time.Second)
	sentInput := false
	for time.Now().Before(deadline) {
		c.SetReadDeadline(deadline)
		typ, p, err := readMsg(br)
		if err != nil {
			break
		}
		switch typ {
		case MsgVideo:
			if !bytes.HasPrefix(p, []byte{0, 0, 0, 1}) {
				t.Fatal("AU not Annex-B")
			}
			video.Write(p)
			aus++
		case MsgPing:
			pings++
			writeMsg(c, MsgPong, p)
		}
		if aus == 10 && !sentInput {
			sentInput = true
			ev := make([]byte, 7)
			ev[0], ev[1], ev[2] = InButton, 0, 1
			binary.BigEndian.PutUint16(ev[3:], 32768)
			binary.BigEndian.PutUint16(ev[5:], 16384)
			writeMsg(c, MsgInput, ev)
			writeMsg(c, MsgInput, append([]byte{InText}, []byte("سلام")...))
			writeMsg(c, MsgInput, []byte{InKey, 0, 0x0D, 1})
		}
	}
	if aus < 60 {
		t.Fatalf("only %d frames in 4 s", aus)
	}
	if pings < 2 {
		t.Fatalf("pings %d", pings)
	}
	f := t.TempDir() + "/v.h264"
	os.WriteFile(f, video.Bytes(), 0o644)
	out, err := exec.Command("ffprobe", "-v", "error", "-count_frames", "-select_streams", "v:0",
		"-show_entries", "stream=width,height,nb_read_frames", "-of", "csv=p=0", f).CombinedOutput()
	if err != nil || !strings.HasPrefix(string(out), "1280,720,") {
		t.Fatalf("decode: %v %s", err, out)
	}
	t.Logf("AUs=%d decoded=%s pings=%d", aus, strings.TrimSpace(string(out)), pings)
	time.Sleep(200 * time.Millisecond)
	ev := strings.Join(testInjector.Events, "|")
	for _, want := range []string{"abs 32768 16384", "btn 0 true", "text سلام", "key 13 true"} {
		if !strings.Contains(ev, want) {
			t.Fatalf("input %q missing in %s", want, ev)
		}
	}
	if st := srv.status.Load().(Status); st.Device != "Pixel" || st.FPS < 20 {
		t.Fatalf("status %+v", st)
	}
	// a second viewer replaces the first
	c2, br2, r2 := dial(Hello{V: 1, Name: "Tab", Token: r.Token, W: 640, H: 360, FPS: 30, Kbps: 2000})
	defer c2.Close()
	if !r2.OK || r2.W != 640 {
		t.Fatalf("token login %+v", r2)
	}
	c2.SetReadDeadline(time.Now().Add(5 * time.Second))
	if typ, _, err := readMsg(br2); err != nil || (typ != MsgVideo && typ != MsgPing) {
		t.Fatal("second session no data", err)
	}
}
