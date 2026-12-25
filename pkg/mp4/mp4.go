// Package mp4 writes a single H.264 video track into a plain (non-fragmented)
// MP4 file: ftyp, mdat, then moov. It needs a seekable output because the mdat
// size is patched in on Close.
package mp4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"time"
)

const timescale = 90000 // media timescale (ticks per second)

// ErrNoKeyframe is returned by Close when no keyframe with SPS/PPS was written,
// so there is nothing playable.
var ErrNoKeyframe = errors.New("mp4: no keyframe with SPS/PPS")

// Writer muxes Annex-B access units into an MP4 file.
type Writer struct {
	w   io.WriteSeeker
	err error

	sps, pps      []byte
	width, height int

	mdatStart int64 // offset of the mdat box header
	written   int64 // bytes of sample data written
	sizes     []uint32
	pts       []int64 // ticks
	keys      []uint32
}

// NewWriter returns a Writer that writes to w, which should be positioned at 0.
func NewWriter(w io.WriteSeeker) *Writer { return &Writer{w: w} }

// WriteFrame adds one access unit. SPS/PPS are taken from the first keyframe
// that carries both; frames before it are dropped. Parameter-set and AUD NALs
// are stripped from the samples (the decoder gets them from avcC).
func (m *Writer) WriteFrame(annexB []byte, key bool, pts time.Duration) error {
	if m.err != nil {
		return m.err
	}
	nals := splitNALs(annexB)
	if m.sps == nil {
		if !key {
			return nil
		}
		var sps, pps []byte
		for _, n := range nals {
			switch n[0] & 0x1f {
			case 7:
				if sps == nil {
					sps = n
				}
			case 8:
				if pps == nil {
					pps = n
				}
			}
		}
		if sps == nil || pps == nil {
			return nil
		}
		w, h, err := spsSize(sps)
		if err != nil {
			return err
		}
		m.sps, m.pps = append([]byte(nil), sps...), append([]byte(nil), pps...)
		m.width, m.height = w, h
		if err := m.writeHeader(); err != nil {
			return err
		}
	}
	var sample []byte
	for _, n := range nals {
		switch n[0] & 0x1f {
		case 7, 8, 9: // SPS, PPS, access unit delimiter
			continue
		}
		sample = binary.BigEndian.AppendUint32(sample, uint32(len(n)))
		sample = append(sample, n...)
	}
	if len(sample) == 0 {
		return nil
	}
	if m.written+int64(len(sample)) > math.MaxUint32-(1<<20) {
		m.err = errors.New("mp4: clip too large for 32-bit offsets")
		return m.err
	}
	if _, err := m.w.Write(sample); err != nil {
		m.err = err
		return err
	}
	m.written += int64(len(sample))
	m.sizes = append(m.sizes, uint32(len(sample)))
	m.pts = append(m.pts, pts.Nanoseconds()*timescale/int64(time.Second))
	if key {
		m.keys = append(m.keys, uint32(len(m.sizes)))
	}
	return nil
}

func (m *Writer) writeHeader() error {
	ftyp := box("ftyp", []byte("isom"), u32(0x200), []byte("isomiso2avc1mp41"))
	start, err := m.w.Seek(0, io.SeekCurrent)
	if err != nil {
		m.err = err
		return err
	}
	m.mdatStart = start + int64(len(ftyp))
	if _, err := m.w.Write(append(ftyp, 0, 0, 0, 0, 'm', 'd', 'a', 't')); err != nil {
		m.err = err
		return err
	}
	return nil
}

// Close patches the mdat size and appends the moov box. It does not close the
// underlying writer.
func (m *Writer) Close() error {
	if m.err != nil {
		return m.err
	}
	if len(m.sizes) == 0 {
		return ErrNoKeyframe
	}
	m.err = errors.New("mp4: writer closed")
	end, err := m.w.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err := m.w.Seek(m.mdatStart, io.SeekStart); err != nil {
		return err
	}
	if _, err := m.w.Write(u32(uint32(8 + m.written))); err != nil {
		return err
	}
	if _, err := m.w.Seek(end, io.SeekStart); err != nil {
		return err
	}
	_, err = m.w.Write(m.moov())
	return err
}

// durations returns per-sample durations in ticks from the pts deltas. Non
// increasing pts get 1 tick; the last sample repeats the previous duration.
func (m *Writer) durations() []uint32 {
	n := len(m.pts)
	d := make([]uint32, n)
	for i := 0; i < n-1; i++ {
		delta := m.pts[i+1] - m.pts[i]
		if delta <= 0 {
			delta = 1
		}
		if delta > math.MaxUint32 {
			delta = math.MaxUint32
		}
		d[i] = uint32(delta)
	}
	if n > 1 {
		d[n-1] = d[n-2]
	} else {
		d[0] = timescale / 30
	}
	return d
}

