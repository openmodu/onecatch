package main

import (
	"image/png"
	"math"
	"os"
	"testing"
)

func TestAndroidIconSafeZone(t *testing.T) {
	f, err := os.Open("../keel/android.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	size := img.Bounds().Dx()
	center := float64(size) / 2
	// Android guarantees a 66dp circle within the 108dp adaptive canvas.
	radius := float64(size) * 33 / 108
	var markPixels int
	for y := range size {
		for x := range size {
			_, g, _, a := img.At(x, y).RGBA()
			if a != 0xffff {
				t.Fatalf("transparent background at %d,%d", x, y)
			}
			if g < 0x8000 {
				continue
			}
			markPixels++
			if math.Hypot(float64(x)+0.5-center, float64(y)+0.5-center) > radius {
				t.Fatalf("logo outside safe zone at %d,%d", x, y)
			}
		}
	}
	if markPixels == 0 {
		t.Fatal("missing logo")
	}
}
