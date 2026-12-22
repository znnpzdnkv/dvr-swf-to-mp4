// Package muxer natively (without FFmpeg) packs an H.264 stream into a standard MP4
// container without re-encoding. MP4 boxes and the avcC record are built by the
// github.com/Eyevinn/mp4ff library.
//
// The file is written as a stream: ftyp → mdat (64-bit size, files larger than 4 GB) → moov.
// Only the sample tables are kept in memory (about 4–5 bytes per frame).
package muxer

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"

	"github.com/znnpzdnkv/dvr-swf-to-mp4/internal/parser"
)

const (
	// Timescale of the video track: 90 kHz is the video standard and divides evenly by 15/25/30 fps.
	Timescale = 90000
	// Timescale of the whole movie (mvhd), in milliseconds.
	movieTimescale = 1000

	writeBufSize = 4 << 20
	// Seconds between 1904-01-01 (MP4 epoch) and 1970-01-01 (Unix epoch).
	mp4EpochOffset = 2082844800
)

// ErrEmpty means no frames made it into the clip.
var ErrEmpty = errors.New("no frames to write")

// Writer builds a single MP4 file. Until it is finished, the file lives next to
// the final path with a ".part" suffix and is renamed to the final name only after Finish.
type Writer struct {
	path     string
	partPath string
	ps       *parser.ParamSet
	created  time.Time

	f   *os.File
	w   *bufio.Writer
	off int64 // absolute position of the next byte to be written

	mdatStart int64

	// Sample tables.
	sizes        []uint32
	syncSamples  []uint32
	sttsCounts   []uint32
	sttsDeltas   []uint32
	chunkOffsets []uint64
	stscFirst    []uint32
	stscCount    []uint32
	chunkSamples uint32
	chunkOpen    bool
	duration     uint64 // in Timescale units

	lenBuf [4]byte
}

// Create starts a new MP4 file at path for a stream with parameters ps.
// created is the recording start time (stored in the movie metadata).
func Create(path string, ps *parser.ParamSet, created time.Time) (*Writer, error) {
	m := &Writer{
		path:     path,
		partPath: path + ".part",
		ps:       ps,
		created:  created,
	}
	f, err := os.Create(m.partPath)
	if err != nil {
		return nil, err
	}
	m.f = f
	m.w = bufio.NewWriterSize(f, writeBufSize)

	ftyp := mp4.NewFtyp("isom", 0x200, []string{"isom", "iso2", "avc1", "mp41"})
	if err := ftyp.Encode(m); err != nil {
		m.Abort()
		return nil, err
	}
	// mdat header with a 64-bit size (size = 1, then largesize). The size is filled in by Finish.
	m.mdatStart = m.off
	hdr := make([]byte, 16)
	binary.BigEndian.PutUint32(hdr[0:4], 1)
	copy(hdr[4:8], "mdat")
	if _, err := m.Write(hdr); err != nil {
		m.Abort()
		return nil, err
	}
	return m, nil
}

// Write implements io.Writer and tracks the position.
func (m *Writer) Write(p []byte) (int, error) {
	n, err := m.w.Write(p)
	m.off += int64(n)
	return n, err
}

// Size is the number of bytes written so far.
func (m *Writer) Size() int64 { return m.off }

// Samples is the number of frames written so far.
func (m *Writer) Samples() int { return len(m.sizes) }

// Duration is the duration of the video written so far.
func (m *Writer) Duration() time.Duration {
	return time.Duration(m.duration) * time.Second / Timescale
}

// FrameDuration returns the duration of one frame in Timescale units for the given FPS.
func FrameDuration(fps uint8) uint32 {
	if fps == 0 {
		fps = parser.DefaultFPS
	}
	return uint32(math.Round(float64(Timescale) / float64(fps)))
}