func (m *Writer) moov() []byte {
	durs := m.durations()
	var total uint64
	var stts []byte
	var entries uint32
	for i := 0; i < len(durs); {
		j := i
		for j < len(durs) && durs[j] == durs[i] {
			j++
		}
		stts = append(stts, u32(uint32(j-i))...)
		stts = append(stts, u32(durs[i])...)
		entries++
		total += uint64(durs[i]) * uint64(j-i)
		i = j
	}
	movieDur := uint32(min(total*1000/timescale, math.MaxUint32))
	mediaDur := uint32(min(total, math.MaxUint32))

	matrix := concat(u32(0x10000), u32(0), u32(0), u32(0), u32(0x10000), u32(0), u32(0), u32(0), u32(0x40000000))
	mvhd := fullBox("mvhd", 0, 0, u32(0), u32(0), u32(1000), u32(movieDur),
		u32(0x10000), u16(0x100), make([]byte, 10), matrix, make([]byte, 24), u32(2))
	tkhd := fullBox("tkhd", 0, 3, u32(0), u32(0), u32(1), u32(0), u32(movieDur),
		make([]byte, 8), u16(0), u16(0), u16(0), u16(0), matrix,
		u32(uint32(m.width)<<16), u32(uint32(m.height)<<16))
	mdhd := fullBox("mdhd", 0, 0, u32(0), u32(0), u32(timescale), u32(mediaDur), u16(0x55c4), u16(0))
	hdlr := fullBox("hdlr", 0, 0, u32(0), []byte("vide"), make([]byte, 12), []byte("VideoHandler\x00"))

	avcC := box("avcC", []byte{1, m.sps[1], m.sps[2], m.sps[3], 0xff, 0xe1},
		u16(uint16(len(m.sps))), m.sps, []byte{1}, u16(uint16(len(m.pps))), m.pps)
	avc1 := box("avc1", make([]byte, 6), u16(1), make([]byte, 16),
		u16(uint16(m.width)), u16(uint16(m.height)), u32(0x480000), u32(0x480000),
		u32(0), u16(1), make([]byte, 32), u16(0x18), u16(0xffff), avcC)
	stsd := fullBox("stsd", 0, 0, u32(1), avc1)

	stss := []byte{}
	for _, k := range m.keys {
		stss = append(stss, u32(k)...)
	}
	stsz := []byte{}
	for _, s := range m.sizes {
		stsz = append(stsz, u32(s)...)
	}
	// All samples sit in one chunk: the mdat payload right after its header.
	chunkOff := uint32(m.mdatStart + 8)
	stbl := box("stbl", stsd,
		fullBox("stts", 0, 0, u32(entries), stts),
		fullBox("stss", 0, 0, u32(uint32(len(m.keys))), stss),
		fullBox("stsc", 0, 0, u32(1), u32(1), u32(uint32(len(m.sizes))), u32(1)),
		fullBox("stsz", 0, 0, u32(0), u32(uint32(len(m.sizes))), stsz),
		fullBox("stco", 0, 0, u32(1), u32(chunkOff)))
	vmhd := fullBox("vmhd", 0, 1, make([]byte, 8))
	dinf := box("dinf", fullBox("dref", 0, 0, u32(1), fullBox("url ", 0, 1)))
	minf := box("minf", vmhd, dinf, stbl)
	trak := box("trak", tkhd, box("mdia", mdhd, hdlr, minf))
	return box("moov", mvhd, trak)
}

// ---- box helpers ------------------------------------------------------------

func u16(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }
func u32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

func concat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func box(typ string, parts ...[]byte) []byte {
	body := concat(parts...)
	return concat(u32(uint32(8+len(body))), []byte(typ), body)
}

func fullBox(typ string, version byte, flags uint32, parts ...[]byte) []byte {
	vf := u32(uint32(version)<<24 | flags&0xffffff)
	return box(typ, append([][]byte{vf}, parts...)...)
}

// ---- H.264 ------------------------------------------------------------------

// splitNALs splits an Annex-B byte stream into NAL units without start codes.
// Empty units are dropped and trailing zero bytes trimmed.
func splitNALs(b []byte) [][]byte {
	var out [][]byte
	start := -1
	for i := 0; i+2 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if start >= 0 {
				out = appendNAL(out, b[start:i])
			}
			start = i + 3
			i += 2
		}
	}
	if start >= 0 {
		out = appendNAL(out, b[start:])
	}
	return out
}

