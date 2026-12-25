package dvr

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"time"
)

// Live/playback stream format, confirmed on the real device (see docs/protocol.md §PDVR):
//
//	PDVR header (once):  "PDVR" | u32 BE header length (0x478) | u32 BE channel mask | ...
//	                     channel names: NUL-terminated, 0x20 bytes each, from 0x78 (16 slots)
//	frames (repeated):   56-byte frame header + payload
//	   0x00 magic "H26P"        0x04 u32 LE total length (header+payload)
//	   0x08 u32 LE sequence     0x0C u8 type (0 = I/keyframe, 2 = P)
//	   0x10 u8 channel index    0x12 u16 LE channel mask
//	   0x14 u32 LE unix seconds 0x18 u32 LE microseconds
//	   0x34 u32 LE payload length; payload = H.264 Annex-B (I-frames start with SPS, PPS, SEI)

const (
	pdvrMagic       = "PDVR"
	frameHeaderSize = 56
	pdvrNamesOffset = 0x78
	pdvrNameStride  = 0x20
	pdvrMaxChannels = 16
	maxFrameSize    = 8 << 20
	FrameMagicH264  = "H26P"
	frameTypeKey    = 0
)

// PDVRHeader is the stream header sent once at the beginning of /monitor.cgi.
type PDVRHeader struct {
	Mask  uint16   // channel mask the stream carries
	Names []string // camera titles as configured on the DVR (16 slots)
}

// Frame is one demuxed media frame.
type Frame struct {
	Magic   string // "H26P" for H.264 video
	Channel int    // 0-based camera index
	Key     bool   // I-frame (contains SPS/PPS, safe decoder entry point)
	Seq     uint32
	Time    time.Time
	Data    []byte // H.264 Annex-B access unit
}

// PDVRReader demuxes a PDVR stream into frames.
type PDVRReader struct {
	r      *bufio.Reader
	Header PDVRHeader
}

// NewPDVRReader reads and parses the PDVR header.
func NewPDVRReader(r io.Reader) (*PDVRReader, error) {
	br := bufio.NewReaderSize(r, 256<<10)
	fixed := make([]byte, 12)
	if _, err := io.ReadFull(br, fixed); err != nil {
		return nil, fmt.Errorf("pdvr: header: %w", err)
	}
	if string(fixed[:4]) != pdvrMagic {
		return nil, fmt.Errorf("pdvr: bad magic %q", fixed[:4])
	}
	hlen := int(binary.BigEndian.Uint32(fixed[4:8]))
	if hlen < 12 || hlen > 64<<10 {
		return nil, fmt.Errorf("pdvr: bad header length %d", hlen)
	}
	rest := make([]byte, hlen-12)
	if _, err := io.ReadFull(br, rest); err != nil {
		return nil, fmt.Errorf("pdvr: header body: %w", err)
	}
	hdr := append(fixed, rest...)

	p := &PDVRReader{r: br}
	p.Header.Mask = uint16(binary.BigEndian.Uint32(hdr[8:12]))
	for i := 0; i < pdvrMaxChannels; i++ {
		off := pdvrNamesOffset + i*pdvrNameStride
		if off+pdvrNameStride > len(hdr) {
			break
		}
		name := hdr[off : off+pdvrNameStride]
		if n := bytes.IndexByte(name, 0); n >= 0 {
			name = name[:n]
		}
		p.Header.Names = append(p.Header.Names, string(name))
	}
	return p, nil
}

// Next returns the next frame. It returns io.EOF at a clean end of stream.
// Frames with an unknown magic are returned as-is (Magic tells them apart).
func (p *PDVRReader) Next() (*Frame, error) {
	h := make([]byte, frameHeaderSize)
	if _, err := io.ReadFull(p.r, h); err != nil {
		if err == io.ErrUnexpectedEOF {
			return nil, fmt.Errorf("pdvr: truncated frame header: %w", err)
		}
		return nil, err
	}
	total := int(binary.LittleEndian.Uint32(h[4:8]))
	payload := int(binary.LittleEndian.Uint32(h[0x34:0x38]))
	if total < frameHeaderSize || total > maxFrameSize || payload > total-frameHeaderSize {
		return nil, fmt.Errorf("pdvr: bad frame (magic %q total %d payload %d)", h[:4], total, payload)
	}
	body := make([]byte, total-frameHeaderSize)
	if _, err := io.ReadFull(p.r, body); err != nil {
		return nil, fmt.Errorf("pdvr: frame body: %w", err)
	}
	return &Frame{
		Magic:   string(h[:4]),
		Channel: int(h[0x10]),
		Key:     h[0x0C] == frameTypeKey,
		Seq:     binary.LittleEndian.Uint32(h[8:12]),
		Time: time.Unix(int64(binary.LittleEndian.Uint32(h[0x14:0x18])),
			int64(binary.LittleEndian.Uint32(h[0x18:0x1C]))*1000),
		Data: body[len(body)-payload:],
	}, nil
}