// BeginGOP starts a new chunk (each GOP block is written as a separate contiguous chunk).
func (m *Writer) BeginGOP() {
	m.closeChunk()
	m.chunkOpen = true
	m.chunkSamples = 0
}

func (m *Writer) closeChunk() {
	if !m.chunkOpen {
		return
	}
	m.chunkOpen = false
	if m.chunkSamples == 0 {
		return
	}
	chunkNr := uint32(len(m.chunkOffsets)) // chunk number (1-based) already added in WriteFrame
	if n := len(m.stscCount); n == 0 || m.stscCount[n-1] != m.chunkSamples {
		m.stscFirst = append(m.stscFirst, chunkNr)
		m.stscCount = append(m.stscCount, m.chunkSamples)
	}
}

// WriteFrame writes a single frame. annexB is the frame data in Annex-B format
// (with start codes) as stored in the .swf. Start codes are replaced with
// 4-byte lengths (AVCC format), and SPS/PPS/AUD are removed from the sample,
// since they are already stored in the track description (avcC).
func (m *Writer) WriteFrame(annexB []byte, key bool, delta uint32) error {
	if !m.chunkOpen {
		m.BeginGOP()
	}
	start := m.off
	var size uint32
	var werr error
	parser.ForEachNAL(annexB, true, func(nal []byte) bool {
		if nal[0]&0x80 != 0 { // forbidden_zero_bit set: the unit is corrupted
			return true
		}
		switch parser.NALType(nal) {
		case 1, 2, 3, 4, 5, 6: // picture slices and SEI
		default: // SPS, PPS, AUD, end of sequence/stream, filler and other service units
			return true
		}
		binary.BigEndian.PutUint32(m.lenBuf[:], uint32(len(nal)))
		if _, werr = m.Write(m.lenBuf[:]); werr != nil {
			return false
		}
		if _, werr = m.Write(nal); werr != nil {
			return false
		}
		size += 4 + uint32(len(nal))
		return true
	})
	if werr != nil {
		return werr
	}
	if size == 0 {
		return nil // the frame had no picture data
	}
	if m.chunkSamples == 0 {
		m.chunkOffsets = append(m.chunkOffsets, uint64(start))
	}
	m.chunkSamples++
	m.sizes = append(m.sizes, size)
	if key {
		m.syncSamples = append(m.syncSamples, uint32(len(m.sizes)))
	}
	if n := len(m.sttsDeltas); n > 0 && m.sttsDeltas[n-1] == delta {
		m.sttsCounts[n-1]++
	} else {
		m.sttsCounts = append(m.sttsCounts, 1)
		m.sttsDeltas = append(m.sttsDeltas, delta)
	}
	m.duration += uint64(delta)
	return nil
}

// Finish appends the index (moov), closes the file and renames it to the final name.
func (m *Writer) Finish() error {
	m.closeChunk()
	if len(m.sizes) == 0 {
		m.Abort()
		return ErrEmpty
	}
	if err := m.w.Flush(); err != nil {
		m.Abort()
		return err
	}
	// Write the actual mdat size.
	var sz [8]byte
	binary.BigEndian.PutUint64(sz[:], uint64(m.off-m.mdatStart))
	if _, err := m.f.WriteAt(sz[:], m.mdatStart+8); err != nil {
		m.Abort()
		return err
	}
	moov, err := m.buildMoov()
	if err != nil {
		m.Abort()
		return err
	}
	if err := moov.Encode(m); err != nil {
		m.Abort()
		return err
	}
	if err := m.w.Flush(); err != nil {
		m.Abort()
		return err
	}
	if err := m.f.Close(); err != nil {
		m.f = nil
		m.Abort()
		return err
	}
	m.f = nil
	if err := os.Rename(m.partPath, m.path); err != nil {
		os.Remove(m.partPath)
		return err
	}
	return nil
}

// Abort cancels writing and removes the unfinished file.
func (m *Writer) Abort() {
	if m.f != nil {
		m.f.Close()
		m.f = nil
	}
	os.Remove(m.partPath)
}