func appendNAL(out [][]byte, n []byte) [][]byte {
	n = bytes.TrimRight(n, "\x00")
	if len(n) == 0 {
		return out
	}
	return append(out, n)
}

// bitReader reads an RBSP (emulation-prevention bytes already removed).
type bitReader struct {
	b   []byte
	pos int // bit position
	err error
}

func (r *bitReader) bit() uint32 {
	if r.pos >= len(r.b)*8 {
		r.err = errors.New("mp4: SPS truncated")
		return 0
	}
	v := r.b[r.pos/8] >> (7 - r.pos%8) & 1
	r.pos++
	return uint32(v)
}

func (r *bitReader) bits(n int) uint32 {
	var v uint32
	for i := 0; i < n; i++ {
		v = v<<1 | r.bit()
	}
	return v
}

func (r *bitReader) ue() uint32 {
	zeros := 0
	for r.bit() == 0 {
		if r.err != nil || zeros > 31 {
			r.err = errors.New("mp4: bad exp-Golomb code in SPS")
			return 0
		}
		zeros++
	}
	return 1<<zeros - 1 + r.bits(zeros)
}

func (r *bitReader) se() int32 {
	v := r.ue()
	if v&1 == 1 {
		return int32((v + 1) / 2)
	}
	return -int32(v / 2)
}

func unescapeRBSP(n []byte) []byte {
	out := make([]byte, 0, len(n))
	zeros := 0
	for _, c := range n {
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
		}
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, c)
	}
	return out
}

// spsSize returns the cropped picture size coded in an SPS NAL.
func spsSize(sps []byte) (int, int, error) {
	if len(sps) < 4 {
		return 0, 0, errors.New("mp4: SPS too short")
	}
	r := &bitReader{b: unescapeRBSP(sps[1:])}
	profile := r.bits(8)
	r.bits(16) // constraint flags, level
	r.ue()     // seq_parameter_set_id
	chroma := uint32(1)
	separate := uint32(0)
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		chroma = r.ue()
		if chroma == 3 {
			separate = r.bit()
		}
		r.ue()            // bit_depth_luma_minus8
		r.ue()            // bit_depth_chroma_minus8
		r.bit()           // qpprime_y_zero_transform_bypass_flag
		if r.bit() == 1 { // seq_scaling_matrix_present_flag
			lists := 8
			if chroma == 3 {
				lists = 12
			}
			for i := 0; i < lists; i++ {
				if r.bit() == 0 {
					continue
				}
				size := 16
				if i >= 6 {
					size = 64
				}
				last, next := int32(8), int32(8)
				for j := 0; j < size; j++ {
					if next != 0 {
						next = (last + r.se() + 256) % 256
					}
					if next != 0 {
						last = next
					}
				}
			}
		}
	}
	r.ue()          // log2_max_frame_num_minus4
	switch r.ue() { // pic_order_cnt_type
	case 0:
		r.ue()
	case 1:
		r.bit()
		r.se()
		r.se()
		for n := r.ue(); n > 0 && r.err == nil; n-- {
			r.se()
		}
	}
	r.ue()  // max_num_ref_frames
	r.bit() // gaps_in_frame_num_value_allowed_flag
	wMbs := r.ue() + 1
	hMaps := r.ue() + 1
	frameMbsOnly := r.bit()
	if frameMbsOnly == 0 {
		r.bit() // mb_adaptive_frame_field_flag
	}
	r.bit() // direct_8x8_inference_flag
	var cl, cr, ct, cb uint32
	if r.bit() == 1 {
		cl, cr, ct, cb = r.ue(), r.ue(), r.ue(), r.ue()
	}
	if r.err != nil {
		return 0, 0, r.err
	}
	cropX, cropY := uint32(1), 2-frameMbsOnly
	if chroma != 0 && separate == 0 {
		subW, subH := uint32(2), uint32(2)
		switch chroma {
		case 2:
			subH = 1
		case 3:
			subW, subH = 1, 1
		}
		cropX, cropY = subW, subH*(2-frameMbsOnly)
	}
	w := int(wMbs*16) - int(cropX*(cl+cr))
	h := int((2-frameMbsOnly)*hMaps*16) - int(cropY*(ct+cb))
	if w <= 0 || h <= 0 || w > 0xffff || h > 0xffff {
		return 0, 0, fmt.Errorf("mp4: bad SPS size %dx%d", w, h)
	}
	return w, h, nil
}
