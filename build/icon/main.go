// Command icon generates the runtime icon from the full-resolution package artwork.
package main

import (
	"flag"
	"image"
	"image/png"
	"log"
	"math"
	"os"

	"golang.org/x/image/draw"
)

func main() {
	icns := flag.String("optimize-icns", "", "losslessly recompress PNG representations in an ICNS file")
	flag.Parse()
	if *icns != "" {
		if err := optimizeICNSFile(*icns); err != nil {
			log.Fatal(err)
		}
		return
	}

	source, err := os.Open("build/keel/appicon.png")
	if err != nil {
		log.Fatal(err)
	}
	original, err := png.Decode(source)
	source.Close()
	if err != nil {
		log.Fatal(err)
	}
	// 512px covers the runtime Dock/taskbar icon and the 22dp in-app logo.
	resized := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	draw.CatmullRom.Scale(resized, resized.Bounds(), original, original.Bounds(), draw.Src, nil)
	clipCorners(resized)
	writeIcon("internal/app/keel/appicon.png", resized)

	// A platform override is a finished icon. Match Keel's Linux plate
	// (104/128 of the canvas), without applying its smaller corner radius.
	linux := image.NewNRGBA(resized.Bounds())
	draw.CatmullRom.Scale(linux, linux.Bounds().Inset(48), resized, resized.Bounds(), draw.Src, nil)
	writeIcon("build/keel/linux.png", linux)
	// Android masks the central 72dp of a 108dp adaptive icon. Keep the
	// diagonal tips inside the circular mask and extend the dark background.
	android := image.NewNRGBA(resized.Bounds())
	draw.Draw(android, android.Bounds(), image.NewUniform(resized.At(256, 48)), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(android, android.Bounds().Inset(112), resized, resized.Bounds(), draw.Over, nil)
	writeIcon("build/keel/android.png", android)
}

// The source artwork has opaque black outside its painted rounded rectangle.
// Clip just inside the painted edge, with one pixel of antialiasing.
func clipCorners(img *image.NRGBA) {
	size := img.Bounds().Dx()
	radius := 0.18 * float64(size)
	for y := range size {
		dy := radius - float64(min(y, size-1-y)) - 0.5
		if dy <= 0 {
			continue
		}
		for x := range size {
			dx := radius - float64(min(x, size-1-x)) - 0.5
			if dx <= 0 {
				continue
			}
			coverage := min(1, max(0, radius+0.5-math.Hypot(dx, dy)))
			c := img.NRGBAAt(x, y)
			c.A = uint8(math.Round(float64(c.A) * coverage))
			img.SetNRGBA(x, y, c)
		}
	}
}

func writeIcon(path string, img image.Image) {
	output, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	if err := encoder.Encode(output, img); err != nil {
		output.Close()
		log.Fatal(err)
	}
	if err := output.Close(); err != nil {
		log.Fatal(err)
	}
}
