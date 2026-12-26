package main

import (
	"net"
	"testing"
	"time"
)

func TestLiveToucherReconnects(t *testing.T) {
	a, b := net.Pipe()
	first := newScrcpyCtl(a, 100, 50, nil)
	got := make(chan []byte, 1)
	c2, d2 := net.Pipe()
	go func() { buf := make([]byte, 32); n, _ := d2.Read(buf); got <- buf[:n] }()
	lt := newLiveToucher(first, func() (*scrcpyCtl, error) { return newScrcpyCtl(c2, 100, 50, nil), nil })
	b.Close() // Android went away
	time.Sleep(200 * time.Millisecond)
	lt.Touch(0, 1, 65535, 0)
	select {
	case p := <-got:
		if len(p) != 32 || p[0] != ctlInjectTouchEvent {
			t.Fatalf("bad %v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("touch did not reach the new channel")
	}
	lt.Close()
}
