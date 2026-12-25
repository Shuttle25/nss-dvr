// Command mkfixture generates pkg/dvr/testdata/synthetic_live_0007.bin, a
// synthetic PDVR live stream (3 cameras, 2 frames each: key + delta) built
// from ffmpeg's testsrc2 pattern. The output is committed; tests never run
// ffmpeg. Usage: go run ./tools/mkfixture [-o path]
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"os/exec"
)

const (
	headerLen = 0x478
	frameHdr  = 56
	baseTime  = 1798182639
)

func main() {
	out := flag.String("o", "pkg/dvr/testdata/synthetic_live_0007.bin", "output file")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, "mkfixture:", err)
		os.Exit(1)
	}
}

func run(path string) error {
	const channels = 3
	var aus [channels][][]byte
	for ch := 0; ch < channels; ch++ {
		raw, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=5",
			"-t", "2", "-c:v", "libx264", "-profile:v", "baseline", "-g", "5", "-bf", "0", "-f", "h264", "-").Output()
		if err != nil {
			return fmt.Errorf("ffmpeg: %w", err)
		}
		a := accessUnits(raw)
		if len(a) < 2 {
			return fmt.Errorf("ffmpeg produced %d access units", len(a))
		}
		aus[ch] = a[:2]
	}

	var buf bytes.Buffer
	hdr := make([]byte, headerLen)
	copy(hdr, "PDVR")
	binary.BigEndian.PutUint32(hdr[4:], headerLen)
	binary.BigEndian.PutUint32(hdr[8:], 0x0007)
	binary.BigEndian.PutUint32(hdr[0x30:], baseTime)
	for i := 0; i < 16; i++ {
		copy(hdr[0x78+i*0x20:], fmt.Sprintf("CAM %d", i+1))
	}
	buf.Write(hdr)

	seq := uint32(0)
	for f := 0; f < 2; f++ {
		for ch := 0; ch < channels; ch++ {
			p := aus[ch][f]
			h := make([]byte, frameHdr)
			copy(h, "H26P")
			binary.LittleEndian.PutUint32(h[4:], uint32(frameHdr+len(p)))
			binary.LittleEndian.PutUint32(h[8:], seq)
			if f == 0 {
				h[0x0C] = 0
			} else {
				h[0x0C] = 2
			}
			h[0x10] = byte(ch)
			binary.LittleEndian.PutUint16(h[0x12:], 1<<ch)
			binary.LittleEndian.PutUint32(h[0x14:], baseTime)
			binary.LittleEndian.PutUint32(h[0x18:], uint32(f)*200000)
			for i := 0x2C; i < 0x34; i++ {
				h[i] = 0xFF
			}
			binary.LittleEndian.PutUint32(h[0x34:], uint32(len(p)))
			buf.Write(h)
			buf.Write(p)
			seq++
		}
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// accessUnits splits an Annex-B stream into access units: a unit starts at an
// SPS, or at a slice that follows a slice.
func accessUnits(b []byte) [][]byte {
	var starts []int
	for i := 0; i+4 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && (b[i+2] == 1 || (b[i+2] == 0 && b[i+3] == 1)) {
			if b[i+2] == 0 {
				starts = append(starts, i)
				i += 3
			} else {
				starts = append(starts, i)
				i += 2
			}
		}
	}
	var aus [][]byte
	var cur []int
	prevSlice := false
	flush := func(end int) {
		if len(cur) > 0 {
			aus = append(aus, b[cur[0]:end])
			cur = nil
		}
	}
	for k, s := range starts {
		off := 3
		if b[s+2] == 0 {
			off = 4
		}
		t := b[s+off] & 0x1f
		isSlice := t == 1 || t == 5
		if t == 7 || (isSlice && prevSlice) {
			flush(s)
		}
		cur = append(cur, s)
		prevSlice = isSlice
		_ = k
	}
	flush(len(b))
	return aus
}
