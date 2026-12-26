package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type Hello struct {
	V     int    `json:"v"`
	Name  string `json:"name"`
	Token string `json:"token"`
	Code  string `json:"code"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	FPS   int    `json:"fps"`
	Kbps  int    `json:"kbps"`
	Mode  string `json:"mode"` // "game" (Android game) or "" (control the PC)
}

type Reply struct {
	OK    bool   `json:"ok"`
	Err   string `json:"err,omitempty"`
	Token string `json:"token,omitempty"`
	W     int    `json:"w,omitempty"`
	H     int    `json:"h,omitempty"`
	Enc   string `json:"enc,omitempty"`
}

// Status is what the PC window shows.
type Status struct {
	Device  string  `json:"device"`
	Encoder string  `json:"encoder"`
	Res     string  `json:"res"`
	FPS     float64 `json:"fps"`
	RTT     int64   `json:"rtt_ms"`
	Kbps    int     `json:"kbps"`
}

type Server struct {
	store  *Store
	inj    Injector
	mu     sync.Mutex
	cur    *session
	status atomic.Value // Status
}

func NewServer(st *Store) *Server {
	s := &Server{store: st, inj: newInjector()}
	s.status.Store(Status{})
	return s
}

func (s *Server) Serve(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go s.handle(c)
	}
}

func writeMsg(w io.Writer, t byte, p []byte) error {
	h := [5]byte{t}
	binary.BigEndian.PutUint32(h[1:], uint32(len(p)))
	if _, err := w.Write(h[:]); err != nil {
		return err
	}
	_, err := w.Write(p)
	return err
}

func readMsg(r io.Reader) (byte, []byte, error) {
	var h [5]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > 64*1024 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	p := make([]byte, n)
	_, err := io.ReadFull(r, p)
	return h[0], p, err
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// fitSize scales the host screen into the client's requested box, keeping aspect, even sizes.
func fitSize(sw, sh, cw, ch int) (int, int) {
	if cw <= 0 || ch <= 0 {
		cw, ch = 1280, 720
	}
	if cw > sw {
		cw = sw
	}
	if ch > sh {
		ch = sh
	}
	w, h := cw, cw*sh/sw
	if h > ch {
		h, w = ch, ch*sw/sh
	}
	return w &^ 1, h &^ 1
}

type session struct {
	conn   net.Conn
	cancel context.CancelFunc
}

func (s *Server) handle(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
		tc.SetWriteBuffer(128 << 10) // a big send queue is hidden delay; better drop and catch up
	}
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	br := bufio.NewReaderSize(c, 4096)
	line, err := br.ReadSlice('\n')
	if err != nil {
		c.Close()
		return
	}
	var h Hello
	if json.Unmarshal(line, &h) != nil || h.V != Protocol {
		json.NewEncoder(c).Encode(Reply{Err: "version"})
		c.Close()
		return
	}
	tok, ok, why := s.store.Auth(h.Token, h.Code, h.Name)
	if !ok {
		json.NewEncoder(c).Encode(Reply{Err: why})
		c.Close()
		return
	}
	c.SetReadDeadline(time.Time{})

	sw, sh := screenSize()
	o := StreamOpts{FPS: clamp(h.FPS, 15, 120), Kbps: clamp(h.Kbps, 1000, 50000)}
	var touch Toucher
	if h.Mode == "game" {
		// the engine can take a minute to boot; keep the phone's connection alive meanwhile
		c.SetDeadline(time.Now().Add(5 * time.Minute))
		r, t, err := prepareGameFn(h.W, h.H)
		c.SetDeadline(time.Time{})
		if err != nil {
			msg := err.Error()
			if err == ErrNeedsEngine {
				msg = "needs_engine"
			}
			json.NewEncoder(c).Encode(Reply{Err: msg, Token: tok})
			c.Close()
			return
		}
		touch = t
		defer t.Close()
		o.Region = &r
		sw, sh = r.W, r.H
	}
	o.W, o.H = fitSize(sw, sh, h.W, h.H)
	if err := json.NewEncoder(c).Encode(Reply{OK: true, Token: tok, W: o.W, H: o.H, Enc: pickEncoder()}); err != nil {
		c.Close()
		return
	}

	// one viewer at a time: a new connection replaces the old one
	ctx, cancel := context.WithCancel(context.Background())
	me := &session{conn: c, cancel: cancel}
	s.mu.Lock()
	if s.cur != nil {
		s.cur.cancel()
		s.cur.conn.Close()
	}
	s.cur = me
	s.mu.Unlock()
	log.Printf("session %s %dx%d@%d %dkbps", h.Name, o.W, o.H, o.FPS, o.Kbps)
	defer func() {
		cancel()
		c.Close()
		s.mu.Lock()
		if s.cur == me {
			s.cur = nil
			s.status.Store(Status{})
		}
		s.mu.Unlock()
	}()

	var wmu sync.Mutex
	send := func(t byte, p []byte) error {
		wmu.Lock()
		defer wmu.Unlock()
		c.SetWriteDeadline(time.Now().Add(3 * time.Second))
		return writeMsg(c, t, p)
	}

	restart := make(chan struct{}, 1)
	var frames int64
	var rtt int64
	go s.videoLoop(ctx, o, send, restart, &frames)

	// pings + status
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		var last int64
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				b := make([]byte, 8)
				binary.BigEndian.PutUint64(b, uint64(time.Now().UnixNano()))
				if send(MsgPing, b) != nil {
					cancel()
					return
				}
				f := atomic.LoadInt64(&frames)
				s.status.Store(Status{Device: h.Name, Encoder: pickEncoder(),
					Res: itoa(o.W) + "×" + itoa(o.H), FPS: float64(f - last), RTT: atomic.LoadInt64(&rtt), Kbps: o.Kbps})
				last = f
			}
		}
	}()

	for {
		t, p, err := readMsg(br)
		if err != nil {
			return
		}
		switch t {
		case MsgInput:
			if touch != nil {
				handleGameInput(touch, p)
			} else {
				handleInput(s.inj, p)
			}
		case MsgPong:
			if len(p) == 8 {
				atomic.StoreInt64(&rtt, (time.Now().UnixNano()-int64(binary.BigEndian.Uint64(p)))/1e6)
			}
		case MsgKeyframe:
			select {
			case restart <- struct{}{}:
			default:
			}
		}
	}
}

// videoLoop runs the encoder and ships access units; restarting it yields a fresh IDR.
func (s *Server) videoLoop(ctx context.Context, o StreamOpts, send func(byte, []byte) error, restart chan struct{}, frames *int64) {
	for ctx.Err() == nil {
		ectx, ecancel := context.WithCancel(ctx)
		out, cmd, err := startEncoder(ectx, o)
		if err != nil {
			log.Println("encoder:", err)
			ecancel()
			time.Sleep(2 * time.Second)
			continue
		}
		q := make(chan []byte, 4)
		overflow := make(chan struct{}, 1)
		go func() {
			fr := NewFLVReader(out)
			for {
				au, err := fr.Next()
				if err != nil {
					close(q)
					return
				}
				select {
				case q <- au:
				default: // network can't keep up: drop and restart for a clean keyframe
					select {
					case overflow <- struct{}{}:
					default:
					}
				}
			}
		}()
	loop:
		for {
			select {
			case <-ctx.Done():
				break loop
			case <-restart:
				break loop
			case <-overflow:
				log.Println("network slow: restarting stream")
				break loop
			case au, ok := <-q:
				if !ok {
					break loop
				}
				if send(MsgVideo, au) != nil {
					ecancel()
					cmd.Wait()
					return
				}
				atomic.AddInt64(frames, 1)
			}
		}
		ecancel()
		cmd.Wait()
		if ctx.Err() == nil {
			time.Sleep(200 * time.Millisecond)
		}
	}
}

func itoa(i int) string    { return jsonNum(i) }
func jsonNum(i int) string { b, _ := json.Marshal(i); return string(b) }

// announce broadcasts our presence every 2 s on every IPv4 network, so a phone finds us
// even where its own broadcast does not get through (e.g. the phone's own hotspot).
func announce() {
	name, _ := os.Hostname()
	msg, _ := json.Marshal(map[string]any{"pbz": Protocol, "name": name, "port": TCPPort})
	for {
		targets := map[string]bool{"255.255.255.255": true}
		ifs, _ := net.Interfaces()
		for _, i := range ifs {
			if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagBroadcast == 0 || i.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := i.Addrs()
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
					ip, m := n.IP.To4(), n.Mask
					if len(m) == 16 {
						m = m[12:]
					}
					b := make(net.IP, 4)
					for k := 0; k < 4; k++ {
						b[k] = ip[k] | ^m[k]
					}
					targets[b.String()] = true
					// some phones (Xiaomi/HyperOS and others) drop broadcasts on their own hotspot,
					// so also say hello directly to every address of a small real network
					if ones, _ := net.IPMask(m).Size(); ones >= 24 && !virtualAdapter(i.Name) && !(ip[0] == 192 && ip[1] == 168 && ip[2] == 56) {
						for h := 1; h < 255; h++ {
							u := net.IPv4(ip[0], ip[1], ip[2], byte(h)).To4()
							if !u.Equal(ip) && u.Mask(net.IPMask(m)).Equal(ip.Mask(net.IPMask(m))) {
								targets[u.String()] = true
							}
						}
					}
				}
			}
		}
		if c, err := net.ListenPacket("udp4", ":0"); err == nil {
			for t := range targets {
				c.WriteTo(msg, &net.UDPAddr{IP: net.ParseIP(t), Port: UDPPort})
			}
			c.Close()
		}
		time.Sleep(2 * time.Second)
	}
}

// Discovery: phones broadcast "PBZ?" on UDP 47801; we answer with our name and port.
func discovery() {
	pc, err := net.ListenPacket("udp4", ":47801")
	if err != nil {
		log.Println("discovery:", err)
		return
	}
	name, _ := os.Hostname()
	buf := make([]byte, 64)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		if string(buf[:n]) == "PBZ?" {
			b, _ := json.Marshal(map[string]any{"pbz": Protocol, "name": name, "port": TCPPort})
			pc.WriteTo(b, addr)
		}
	}
}
