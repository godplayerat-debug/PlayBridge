//go:build !windows

package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeTouch struct {
	mu     sync.Mutex
	events []string
	closed bool
}

func (f *fakeTouch) Touch(a, id uint8, x, y uint16) {
	f.mu.Lock()
	f.events = append(f.events, "t", string(rune('0'+a)), string(rune('0'+id)))
	f.mu.Unlock()
}
func (f *fakeTouch) Key(k int) { f.mu.Lock(); f.events = append(f.events, "k"); f.mu.Unlock() }
func (f *fakeTouch) Close()    { f.mu.Lock(); f.closed = true; f.mu.Unlock() }

// Writes a control stream that the real scrcpy 5.2 ControlMessageReader (compiled from its
// source in CI) decodes; PB_CTL_OUT names the file.
func TestScrcpyControlBytes(t *testing.T) {
	a, b := net.Pipe()
	var got bytes.Buffer
	done := make(chan struct{})
	go func() { io.Copy(&got, b); close(done) }()
	ctl := newScrcpyCtl(a, 1280, 720, nil)
	ctl.Touch(0, 0, 0, 0)
	ctl.Touch(0, 1, 65535, 65535)
	ctl.Touch(2, 1, 32768, 16384)
	ctl.Touch(1, 1, 32768, 16384)
	ctl.Touch(1, 0, 0, 0)
	ctl.Key(4)
	a.Close()
	<-done
	if got.Len() != 5*32+2*14 {
		t.Fatalf("len %d", got.Len())
	}
	if f := os.Getenv("PB_CTL_OUT"); f != "" {
		os.WriteFile(f, got.Bytes(), 0o644)
	}
	p := got.Bytes()[32:64] // second pointer down at bottom-right
	if p[0] != 2 || p[1] != 0 || binary.BigEndian.Uint64(p[2:]) != 1 ||
		binary.BigEndian.Uint32(p[10:]) != 1279 || binary.BigEndian.Uint32(p[14:]) != 719 ||
		binary.BigEndian.Uint16(p[18:]) != 1280 || binary.BigEndian.Uint16(p[20:]) != 720 {
		t.Fatalf("bad touch bytes %x", p)
	}
}

func TestLandscapeSize(t *testing.T) {
	for _, c := range [][4]int{{2400, 1080, 1600, 720}, {1080, 2400, 1600, 720}, {1280, 720, 1280, 720}, {1600, 1200, 960, 720}} {
		if w, h := landscapeSize(c[0], c[1]); w != c[2] || h != c[3] {
			t.Errorf("%v -> %dx%d", c, w, h)
		}
	}
}

func TestGameModeEndToEnd(t *testing.T) {
	os.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ft := &fakeTouch{}
	var gotW, gotH int
	prepareGameFn = func(pw, ph int) (Rect, Toucher, error) {
		gotW, gotH = pw, ph
		return Rect{X: 10, Y: 20, W: 1600, H: 720}, ft, nil
	}
	defer func() { prepareGameFn = prepareGame }()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	srv := NewServer(loadStore())
	go srv.Serve(ln)
	c, _ := net.Dial("tcp", ln.Addr().String())
	defer c.Close()
	b, _ := json.Marshal(Hello{V: 1, Name: "Phone", Code: srv.store.Code(), W: 1600, H: 720, FPS: 30, Kbps: 4000, Mode: "game"})
	c.Write(append(b, '\n'))
	br := bufio.NewReader(c)
	line, _ := br.ReadBytes('\n')
	var r Reply
	json.Unmarshal(line, &r)
	if !r.OK || r.W != 1600 || r.H != 720 || gotW != 1600 {
		t.Fatalf("reply %+v phone %dx%d", r, gotW, gotH)
	}
	var video bytes.Buffer
	aus := 0
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c.SetReadDeadline(deadline)
		typ, p, err := readMsg(br)
		if err != nil {
			break
		}
		if typ == MsgVideo {
			video.Write(p)
			aus++
			if aus == 5 {
				touch := func(a, id byte) {
					ev := []byte{InTouch, a, id, 0x80, 0, 0x40, 0}
					writeMsg(c, MsgInput, ev)
				}
				touch(0, 0)
				touch(0, 1)
				touch(2, 1)
				touch(1, 1)
				touch(1, 0)
				writeMsg(c, MsgInput, []byte{InNav, 0, 4})
				writeMsg(c, MsgInput, []byte{InNav, 0, 99}) // not allowed: ignored
			}
		}
	}
	c.Close()
	time.Sleep(300 * time.Millisecond)
	ft.mu.Lock()
	ev := strings.Join(ft.events, "")
	closed := ft.closed
	ft.mu.Unlock()
	if ev != "t00t01t21t11t10k" {
		t.Fatalf("touch events %q", ev)
	}
	if !closed {
		t.Fatal("toucher not closed after session")
	}
	if aus < 20 {
		t.Fatalf("only %d frames", aus)
	}
	f := t.TempDir() + "/g.h264"
	os.WriteFile(f, video.Bytes(), 0o644)
	out, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=width,height", "-of", "csv=p=0", f).Output()
	if strings.TrimSpace(string(out)) != "1600,720" {
		t.Fatalf("game video size %q", out)
	}
}

func TestGameModeNeedsEngine(t *testing.T) {
	os.Setenv("XDG_CONFIG_HOME", t.TempDir())
	prepareGameFn = func(pw, ph int) (Rect, Toucher, error) { return Rect{}, nil, ErrNeedsEngine }
	defer func() { prepareGameFn = prepareGame }()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	srv := NewServer(loadStore())
	go srv.Serve(ln)
	c, _ := net.Dial("tcp", ln.Addr().String())
	defer c.Close()
	b, _ := json.Marshal(Hello{V: 1, Name: "Phone", Code: srv.store.Code(), W: 1600, H: 720, Mode: "game"})
	c.Write(append(b, '\n'))
	line, _ := bufio.NewReader(c).ReadBytes('\n')
	var r Reply
	json.Unmarshal(line, &r)
	if r.OK || r.Err != "needs_engine" || r.Token == "" {
		t.Fatalf("reply %+v", r)
	}
}
