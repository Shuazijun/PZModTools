package gui

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/vivaui/viva/gfx"
)

// loadPreviewBitmapFile decodes a local PNG/JPEG image into an immutable
// premultiplied BGRA gfx.Bitmap ready for Viva GPU/CPU rendering.
func loadPreviewBitmapFile(path string, id uint64) (gfx.Bitmap, error) {
	f, err := os.Open(path)
	if err != nil {
		return gfx.Bitmap{}, err
	}
	defer func() { _ = f.Close() }()

	img, _, err := image.Decode(f)
	if err != nil {
		return gfx.Bitmap{}, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || int64(w)*int64(h) > 4096*4096 {
		return gfx.Bitmap{}, fmt.Errorf("invalid image dimensions: %dx%d", w, h)
	}

	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		rowOff := y * w * 4
		for x := 0; x < w; x++ {
			r16, g16, b16, a16 := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			off := rowOff + x*4
			pix[off+0] = uint8(b16 >> 8)
			pix[off+1] = uint8(g16 >> 8)
			pix[off+2] = uint8(r16 >> 8)
			pix[off+3] = uint8(a16 >> 8)
		}
	}

	return gfx.Bitmap{
		Pix:     pix,
		Width:   w,
		Height:  h,
		Stride:  w * 4,
		ID:      id,
		Version: 1,
	}, nil
}

// openBrowserURL opens an http/https URL in the user's default system browser.
func openBrowserURL(rawURL string) error {
	u := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return fmt.Errorf("unsupported URL scheme: %q", u)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	case "darwin":
		cmd = exec.Command("open", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	return cmd.Start()
}
