package parser

import (
	"context"
	"errors"
	"io"
	"os"
)

// maxGapInsideGOP: if more garbage than this is skipped between two P-frames,
// part of the recording is considered damaged: the current GOP is closed and the
// "orphaned" P-frames up to the next I-frame are dropped (they cannot be decoded
// without their I-frame).
const maxGapInsideGOP = 1 << 20

// paramSearchWindow is how many bytes from the start of an I-frame to search for SPS/PPS.
const paramSearchWindow = 64 << 10

// GOPIndex is an indivisible video fragment: an I-frame and all P-frames up to the next I-frame.
//
// Instead of a list of per-frame offsets we store only the block boundaries in the source file:
// when building the MP4 the block is read sequentially and parsed by the same scanner.
// This way the index for a terabyte of recordings takes tens of megabytes, not gigabytes.
type GOPIndex struct {
	FileID    int32  // index of the source file in the list (see FileStats.Path)
	ParamSet  int32  // SPS/PPS set in ParamRegistry
	Start     int64  // offset of the I-frame header (00 00 01 FC)
	End       int64  // offset right after the data of the block's last frame
	Timestamp uint32 // Unix time of the block (from the I-frame header)
	Frames    uint32 // number of frames (I + P)
	DataBytes uint32 // sum of raw H.264 data lengths of all frames (for duplicate detection)
	FPS       uint8  // normalized FPS of the block
	Day       int32  // date YYYYMMDD in the selected time zone (filled in later)
}

// Size is the size of the block in the source file.
func (g *GOPIndex) Size() int64 { return g.End - g.Start }

// Duration is the block duration in seconds.
func (g *GOPIndex) Duration() float64 { return float64(g.Frames) / float64(g.FPS) }

// FileStats holds the scan results for one file.
type FileStats struct {
	Path         string
	Size         int64
	GOPs         int
	IFrames      int64
	PFrames      int64
	OrphanP      int64 // P-frames without their I-frame (dropped)
	NoParamsGOPs int   // I-frames without SPS/PPS or with an unsupported codec (dropped)
	SkippedBytes int64 // garbage between packets
	MinTS, MaxTS uint32
}

// IndexFile scans a single .swf file as a stream and returns its GOP blocks.
// On a read error it returns the blocks found so far together with the error.
func IndexFile(ctx context.Context, path string, fileID int32, reg *ParamRegistry, progress func(pos int64)) ([]GOPIndex, FileStats, error) {
	st := FileStats{Path: path}
	f, err := os.Open(path)
	if err != nil {
		return nil, st, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, st, err
	}
	st.Size = fi.Size()

	sc := NewScanner(f, 0, st.Size)
	var (
		gops   []GOPIndex
		cur    GOPIndex
		inGOP  bool
		lastPS int32 = -1
	)
	flush := func() {
		if inGOP {
			gops = append(gops, cur)
			if st.MinTS == 0 || cur.Timestamp < st.MinTS {
				st.MinTS = cur.Timestamp
			}
			if cur.Timestamp > st.MaxTS {
				st.MaxTS = cur.Timestamp
			}
			inGOP = false
		}
	}
	finish := func(err error) ([]GOPIndex, FileStats, error) {
		flush()
		st.GOPs = len(gops)
		st.SkippedBytes = sc.Skipped()
		return gops, st, err
	}

	for n := 0; ; n++ {
		if n&511 == 0 {
			if err := ctx.Err(); err != nil {
				return finish(err)
			}
			if progress != nil {
				progress(sc.Pos())
			}
		}
		skippedBefore := sc.Skipped()
		p, err := sc.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return finish(err)
		}
		gap := sc.Skipped() - skippedBefore

		switch p.Kind {
		case PacketI:
			flush()
			st.IFrames++
			window, err := sc.PeekPayload(paramSearchWindow)
			if err != nil {
				return finish(err)
			}
			ps := lastPS
			if sps, pps := extractParamSets(window, len(window) == int(p.Length)); sps != nil && pps != nil {
				id, err := reg.Intern(sps, pps)
				if err != nil {
					ps = -1 // not H.264 (e.g. H.265) or a corrupted SPS
				} else {
					ps = id
				}
				lastPS = ps
			}
			if ps < 0 {
				st.NoParamsGOPs++
				continue
			}
			cur = GOPIndex{
				FileID:    fileID,
				ParamSet:  ps,
				Start:     p.HeaderOffset,
				End:       p.End(),
				Timestamp: p.Timestamp,
				Frames:    1,
				DataBytes: p.Length,
				FPS:       NormalizeFPS(p.FPS),
			}
			inGOP = true

		case PacketP:
			st.PFrames++
			if inGOP && gap > maxGapInsideGOP {
				flush()
			}
			if !inGOP {
				st.OrphanP++
				continue
			}
			cur.Frames++
			cur.DataBytes += p.Length
			cur.End = p.End()
		}
	}
	if progress != nil {
		progress(st.Size)
	}
	return finish(nil)
}

// Frame is a single frame read during a second pass over a GOP block.
type Frame struct {
	Key  bool   // I-frame
	Data []byte // raw H.264 data (Annex-B), valid until the next call
}

// ReadGOP re-reads a GOP block from the source file and calls fn for each frame.
// The scanner and buffer are reused between calls to avoid creating memory garbage.
func ReadGOP(sc *Scanner, src io.ReaderAt, g *GOPIndex, buf []byte, fn func(Frame) error) ([]byte, error) {
	sc.Reset(src, g.Start, g.End)
	first := true
	for {
		p, err := sc.Next()
		if errors.Is(err, io.EOF) {
			return buf, nil
		}
		if err != nil {
			return buf, err
		}
		if first && p.Kind != PacketI {
			return buf, errors.New("block does not start with a key frame (file changed after scanning?)")
		}
		first = false
		buf, err = sc.ReadPayload(buf)
		if err != nil {
			return buf, err
		}
		if err := fn(Frame{Key: p.Kind == PacketI, Data: buf}); err != nil {
			return buf, err
		}
	}
}
