package mp4

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"nssdvr/pkg/dvr"
	"nssdvr/pkg/dvr/fakedvr"
)

// channelFrames returns the synthetic fixture's H.264 frames for one channel.
func channelFrames(t *testing.T, ch int) []*dvr.Frame {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fakedvr.TestdataDir(), "synthetic_live_0007.bin"))
	if err != nil {
		t.Fatal(err)
	}
	pr, err := dvr.NewPDVRReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	var out []*dvr.Frame
	for {
		f, err := pr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if f.Magic == dvr.FrameMagicH264 && f.Channel == ch {
			out = append(out, f)
		}
	}
	if len(out) == 0 || !out[0].Key {
		t.Fatalf("fixture: %d frames, first key=%v", len(out), len(out) > 0 && out[0].Key)
	}
	return out
}

// topBoxes lists the top-level box types of an MP4 file.
func topBoxes(t *testing.T, b []byte) []string {
	t.Helper()
	var types []string
	for len(b) >= 8 {
		n := int(binary.BigEndian.Uint32(b))
		if n < 8 || n > len(b) {
			t.Fatalf("bad box size %d (left %d)", n, len(b))
		}
		types = append(types, string(b[4:8]))
		b = b[n:]
	}
	if len(b) != 0 {
		t.Fatalf("%d trailing bytes", len(b))
	}
	return types
}

// spsOf returns the first SPS NAL (without start code) of an Annex-B unit.
func spsOf(annexB []byte) []byte {
	for _, n := range splitNALs(annexB) {
		if len(n) > 0 && n[0]&0x1f == 7 {
			return n
		}
	}
	return nil
}

func writeClip(t *testing.T, frames []*dvr.Frame) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clip.mp4")
	fh, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	m := NewWriter(fh)
	t0 := frames[0].Time
	for _, f := range frames {
		if err := m.WriteFrame(f.Data, f.Key, f.Time.Sub(t0)); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMP4Playable(t *testing.T) {
	frames := channelFrames(t, 0)
	path := writeClip(t, frames)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(topBoxes(t, b), ","); got != "ftyp,mdat,moov" {
		t.Fatalf("box order %q", got)
	}
	sps := spsOf(frames[0].Data)
	i := bytes.Index(b, []byte("avcC"))
	if sps == nil || i < 0 || !bytes.Contains(b[i:], sps) {
		t.Fatalf("avcC missing or without SPS (avcC at %d)", i)
	}

	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed; box order and avcC checked")
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=codec_name,width,height,nb_frames", "-of", "default=nw=1", path).CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe: %v\n%s", err, out)
	}
	t.Logf("ffprobe:\n%s", out)
	for _, want := range []string{"codec_name=h264", "width=320", "height=240", "nb_frames=2"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("ffprobe output lacks %q", want)
		}
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		if out, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-f", "null", "-").CombinedOutput(); err != nil || len(bytes.TrimSpace(out)) != 0 {
			t.Errorf("ffmpeg decode: %v\n%s", err, out)
		}
	}
}

func TestMP4SkipsLeadingDeltas(t *testing.T) {
	frames := channelFrames(t, 0)
	var buf seekBuf
	m := NewWriter(&buf)
	if err := m.WriteFrame(frames[1].Data, false, 0); err != nil { // no SPS yet: dropped
		t.Fatal(err)
	}
	if err := m.Close(); err != ErrNoKeyframe {
		t.Fatalf("Close with no keyframe = %v, want ErrNoKeyframe", err)
	}
}

func TestMP4SampleTable(t *testing.T) {
	frames := channelFrames(t, 0)
	b, _ := os.ReadFile(writeClip(t, frames))
	// mdat payload must hold length-prefixed NALs with no SPS/PPS.
	n := int(binary.BigEndian.Uint32(b))
	mdat := b[n:]
	size := int(binary.BigEndian.Uint32(mdat))
	p := mdat[8:size]
	for len(p) > 0 {
		l := int(binary.BigEndian.Uint32(p))
		if l <= 0 || 4+l > len(p) {
			t.Fatalf("bad NAL length %d", l)
		}
		if typ := p[4] & 0x1f; typ == 7 || typ == 8 {
			t.Errorf("parameter set NAL %d left in samples", typ)
		}
		p = p[4+l:]
	}
	// stts: 200 ms between the two fixture frames = 18000 ticks at 90 kHz.
	i := bytes.Index(b, []byte("stts"))
	if i < 0 {
		t.Fatal("no stts")
	}
	// i points at the type; fields follow: version/flags, entry_count, (count, delta)...
	entries, count, delta := binary.BigEndian.Uint32(b[i+8:]), binary.BigEndian.Uint32(b[i+12:]), binary.BigEndian.Uint32(b[i+16:])
	if entries != 1 || count != 2 || delta != 18000 {
		t.Errorf("stts entries=%d count=%d delta=%d, want 1/2/18000", entries, count, delta)
	}
	// stss: only sample 1 is a keyframe.
	j := bytes.Index(b, []byte("stss"))
	if j < 0 || binary.BigEndian.Uint32(b[j+8:]) != 1 || binary.BigEndian.Uint32(b[j+12:]) != 1 {
		t.Errorf("stss wrong")
	}
}

// seekBuf is an in-memory io.WriteSeeker.
type seekBuf struct {
	b   []byte
	off int
}

func (s *seekBuf) Write(p []byte) (int, error) {
	if need := s.off + len(p); need > len(s.b) {
		s.b = append(s.b, make([]byte, need-len(s.b))...)
	}
	copy(s.b[s.off:], p)
	s.off += len(p)
	return len(p), nil
}

func (s *seekBuf) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		s.off = int(off)
	case io.SeekCurrent:
		s.off += int(off)
	case io.SeekEnd:
		s.off = len(s.b) + int(off)
	}
	return int64(s.off), nil
}
