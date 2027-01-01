package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateIconAndSyso(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "src.png")
	icoPath := filepath.Join(dir, "out.ico")
	png512Path := filepath.Join(dir, "out_512.png")
	sysoPath := filepath.Join(dir, "out.syso")

	// Create a 256x287 transparent test image with an opaque circle/box inside.
	src := image.NewNRGBA(image.Rect(0, 0, 256, 287))
	for y := 40; y < 240; y++ {
		for x := 30; x < 226; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 230, G: 140, B: 40, A: 255})
		}
	}
	f, err := os.Create(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, src); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	if err := generate(srcPath, icoPath, png512Path, sysoPath); err != nil {
		t.Fatalf("generate failed: %v", err)
	}

	// Verify 512x512 PNG has transparent corners and opaque center.
	raw512, err := os.ReadFile(png512Path)
	if err != nil {
		t.Fatal(err)
	}
	img512, err := png.Decode(bytes.NewReader(raw512))
	if err != nil {
		t.Fatal(err)
	}
	if img512.Bounds().Dx() != 512 || img512.Bounds().Dy() != 512 {
		t.Fatalf("expected 512x512, got %v", img512.Bounds())
	}
	if _, _, _, a := img512.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("expected transparent corner, got alpha=%d", a)
	}
	if _, _, _, a := img512.At(256, 256).RGBA(); a == 0 {
		t.Fatalf("expected opaque center")
	}

	// Verify ICO structure.
	ico, err := os.ReadFile(icoPath)
	if err != nil {
		t.Fatal(err)
	}
	if count := binary.LittleEndian.Uint16(ico[4:6]); count != uint16(len(iconSizes)) {
		t.Fatalf("ico count = %d, want %d", count, len(iconSizes))
	}
	for i, sz := range iconSizes {
		ent := ico[6+i*16 : 6+(i+1)*16]
		off := binary.LittleEndian.Uint32(ent[12:16])
		dataLen := binary.LittleEndian.Uint32(ent[8:12])
		payload := ico[off : off+dataLen]
		if sz == 256 {
			if ent[0] != 0 || ent[1] != 0 {
				t.Fatalf("256px entry width/height must be 0, got %d,%d", ent[0], ent[1])
			}
			if !bytes.HasPrefix(payload, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
				t.Fatalf("256px frame is not PNG")
			}
		} else {
			if int(ent[0]) != sz || int(ent[1]) != sz {
				t.Fatalf("entry %d size = %d,%d want %d", i, ent[0], ent[1], sz)
			}
			biSize := binary.LittleEndian.Uint32(payload[0:4])
			biHeight := binary.LittleEndian.Uint32(payload[8:12])
			biBPP := binary.LittleEndian.Uint16(payload[14:16])
			if biSize != 40 || biHeight != uint32(sz*2) || biBPP != 32 {
				t.Fatalf("bad DIB header for %dpx: size=%d height=%d bpp=%d", sz, biSize, biHeight, biBPP)
			}
		}
	}

	// Verify COFF .syso header and relocation count.
	syso, err := os.ReadFile(sysoPath)
	if err != nil {
		t.Fatal(err)
	}
	if machine := binary.LittleEndian.Uint16(syso[0:2]); machine != imageFileMachineAMD64 {
		t.Fatalf("machine = %#x, want %#x", machine, imageFileMachineAMD64)
	}
	if nSec := binary.LittleEndian.Uint16(syso[2:4]); nSec != 1 {
		t.Fatalf("sections = %d, want 1", nSec)
	}
	if name := string(bytes.TrimRight(syso[20:28], "\x00")); name != ".rsrc" {
		t.Fatalf("section name = %q, want .rsrc", name)
	}
	wantRelocs := uint16(len(iconSizes) + 1)
	if nReloc := binary.LittleEndian.Uint16(syso[52:54]); nReloc != wantRelocs {
		t.Fatalf("relocs = %d, want %d", nReloc, wantRelocs)
	}
}