func (m *Writer) buildMoov() (*mp4.MoovBox, error) {
	ps := m.ps
	if ps.Width > math.MaxUint16 || ps.Height > math.MaxUint16 {
		return nil, fmt.Errorf("unsupported resolution %dx%d", ps.Width, ps.Height)
	}
	created := uint64(0)
	if !m.created.IsZero() && m.created.Unix() > 0 {
		created = uint64(m.created.Unix()) + mp4EpochOffset
	}
	movieDur := m.duration * movieTimescale / Timescale

	moov := mp4.NewMoovBox()

	mvhd := mp4.CreateMvhd()
	mvhd.Timescale = movieTimescale
	mvhd.Duration = movieDur
	mvhd.CreationTime, mvhd.ModificationTime = created, created
	mvhd.Version = versionFor(movieDur)
	moov.AddChild(mvhd)

	trak := &mp4.TrakBox{}
	moov.AddChild(trak)

	tkhd := mp4.CreateTkhd()
	tkhd.Flags = 0x000003 // track is enabled and used in the movie
	tkhd.TrackID = 1
	tkhd.Duration = movieDur
	tkhd.CreationTime, tkhd.ModificationTime = created, created
	tkhd.Width = mp4.Fixed32(uint32(ps.Width) << 16)
	tkhd.Height = mp4.Fixed32(uint32(ps.Height) << 16)
	tkhd.Version = versionFor(movieDur)
	trak.AddChild(tkhd)

	mdia := &mp4.MdiaBox{}
	trak.AddChild(mdia)

	mdhd := &mp4.MdhdBox{
		Timescale:        Timescale,
		Duration:         m.duration,
		CreationTime:     created,
		ModificationTime: created,
		Version:          versionFor(m.duration),
	}
	mdhd.SetLanguage("und")
	mdia.AddChild(mdhd)

	hdlr, err := mp4.CreateHdlr("vide")
	if err != nil {
		return nil, err
	}
	hdlr.Name = "VideoHandler"
	mdia.AddChild(hdlr)

	minf := mp4.NewMinfBox()
	mdia.AddChild(minf)
	minf.AddChild(mp4.CreateVmhd())
	dinf := &mp4.DinfBox{}
	dinf.AddChild(mp4.CreateDref())
	minf.AddChild(dinf)

	stbl := mp4.NewStblBox()
	minf.AddChild(stbl)

	stsd := mp4.NewStsdBox()
	avcC, err := mp4.CreateAvcC([][]byte{ps.SPS}, [][]byte{ps.PPS}, true)
	if err != nil {
		return nil, fmt.Errorf("avcC: %w", err)
	}
	stsd.AddChild(mp4.CreateVisualSampleEntryBox("avc1", uint16(ps.Width), uint16(ps.Height), avcC))
	stbl.AddChild(stsd)

	stbl.AddChild(&mp4.SttsBox{SampleCount: m.sttsCounts, SampleTimeDelta: m.sttsDeltas})
	stbl.AddChild(&mp4.StssBox{SampleNumber: m.syncSamples})

	stsc := &mp4.StscBox{}
	for i := range m.stscFirst {
		if err := stsc.AddEntry(m.stscFirst[i], m.stscCount[i], 1); err != nil {
			return nil, err
		}
	}
	stbl.AddChild(stsc)

	stbl.AddChild(&mp4.StszBox{SampleNumber: uint32(len(m.sizes)), SampleSize: m.sizes})
	stbl.AddChild(&mp4.Co64Box{ChunkOffset: m.chunkOffsets})
	return moov, nil
}

// versionFor picks the box version: 1 (64-bit fields) only if the duration does not fit in 32 bits.
func versionFor(d uint64) byte {
	if d > math.MaxUint32 {
		return 1
	}
	return 0
}

var _ io.Writer = (*Writer)(nil)
