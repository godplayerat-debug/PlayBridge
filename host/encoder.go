package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os/exec"
	"strconv"
	"sync"
)

type StreamOpts struct {
	W, H, FPS, Kbps int
	Region          *Rect // capture only this part of the screen (game mode)
}

var (
	encOnce   sync.Once
	encChosen string
)

// pickEncoder tries hardware encoders first and falls back to x264.
func pickEncoder() string {
	encOnce.Do(func() {
		for _, e := range []string{"h264_nvenc", "h264_amf", "h264_qsv", "libx264"} {
			cmd := exec.Command(ffmpegPath(), "-hide_banner", "-loglevel", "error",
				"-f", "lavfi", "-i", "color=c=black:s=256x144:r=30", "-frames:v", "2",
				"-c:v", e, "-f", "null", "-")
			hideWindow(cmd)
			if err := cmd.Run(); err == nil {
				encChosen = e
				break
			}
		}
		if encChosen == "" {
			encChosen = "libx264"
		}
		log.Println("encoder:", encChosen)
	})
	return encChosen
}

func encoderArgs(enc string, o StreamOpts) []string {
	k := strconv.Itoa(o.Kbps) + "k"
	g := strconv.Itoa(o.FPS * 2)
	common := []string{"-b:v", k, "-maxrate", k, "-bufsize", strconv.Itoa(o.Kbps/o.FPS*2) + "k", "-g", g, "-bf", "0"}
	switch enc {
	case "h264_nvenc":
		return append([]string{"-c:v", enc, "-preset", "p1", "-tune", "ull", "-zerolatency", "1", "-rc", "cbr", "-delay", "0"}, common...)
	case "h264_amf":
		return append([]string{"-c:v", enc, "-usage", "ultralowlatency", "-quality", "speed", "-rc", "cbr"}, common...)
	case "h264_qsv":
		return append([]string{"-c:v", enc, "-preset", "veryfast", "-look_ahead", "0", "-async_depth", "1"}, common...)
	default:
		return append([]string{"-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency",
			"-profile:v", "baseline", "-x264-params", "repeat-headers=1"}, common...)
	}
}

// startEncoder runs ffmpeg (capture -> scale -> H.264 Annex-B on stdout).
func startEncoder(ctx context.Context, o StreamOpts) (io.ReadCloser, *exec.Cmd, error) {
	enc := pickEncoder()
	args := []string{"-hide_banner", "-loglevel", "error", "-fflags", "nobuffer", "-flags", "low_delay"}
	args = append(args, captureArgs(o)...)
	args = append(args, "-vf", fmt.Sprintf("scale=%d:%d:flags=fast_bilinear,format=yuv420p", o.W, o.H))
	args = append(args, encoderArgs(enc, o)...)
	args = append(args, "-an", "-flush_packets", "1", "-f", "flv", "pipe:1")
	cmd := exec.CommandContext(ctx, ffmpegPath(), args...)
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stderr = logWriter{"ffmpeg"}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return out, cmd, nil
}

type logWriter struct{ p string }

func (l logWriter) Write(b []byte) (int, error) { log.Printf("%s: %s", l.p, b); return len(b), nil }
