package assets

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

func TestRuntimeMarksHaveVisiblePixels(t *testing.T) {
	entries, _ := iconAssets.ReadDir("runtimeicons")
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".svg") && !strings.HasSuffix(name, ".png") {
			continue
		}
		t.Run(name, func(t *testing.T) {
			data, err := iconAssets.ReadFile("runtimeicons/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(name, ".png") {
				img, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				visible := 0
				bounds := img.Bounds()
				for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
					for x := bounds.Min.X; x < bounds.Max.X; x++ {
						if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
							visible++
						}
					}
				}
				if visible < 40 {
					t.Fatalf("raster mark is empty: %d visible pixels", visible)
				}
				return
			}
			data, err = nativeSVG(data)
			if err != nil {
				t.Fatal(err)
			}
			icon, err := oksvg.ReadReplacingCurrentColor(bytes.NewReader(data), "black", oksvg.StrictErrorMode)
			if err != nil {
				t.Fatal(err)
			}
			img := image.NewRGBA(image.Rect(0, 0, 48, 48))
			icon.SetTarget(0, 0, 48, 48)
			icon.Draw(rasterx.NewDasher(48, 48, rasterx.NewScannerGV(48, 48, img, img.Bounds())), 1)
			visible := 0
			for y := 0; y < 48; y++ {
				for x := 0; x < 48; x++ {
					if img.RGBAAt(x, y).A > 0 {
						visible++
					}
				}
			}
			if visible < 40 {
				t.Fatalf("mark is empty: %d visible pixels, %d paths", visible, len(icon.SVGPaths))
			}
		})
	}
}
