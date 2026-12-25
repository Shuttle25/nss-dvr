package dvr

import (
	"encoding/binary"
	"fmt"
	"io"
)

// IMFMagic is the four-byte signature at the start of every IMF frame ("IMF\x00").
var IMFMagic = []byte{0x49, 0x4D, 0x46, 0x00}

// IMF frame type constants.
const (
	IMFFrameVideo uint8 = 0x01
	IMFFrameAudio uint8 = 0x02
	IMFFrameEvent uint8 = 0x03
)

// IMFHeaderSize is the fixed size of an IMF frame header in bytes.
const IMFHeaderSize = 14

// IMFHeader represents the header of a single IMF frame.
type IMFHeader struct {
	Magic     [4]byte
	FrameType uint8 // 0x01=video, 0x02=audio, 0x03=event
	Channel   uint8
	Size      uint32
	Timestamp uint32
}

// DetectIMF returns true if data begins with the IMF magic bytes.
func DetectIMF(data []byte) bool {
	if len(data) < len(IMFMagic) {
		return false
	}
	return data[0] == IMFMagic[0] &&
		data[1] == IMFMagic[1] &&
		data[2] == IMFMagic[2] &&
		data[3] == IMFMagic[3]
}

// ParseIMFHeader parses the first 14 bytes of data into an IMFHeader.
// It returns an error if data is too short or the magic bytes do not match.
func ParseIMFHeader(data []byte) (*IMFHeader, error) {
	if len(data) < IMFHeaderSize {
		return nil, fmt.Errorf("imf: need %d bytes for header, got %d", IMFHeaderSize, len(data))
	}
	if !DetectIMF(data) {
		return nil, fmt.Errorf("imf: bad magic %x, want %x", data[:4], IMFMagic)
	}

	h := &IMFHeader{
		FrameType: data[4],
		Channel:   data[5],
		Size:      binary.LittleEndian.Uint32(data[6:10]),
		Timestamp: binary.LittleEndian.Uint32(data[10:14]),
	}
	copy(h.Magic[:], data[:4])
	return h, nil
}

// IMFDemuxer reads sequential IMF frames from an io.Reader.
type IMFDemuxer struct {
	r io.Reader
}

// NewIMFDemuxer creates a new IMFDemuxer that reads from r.
func NewIMFDemuxer(r io.Reader) *IMFDemuxer {
	return &IMFDemuxer{r: r}
}

// NextFrame reads the next IMF frame from the underlying reader.
// It returns the parsed header and the raw payload bytes (of length header.Size).
func (d *IMFDemuxer) NextFrame() (*IMFHeader, []byte, error) {
	var headerBuf [IMFHeaderSize]byte
	if _, err := io.ReadFull(d.r, headerBuf[:]); err != nil {
		return nil, nil, fmt.Errorf("imf: reading header: %w", err)
	}

	hdr, err := ParseIMFHeader(headerBuf[:])
	if err != nil {
		return nil, nil, err
	}

	payload := make([]byte, hdr.Size)
	if _, err := io.ReadFull(d.r, payload); err != nil {
		return nil, nil, fmt.Errorf("imf: reading payload (%d bytes): %w", hdr.Size, err)
	}

	return hdr, payload, nil
}
