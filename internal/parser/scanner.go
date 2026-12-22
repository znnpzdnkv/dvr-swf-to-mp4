// Package parser parses proprietary .swf archives of video recorders
// (HiSilicon/Dahua, H.264) as a stream and builds a lightweight GOP block index
// without loading files into memory.
package parser

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Recorder packet format.
const (
	SigIFrame byte = 0xFC // key frame: 16-byte header
	SigPFrame byte = 0xFD // regular frame: 8-byte header

	IHeaderSize = 16
	PHeaderSize = 8

	// MaxFrameLen is the upper bound for a single frame length. Anything larger
	// is treated as a random byte match, not a real header.
	MaxFrameLen = 15 * 1024 * 1024

	// DefaultFPS is used if the recorder wrote FPS = 0 (or obvious garbage).
	DefaultFPS = 15
	maxSaneFPS = 120

	readBufSize = 1 << 20 // 1 MB read buffer; memory per file does not depend on file size
)

var startCode3 = []byte{0, 0, 1}

// PacketKind is the recorder packet type.
type PacketKind uint8

const (
	PacketI PacketKind = 1 // 00 00 01 FC
	PacketP PacketKind = 2 // 00 00 01 FD
)

// Packet is a single valid packet (frame) inside a .swf.
type Packet struct {
	Kind         PacketKind
	HeaderOffset int64  // offset of the recorder header
	DataOffset   int64  // offset of the raw H.264 data (right after the header)
	Length       uint32 // length of the raw H.264 data
	Codec        uint8  // I-frame only
	FPS          uint8  // I-frame only (as written in the file)
	Flags        uint16 // I-frame only (resolution/service flags)
	Timestamp    uint32 // I-frame only, Unix time in seconds
}

// End returns the offset of the first byte after the frame data.
func (p Packet) End() int64 { return p.DataOffset + int64(p.Length) }

// NormalizeFPS returns an FPS value suitable for computing frame durations.
func NormalizeFPS(fps uint8) uint8 {
	if fps == 0 || fps > maxSaneFPS {
		return DefaultFPS
	}
	return fps
}

// Scanner reads packets sequentially from the byte range [start, end) of a file.
// Garbage between packets is skipped: the scanner looks for the next signature
// 00 00 01 FC / 00 00 01 FD and sanity-checks the header.
type Scanner struct {
	br      *bufio.Reader
	pos     int64 // absolute offset of the next unread byte
	end     int64 // absolute end of the range
	pending int64 // unread remainder of the last packet's data
	skipped int64 // number of garbage bytes skipped
}

// NewScanner creates a scanner for the range [start, end) of source r.
func NewScanner(r io.ReaderAt, start, end int64) *Scanner {
	s := &Scanner{br: bufio.NewReaderSize(nil, readBufSize)}
	s.Reset(r, start, end)
	return s
}

// Reset reuses the scanner (and its buffer) for another range.
func (s *Scanner) Reset(r io.ReaderAt, start, end int64) {
	s.br.Reset(io.NewSectionReader(r, start, end-start))
	s.pos, s.end, s.pending, s.skipped = start, end, 0, 0
}

// Pos is the scanner's current absolute offset.
func (s *Scanner) Pos() int64 { return s.pos }

// Skipped is the number of garbage bytes skipped since Reset.
func (s *Scanner) Skipped() int64 { return s.skipped }

// Next returns the next valid packet. The frame data can be read via
// ReadPayload/PeekPayload; if not, it is skipped automatically.
// It returns io.EOF at the end of the range.
func (s *Scanner) Next() (Packet, error) {
	if s.pending > 0 {
		if err := s.discard(s.pending); err != nil {
			return Packet{}, err
		}
		s.pending = 0
	}
	for {
		hdr, err := s.br.Peek(IHeaderSize)
		if err != nil && !errors.Is(err, io.EOF) {
			return Packet{}, err
		}
		if len(hdr) < PHeaderSize {
			// A tail shorter than any header is a truncated end of file.
			s.skipped += int64(len(hdr))
			s.pos += int64(len(hdr))
			return Packet{}, io.EOF
		}
		if hdr[0] == 0 && hdr[1] == 0 && hdr[2] == 1 && (hdr[3] == SigIFrame || hdr[3] == SigPFrame) {
			p, ok, err := s.tryHeader(hdr)
			if err != nil {
				return Packet{}, err
			}
			if ok {
				hs := p.DataOffset - p.HeaderOffset
				if err := s.discard(hs); err != nil {
					return Packet{}, err
				}
				s.pending = int64(p.Length)
				return p, nil
			}
			if err := s.skip(1); err != nil {
				return Packet{}, err
			}
			continue
		}
		if err := s.fastForward(); err != nil {
			return Packet{}, err
		}
	}
}

