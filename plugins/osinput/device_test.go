package osinput

import (
	"os"
	"testing"
)

func TestDeviceReadOnly(t *testing.T) {
	if os.Getenv("MYGO_OSINPUT") != "1" {
		t.Skip("set MYGO_OSINPUT=1 to run live OS input diagnostics")
	}
	t.Logf("access=%v", Access())
	w, h, err := MainDisplaySize()
	if err != nil {
		t.Fatal(err)
	}
	if w <= 0 || h <= 0 {
		t.Fatalf("invalid display size: %vx%v", w, h)
	}
	x, y, err := PointerPosition()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("display=%vx%v pointer=%v,%v", w, h, x, y)
}
