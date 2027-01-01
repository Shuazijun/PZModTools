package gui

import (
	"bytes"
	_ "embed"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/app"
)

//go:embed assets/appicon_512.png
var embeddedAppIconPNG []byte

//go:embed assets/appicon.ico
var embeddedAppIconICO []byte

// ensurePersistentIconFile writes the embedded multi-resolution .ico file to a
// persistent per-user cache location so Windows taskbar grouping and newly pinned
// shortcuts receive a valid ".ico,0" PKEY_AppUserModel_RelaunchIconResource path.
func ensurePersistentIconFile() string {
	if len(embeddedAppIconICO) == 0 {
		return ""
	}
	var candidates []string
	if baseDir, err := os.UserCacheDir(); err == nil && baseDir != "" {
		candidates = append(candidates, baseDir)
	}
	if tmpDir := os.TempDir(); tmpDir != "" {
		candidates = append(candidates, tmpDir)
	}
	for _, baseDir := range candidates {
		target := filepath.Clean(filepath.Join(baseDir, "PZModTools", "appicon.ico"))
		if existing, err := os.ReadFile(target); err == nil && bytes.Equal(existing, embeddedAppIconICO) {
			return target
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			continue
		}
		if err := os.WriteFile(target, embeddedAppIconICO, 0o644); err != nil {
			continue
		}
		return target
	}
	return ""
}

// loadWindowIcon decodes the embedded 512x512 straight-RGBA icon and points
// ResourcePath at the persisted multi-resolution .ico file required by Viva's
// Windows taskbar property publisher.
func loadWindowIcon() app.WindowIcon {
	img, err := png.Decode(bytes.NewReader(embeddedAppIconPNG))
	if err != nil {
		return app.WindowIcon{}
	}
	b := img.Bounds()
	side := b.Dx()
	if side <= 0 || side != b.Dy() {
		return app.WindowIcon{}
	}
	nrgba, ok := img.(*image.NRGBA)
	if !ok || nrgba.Stride != side*4 || nrgba.Rect.Min.X != 0 || nrgba.Rect.Min.Y != 0 {
		dst := image.NewNRGBA(image.Rect(0, 0, side, side))
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
		nrgba = dst
	}
	return app.WindowIcon{
		Size:         side,
		RGBA:         nrgba.Pix,
		ResourcePath: ensurePersistentIconFile(),
	}
}