// tryHeader checks a header candidate at the current position.
func (s *Scanner) tryHeader(hdr []byte) (Packet, bool, error) {
	p := Packet{HeaderOffset: s.pos}
	switch hdr[3] {
	case SigIFrame:
		if len(hdr) < IHeaderSize {
			return p, false, nil
		}
		p.Kind = PacketI
		p.Codec = hdr[4]
		p.FPS = hdr[5]
		p.Flags = binary.LittleEndian.Uint16(hdr[6:8])
		p.Timestamp = binary.LittleEndian.Uint32(hdr[8:12])
		p.Length = binary.LittleEndian.Uint32(hdr[12:16])
		p.DataOffset = s.pos + IHeaderSize
	case SigPFrame:
		p.Kind = PacketP
		p.Length = binary.LittleEndian.Uint32(hdr[4:8])
		p.DataOffset = s.pos + PHeaderSize
	default:
		return p, false, nil
	}
	// The length must be sane and the frame must fit entirely in the file
	// (a truncated last frame is dropped).
	if p.Length < 4 || p.Length > MaxFrameLen || p.End() > s.end {
		return p, false, nil
	}
	// Frame data must start with an H.264 start code (00 00 01 or 00 00 00 01).
	hs := int(p.DataOffset - p.HeaderOffset)
	b, err := s.br.Peek(hs + 4)
	if err != nil && !errors.Is(err, io.EOF) {
		return p, false, err
	}
	if len(b) < hs+4 {
		return p, false, nil
	}
	d := b[hs:]
	if d[0] != 0 || d[1] != 0 || !(d[2] == 1 || (d[2] == 0 && d[3] == 1)) {
		return p, false, nil
	}
	return p, true, nil
}

// fastForward quickly skips garbage up to the next occurrence of 00 00 01.
func (s *Scanner) fastForward() error {
	buf, err := s.br.Peek(readBufSize)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return err
	}
	if len(buf) < 2 {
		return s.skip(int64(max(len(buf), 1)))
	}
	if i := bytes.Index(buf[1:], startCode3); i >= 0 {
		return s.skip(int64(i + 1))
	}
	// The last 2 bytes may be the beginning of a start code, so keep them.
	return s.skip(int64(max(len(buf)-2, 1)))
}

// PeekPayload returns up to the first n bytes of the current frame's data without consuming them.
func (s *Scanner) PeekPayload(n int) ([]byte, error) {
	n = int(min(int64(n), s.pending, readBufSize))
	b, err := s.br.Peek(n)
	if err != nil && !errors.Is(err, io.EOF) {
		return b, err
	}
	return b, nil
}

// ReadPayload reads the current frame's data into dst (reusing its memory).
func (s *Scanner) ReadPayload(dst []byte) ([]byte, error) {
	n := int(s.pending)
	if cap(dst) < n {
		dst = make([]byte, n, n+n/4)
	}
	dst = dst[:n]
	if _, err := io.ReadFull(s.br, dst); err != nil {
		return nil, fmt.Errorf("reading frame at offset %d: %w", s.pos, err)
	}
	s.pos += int64(n)
	s.pending = 0
	return dst, nil
}

func (s *Scanner) skip(n int64) error {
	if err := s.discard(n); err != nil {
		return err
	}
	s.skipped += n
	return nil
}

func (s *Scanner) discard(n int64) error {
	for n > 0 {
		chunk := int(min(n, 1<<30))
		d, err := s.br.Discard(chunk)
		s.pos += int64(d)
		n -= int64(d)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return io.ErrUnexpectedEOF
			}
			return err
		}
	}
	return nil
}
