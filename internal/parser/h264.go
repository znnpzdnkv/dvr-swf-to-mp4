package parser

import (
	"bytes"
	"fmt"
	"sync"

	"github.com/Eyevinn/mp4ff/avc"
)

// H.264 NAL unit types we care about.
const (
	NALSlice = 1
	NALIDR   = 5
	NALSEI   = 6
	NALSPS   = 7
	NALPPS   = 8
)

// ForEachNAL calls fn for each NAL unit in an Annex-B stream
// (units are separated by start codes 00 00 01 / 00 00 00 01).
// If complete is false, the last unit may be truncated and is skipped.
func ForEachNAL(data []byte, complete bool, fn func(nal []byte) bool) {
	start := -1
	i := 0
	for {
		j := bytes.Index(data[i:], startCode3)
		if j < 0 {
			break
		}
		pos := i + j
		if start >= 0 {
			if nal := trimTrailingZeros(data[start:pos]); len(nal) > 0 && !fn(nal) {
				return
			}
		}
		start = pos + 3
		i = start
	}
	if start >= 0 && complete {
		if nal := trimTrailingZeros(data[start:]); len(nal) > 0 {
			fn(nal)
		}
	}
}

// Trailing zeros are the first byte of the next unit's 4-byte start code
// (or trailing_zero_8bits); they are not part of the unit's data.
func trimTrailingZeros(b []byte) []byte {
	for len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	return b
}

// NALType returns the NAL unit type.
func NALType(nal []byte) byte { return nal[0] & 0x1F }

// extractParamSets returns the first SPS and PPS found at the start of I-frame data.
func extractParamSets(data []byte, complete bool) (sps, pps []byte) {
	ForEachNAL(data, complete, func(nal []byte) bool {
		switch NALType(nal) {
		case NALSPS:
			if sps == nil {
				sps = bytes.Clone(nal)
			}
		case NALPPS:
			if pps == nil {
				pps = bytes.Clone(nal)
			}
		case NALSlice, NALIDR:
			return false // picture data follows, no parameter sets beyond this point
		}
		return sps == nil || pps == nil
	})
	return sps, pps
}

// ParamSet is a decoder parameter set (SPS+PPS). Video with different sets
// (another resolution, another camera) cannot be joined into one MP4 track.
type ParamSet struct {
	ID     int32
	SPS    []byte
	PPS    []byte
	Width  int
	Height int
}

// ParamRegistry stores the unique SPS/PPS sets seen across all files.
type ParamRegistry struct {
	mu    sync.Mutex
	list  []*ParamSet
	byKey map[string]int32
}

func NewParamRegistry() *ParamRegistry {
	return &ParamRegistry{byKey: make(map[string]int32)}
}

// Intern returns the ID of a parameter set, registering it on first sight.
func (r *ParamRegistry) Intern(sps, pps []byte) (int32, error) {
	key := string(sps) + "\x00|\x00" + string(pps)
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.byKey[key]; ok {
		return id, nil
	}
	parsed, err := avc.ParseSPSNALUnit(sps, false)
	if err != nil {
		return -1, fmt.Errorf("failed to parse SPS: %w", err)
	}
	if parsed.Width == 0 || parsed.Height == 0 {
		return -1, fmt.Errorf("SPS has zero resolution")
	}
	id := int32(len(r.list))
	r.list = append(r.list, &ParamSet{
		ID:     id,
		SPS:    sps,
		PPS:    pps,
		Width:  int(parsed.Width),
		Height: int(parsed.Height),
	})
	r.byKey[key] = id
	return id, nil
}

// Get returns the parameter set with the given ID.
func (r *ParamRegistry) Get(id int32) *ParamSet {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.list[id]
}

// Len returns the number of registered sets.
func (r *ParamRegistry) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.list)
}
