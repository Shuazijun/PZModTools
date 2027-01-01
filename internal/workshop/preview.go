package workshop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
)

const DefaultPreviewSize = 512

// GenerateDefaultPreview creates a clean 512x512 PNG suitable for Steam Workshop.
func GenerateDefaultPreview(dstPath string, title string) error {
	_ = title // Pure-Go PNG without bundling a font; crisp dark geometric emblem.
	const size = DefaultPreviewSize
	img := image.NewRGBA(image.Rect(0, 0, size, size))

	// Subtle slate gradient background with a crisp accent border and corner badge.
	for y := 0; y < size; y++ {
		t := float64(y) / float64(size-1)
		r := uint8(24 + t*14)
		g := uint8(30 + t*18)
		b := uint8(38 + t*22)
		for x := 0; x < size; x++ {
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}

	// Outer accent frame
	accent := color.RGBA{R: 224, G: 92, B: 62, A: 255}
	for y := 24; y < size-24; y++ {
		for x := 24; x < size-24; x++ {
			edge := x < 30 || x >= size-30 || y < 30 || y >= size-30
			if edge {
				img.SetRGBA(x, y, accent)
			}
		}
	}

	// Subtle diagonal stripe motif in center panel
	stripe := color.RGBA{R: 48, G: 58, B: 70, A: 255}
	for y := 64; y < size-64; y++ {
		for x := 64; x < size-64; x++ {
			if (x+y)%48 < 6 {
				img.SetRGBA(x, y, stripe)
			}
		}
	}

	// Center geometric diamond badge
	cx, cy := size/2, size/2
	badgeFill := color.RGBA{R: 224, G: 92, B: 62, A: 255}
	badgeInner := color.RGBA{R: 28, G: 34, B: 44, A: 255}
	for y := cy - 110; y <= cy+110; y++ {
		for x := cx - 110; x <= cx+110; x++ {
			dx := absInt(x - cx)
			dy := absInt(y - cy)
			d := dx + dy
			if d <= 105 && d >= 88 {
				img.SetRGBA(x, y, badgeFill)
			} else if d < 88 {
				img.SetRGBA(x, y, badgeInner)
			}
		}
	}

	// Clean "PZ" stylized geometric bars inside the diamond (no font dependency)
	fg := color.RGBA{R: 242, G: 244, B: 248, A: 255}
	drawRect(img, cx-48, cy-36, 12, 72, fg) // P stem
	drawRect(img, cx-48, cy-36, 36, 12, fg) // P top
	drawRect(img, cx-48, cy-4, 36, 12, fg)  // P mid
	drawRect(img, cx-24, cy-36, 12, 44, fg) // P loop

	drawRect(img, cx+8, cy-36, 40, 12, fg) // Z top
	drawRect(img, cx+8, cy+24, 40, 12, fg) // Z bottom
	for y := cy - 24; y < cy+24; y++ {     // Z diagonal
		frac := float64(y-(cy-24)) / 48.0
		xStart := cx + 36 - int(frac*28)
		drawRect(img, xStart, y, 12, 1, fg)
	}

	return writePNGChecked(dstPath, img)
}

// ConvertToPreview decodes a PNG or JPEG image, center-crops it to a square,
// scales it to 512x512 via bilinear interpolation, and writes a validated PNG.
func ConvertToPreview(srcPath, dstPath string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		return fmt.Errorf("failed to decode image %s: %w", srcPath, err)
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return fmt.Errorf("empty image %s", srcPath)
	}

	// Center square crop bounds.
	side := w
	if h < side {
		side = h
	}
	offX := b.Min.X + (w-side)/2
	offY := b.Min.Y + (h-side)/2

	dst := image.NewRGBA(image.Rect(0, 0, DefaultPreviewSize, DefaultPreviewSize))
	scale := float64(side) / float64(DefaultPreviewSize)
	for dy := 0; dy < DefaultPreviewSize; dy++ {
		sy := float64(offY) + (float64(dy)+0.5)*scale - 0.5
		if sy < float64(offY) {
			sy = float64(offY)
		}
		if sy > float64(offY+side-1) {
			sy = float64(offY + side - 1)
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= offY+side {
			y1 = y0
		}
		wy := sy - float64(y0)

		for dx := 0; dx < DefaultPreviewSize; dx++ {
			sx := float64(offX) + (float64(dx)+0.5)*scale - 0.5
			if sx < float64(offX) {
				sx = float64(offX)
			}
			if sx > float64(offX+side-1) {
				sx = float64(offX + side - 1)
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 >= offX+side {
				x1 = x0
			}
			wx := sx - float64(x0)

			c00 := color.NRGBAModel.Convert(src.At(x0, y0)).(color.NRGBA)
			c10 := color.NRGBAModel.Convert(src.At(x1, y0)).(color.NRGBA)
			c01 := color.NRGBAModel.Convert(src.At(x0, y1)).(color.NRGBA)
			c11 := color.NRGBAModel.Convert(src.At(x1, y1)).(color.NRGBA)

			r := bilerp(c00.R, c10.R, c01.R, c11.R, wx, wy)
			g := bilerp(c00.G, c10.G, c01.G, c11.G, wx, wy)
			bl := bilerp(c00.B, c10.B, c01.B, c11.B, wx, wy)
			a := bilerp(c00.A, c10.A, c01.A, c11.A, wx, wy)
			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8(uint16(r) * uint16(a) / 255),
				G: uint8(uint16(g) * uint16(a) / 255),
				B: uint8(uint16(bl) * uint16(a) / 255),
				A: a,
			})
		}
	}

	return writePNGChecked(dstPath, dst)
}

func writePNGChecked(dstPath string, img *image.RGBA) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return err
	}
	if int64(buf.Len()) > MaxPreviewBytes {
		return fmt.Errorf("encoded preview exceeds %d bytes (%d bytes)", MaxPreviewBytes, buf.Len())
	}
	return os.WriteFile(dstPath, buf.Bytes(), 0o644)
}

func bilerp(v00, v10, v01, v11 uint8, wx, wy float64) uint8 {
	top := float64(v00)*(1-wx) + float64(v10)*wx
	bot := float64(v01)*(1-wx) + float64(v11)*wx
	v := top*(1-wy) + bot*wy
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func drawRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			img.SetRGBA(xx, yy, c)
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
