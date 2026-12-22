package parser

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// Real H.264 SPS/PPS (Main, 320×240) taken from an x264 clip.
var (
	testSPS = []byte{0x67, 0x4D, 0x40, 0x0C, 0xDA, 0x05, 0x07, 0xEC, 0x04, 0x40, 0x00, 0x00, 0x03, 0x00, 0x40, 0x00, 0x00, 0x07, 0x83, 0xC5, 0x0A, 0xA8}
	testPPS = []byte{0x68, 0xEF, 0x0F, 0xC8}
)

func iPayload(n int) []byte {
	var b bytes.Buffer
	for _, nal := range [][]byte{testSPS, testPPS, append([]byte{0x65}, bytes.Repeat([]byte{0xAB}, n)...)} {
		b.Write([]byte{0, 0, 0, 1})
		b.Write(nal)
	}
	return b.Bytes()
}

func pPayload(n int) []byte {
	return append([]byte{0, 0, 0, 1, 0x41}, bytes.Repeat([]byte{0xCD}, n)...)
}

func iPacket(ts uint32, fps byte, payload []byte) []byte {
	h := make([]byte, 16)
	copy(h, []byte{0, 0, 1, SigIFrame, 0x02, fps, 0, 0})
	binary.LittleEndian.PutUint32(h[8:], ts)
	binary.LittleEndian.PutUint32(h[12:], uint32(len(payload)))
	return append(h, payload...)
}

func pPacket(payload []byte) []byte {
	h := make([]byte, 8)
	copy(h, []byte{0, 0, 1, SigPFrame})
	binary.LittleEndian.PutUint32(h[4:], uint32(len(payload)))
	return append(h, payload...)
}

func writeTemp(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.swf")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestIndexFileResyncAndValidation(t *testing.T) {
	var f bytes.Buffer
	f.Write(bytes.Repeat([]byte{0x11}, 333))                    // garbage at the start
	f.Write(pPacket(pPayload(50)))                              // P-frame without an I-frame, dropped
	f.Write(iPacket(1000, 15, iPayload(100)))                   // GOP 1
	f.Write(pPacket(pPayload(40)))                              //
	f.Write([]byte{0, 0, 1, 0xFA, 1, 2, 3, 4, 5, 6})            // "audio" of unknown format
	f.Write(pPacket(pPayload(41)))                              //
	f.Write([]byte{0, 0, 1, SigPFrame, 0xFF, 0xFF, 0xFF, 0x7F}) // fake header: 2 GB length
	f.Write([]byte{0, 0, 1, SigPFrame, 8, 0, 0, 0, 9, 9, 9, 9}) // fake: data without a start code
	f.Write(iPacket(1001, 0, iPayload(120)))                    // GOP 2, FPS=0 → 15
	f.Write(pPacket(pPayload(42)))                              //
	f.Write(pPacket(pPayload(5000))[:100])                      // truncated last frame

	reg := NewParamRegistry()
	gops, st, err := IndexFile(context.Background(), writeTemp(t, f.Bytes()), 7, reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(gops) != 2 {
		t.Fatalf("expected 2 GOPs, got %d", len(gops))
	}
	if g := gops[0]; g.Timestamp != 1000 || g.Frames != 3 || g.FPS != 15 || g.FileID != 7 {
		t.Errorf("GOP 1: %+v", g)
	}
	if g := gops[1]; g.Timestamp != 1001 || g.Frames != 2 || g.FPS != DefaultFPS {
		t.Errorf("GOP 2: %+v", g)
	}
	if st.OrphanP != 1 {
		t.Errorf("OrphanP = %d, expected 1", st.OrphanP)
	}
	if reg.Len() != 1 {
		t.Fatalf("SPS/PPS sets: %d", reg.Len())
	}
	if ps := reg.Get(0); ps.Width != 320 || ps.Height != 240 {
		t.Errorf("resolution %dx%d", ps.Width, ps.Height)
	}

	// Re-reading the GOP yields exactly the same frames without recorder headers.
	src, _ := os.Open(st.Path)
	defer src.Close()
	sc := NewScanner(nil, 0, 0)
	var sizes []int
	var keys []bool
	_, err = ReadGOP(sc, src, &gops[0], nil, func(fr Frame) error {
		sizes = append(sizes, len(fr.Data))
		keys = append(keys, fr.Key)
		if !bytes.HasPrefix(fr.Data, []byte{0, 0, 0, 1}) {
			t.Errorf("frame does not start with a start code: % x", fr.Data[:8])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []int{len(iPayload(100)), len(pPayload(40)), len(pPayload(41))}
	if len(sizes) != 3 || sizes[0] != want[0] || sizes[1] != want[1] || sizes[2] != want[2] {
		t.Errorf("frame sizes %v, expected %v", sizes, want)
	}
	if !keys[0] || keys[1] || keys[2] {
		t.Errorf("key frames %v", keys)
	}
}

func TestLargeGapSplitsGOP(t *testing.T) {
	var f bytes.Buffer
	f.Write(iPacket(500, 15, iPayload(10)))
	f.Write(pPacket(pPayload(10)))
	f.Write(bytes.Repeat([]byte{0x55}, maxGapInsideGOP+10)) // large damaged area
	f.Write(pPacket(pPayload(10)))                          // orphaned P-frame
	f.Write(iPacket(501, 15, iPayload(10)))

	gops, st, err := IndexFile(context.Background(), writeTemp(t, f.Bytes()), 0, NewParamRegistry(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(gops) != 2 || gops[0].Frames != 2 || gops[1].Frames != 1 || st.OrphanP != 1 {
		t.Errorf("gops=%+v orphan=%d", gops, st.OrphanP)
	}
}

func TestIFrameWithoutParamsInheritsPrevious(t *testing.T) {
	idrOnly := append([]byte{0, 0, 0, 1, 0x65}, bytes.Repeat([]byte{1}, 20)...)
	var f bytes.Buffer
	f.Write(iPacket(10, 15, idrOnly))      // no parameters yet, dropped
	f.Write(iPacket(11, 15, iPayload(10))) // has SPS/PPS
	f.Write(iPacket(12, 15, idrOnly))      // inherits SPS/PPS of the previous one
	gops, st, err := IndexFile(context.Background(), writeTemp(t, f.Bytes()), 0, NewParamRegistry(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(gops) != 2 || st.NoParamsGOPs != 1 || gops[1].ParamSet != gops[0].ParamSet {
		t.Errorf("gops=%+v noParams=%d", gops, st.NoParamsGOPs)
	}
}

func TestForEachNAL(t *testing.T) {
	data := []byte{0, 0, 0, 1, 0x67, 1, 2, 0, 0, 1, 0x68, 3, 0, 0, 0, 1, 0x65, 4, 5, 0}
	var got [][]byte
	ForEachNAL(data, true, func(n []byte) bool { got = append(got, n); return true })
	want := [][]byte{{0x67, 1, 2}, {0x68, 3}, {0x65, 4, 5}}
	if len(got) != len(want) {
		t.Fatalf("got %d units", len(got))
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Errorf("unit %d: % x, expected % x", i, got[i], want[i])
		}
	}
}

func TestCancel(t *testing.T) {
	var f bytes.Buffer
	for i := 0; i < 2000; i++ {
		f.Write(iPacket(uint32(i), 15, iPayload(10)))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := IndexFile(ctx, writeTemp(t, f.Bytes()), 0, NewParamRegistry(), nil)
	if err == nil {
		t.Fatal("expected a cancellation error")
	}
}
