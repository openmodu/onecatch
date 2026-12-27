package main

import (
	"image/png"
	"os"
	"testing"
)

func TestLinuxIconCorners(t *testing.T) {
	f, err := os.Open("../keel/linux.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	// Probe inside the plate's bounding box, where the old black wedges
	// were visible even though the outer canvas was transparent.
	for _, x := range []int{60, 451} {
		for _, y := range []int{60, 451} {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				t.Errorf("opaque corner at %d,%d", x, y)
			}
		}
		if _, _, _, a := img.At(x, 256).RGBA(); a != 0xffff {
			t.Errorf("missing plate edge at %d", x)
		}
	}
}
