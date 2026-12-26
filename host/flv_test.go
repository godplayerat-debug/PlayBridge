package main

import (
	"bytes"
	"os/exec"
	"testing"
)

func TestFLVReaderGivesWholeFrames(t *testing.T) {
	out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:r=30",
		"-frames:v", "70", "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-g", "30", "-bf", "0",
		"-f", "flv", "-").Output()
	if err != nil {
		t.Skip("ffmpeg:", err)
	}
	r := NewFLVReader(bytes.NewReader(out))
	var all []byte
	n, keys := 0, 0
	for {
		au, err := r.Next()
		if err != nil {
			break
		}
		if bytes.Contains(au, []byte{0, 0, 0, 1, 0x67}) {
			keys++
		}
		all = append(all, au...)
		n++
	}
	if n != 70 || keys != 3 {
		t.Fatalf("frames %d keys %d", n, keys)
	}
	cmd := exec.Command("ffprobe", "-v", "error", "-count_frames", "-show_entries", "stream=nb_read_frames,width", "-of", "csv=p=0", "-f", "h264", "-")
	cmd.Stdin = bytes.NewReader(all)
	o, err := cmd.Output()
	if err != nil || !bytes.Contains(o, []byte("320,70")) {
		t.Fatalf("ffprobe %q %v", o, err)
	}
}
