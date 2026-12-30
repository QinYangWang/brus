package osinput

import (
	"errors"
	"math"
	"runtime"
	"testing"
	"unicode/utf16"
)

func TestParseButton(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Button
	}{
		{"", Left},
		{"left", Left},
		{"RIGHT", Right},
		{" Middle ", Middle},
	} {
		got, err := ParseButton(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseButton(%q) = (%v, %v), want (%v, nil)", tc.in, got, err, tc.want)
		}
	}
	if _, err := ParseButton("thumb"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey, got %v", err)
	}
}

func TestParseMods(t *testing.T) {
	got, err := ParseMods([]string{"Shift", "Ctrl", "Option"})
	if err != nil {
		t.Fatal(err)
	}
	want := ModShift | ModCtrl | ModAlt
	if got != want {
		t.Fatalf("got %b, want %b", got, want)
	}
	if _, err := ParseMods([]string{"Hyper"}); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey, got %v", err)
	}
}

func TestParseKey(t *testing.T) {
	expectedCmdOrCtrl := ModCtrl
	if runtime.GOOS == "darwin" {
		expectedCmdOrCtrl = ModSuper
	}
	for _, tc := range []struct {
		in   string
		want KeySpec
	}{
		{"CmdOrCtrl+C", KeySpec{Key: "c", Mods: expectedCmdOrCtrl}},
		{"Ctrl+Shift+P", KeySpec{Key: "p", Mods: ModCtrl | ModShift}},
		{"Enter", KeySpec{Key: "return"}},
		{"Esc", KeySpec{Key: "escape"}},
		{"CmdOrCtrl++", KeySpec{Key: "+", Mods: expectedCmdOrCtrl}},
		{"+", KeySpec{Key: "+"}},
		{"f12", KeySpec{Key: "f12"}},
	} {
		got, err := ParseKey(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseKey(%q) = (%+v, %v), want (%+v, nil)", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "Shift", "Unknown+A", "NoSuchKey", "Ctrl+"} {
		if _, err := ParseKey(bad); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("ParseKey(%q) expected ErrInvalidKey, got %v", bad, err)
		}
	}
}

func TestDragPoints(t *testing.T) {
	pts := dragPoints(10, 20, 110, 70, 4)
	if len(pts) != 4 {
		t.Fatalf("got %d points, want 4", len(pts))
	}
	last := pts[len(pts)-1]
	if math.Abs(last[0]-110) > 1e-9 || math.Abs(last[1]-70) > 1e-9 {
		t.Fatalf("last point = %v, want [110 70]", last)
	}
	if len(dragPoints(0, 0, 10, 10, 0)) != 12 {
		t.Fatal("default step count should be 12")
	}
	if len(dragPoints(0, 0, 10, 10, 500)) != 100 {
		t.Fatal("step count should clamp to 100")
	}
}

func TestChunkUTF16PreservesSurrogatePairs(t *testing.T) {
	input := "1234567890123456789🚀你好世界🎉end"
	chunks := chunkUTF16(input, 20)
	var flat []uint16
	for _, ch := range chunks {
		if len(ch) > 20 {
			t.Fatalf("chunk len %d exceeds 20", len(ch))
		}
		last := ch[len(ch)-1]
		if last >= 0xD800 && last <= 0xDBFF {
			t.Fatalf("chunk ended with unpaired high surrogate: %x", last)
		}
		first := ch[0]
		if first >= 0xDC00 && first <= 0xDFFF {
			t.Fatalf("chunk started with unpaired low surrogate: %x", first)
		}
		flat = append(flat, ch...)
	}
	if got := string(utf16.Decode(flat)); got != input {
		t.Fatalf("round-trip mismatch: got %q, want %q", got, input)
	}
}
