package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

var iconSizes = []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}

const (
	rtIcon      = 3
	rtGroupIcon = 14
	langENU     = 0x0409

	imageFileMachineAMD64 = 0x8664
	imageScnMemRead       = 0x40000000
	imageScnCntInitData   = 0x00000040
	imageRelAMD64Addr32NB = 0x0003
	imageSymClassStatic   = 3
)

type iconFrame struct {
	size   int
	img    *image.NRGBA
	data   []byte
	isPNG  bool
	planes uint16
	bpp    uint16
}

func main() {
	srcPath := filepath.Join("assets", "icon_source.png")
	icoPath := filepath.Join("assets", "appicon.ico")
	png512Path := filepath.Join("internal", "gui", "assets", "appicon_512.png")
	sysoPath := "resource_windows_amd64.syso"

	if err := generate(srcPath, icoPath, png512Path, sysoPath); err != nil {
		fmt.Fprintf(os.Stderr, "genicon failed: %v\n", err)
		os.Exit(1)
	}
	guiIcoPath := filepath.Join("internal", "gui", "assets", "appicon.ico")
	icoData, err := os.ReadFile(icoPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "genicon read ico failed: %v\n", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(guiIcoPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "genicon mkdir failed: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(guiIcoPath, icoData, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "genicon write gui ico failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Generated:\n  %s\n  %s\n  %s\n  %s\n", icoPath, guiIcoPath, png512Path, sysoPath)
}

func generate(srcPath, icoPath, png512Path, sysoPath string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open source: %w", err)
	}
	defer f.Close()

	srcImg, err := png.Decode(f)
	if err != nil {
		return fmt.Errorf("decode source png: %w", err)
	}

	squared := trimAndSquare(srcImg, 0.03)
	frames, err := buildIconFrames(squared)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(icoPath), 0o755); err != nil {
		return err
	}
	icoBytes := encodeICO(frames)
	if err := os.WriteFile(icoPath, icoBytes, 0o644); err != nil {
		return fmt.Errorf("write ico: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(png512Path), 0o755); err != nil {
		return err
	}
	img512 := resampleLanczos3(squared, 512)
	var png512Buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&png512Buf, img512); err != nil {
		return fmt.Errorf("encode 512 png: %w", err)
	}
	if err := os.WriteFile(png512Path, png512Buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write 512 png: %w", err)
	}

	sysoBytes := buildWindowsAMD64Syso(frames)
	if err := os.WriteFile(sysoPath, sysoBytes, 0o644); err != nil {
		return fmt.Errorf("write syso: %w", err)
	}
	return nil
}

// trimAndSquare crops transparent margins around alpha > 8 and centers the result
// inside a square transparent NRGBA canvas with a fractional margin per side.
func trimAndSquare(src image.Image, marginFrac float64) *image.NRGBA {
	b := src.Bounds()
	nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(nrgba, nrgba.Bounds(), src, b.Min, draw.Src)

	w, h := b.Dx(), b.Dy()
	minX, minY, maxX, maxY := w, h, -1, -1
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := nrgba.Pix[y*nrgba.Stride+x*4+3]
			if a > 8 {
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x > maxX {
					maxX = x
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX < minX {
		side := max(w, h)
		return image.NewNRGBA(image.Rect(0, 0, side, side))
	}

	cw := maxX - minX + 1
	ch := maxY - minY + 1
	contentSide := max(cw, ch)
	denom := 1.0 - 2.0*marginFrac
	if denom <= 0.1 {
		denom = 0.94
	}
	canvasSide := int(math.Ceil(float64(contentSide) / denom))
	if canvasSide < contentSide+2 {
		canvasSide = contentSide + 2
	}

	dst := image.NewNRGBA(image.Rect(0, 0, canvasSide, canvasSide))
	dstX := (canvasSide - cw) / 2
	dstY := (canvasSide - ch) / 2
	draw.Draw(dst, image.Rect(dstX, dstY, dstX+cw, dstY+ch), nrgba, image.Pt(minX, minY), draw.Src)
	return dst
}

func lanczos3(x float64) float64 {
	if x == 0 {
		return 1
	}
	ax := math.Abs(x)
	if ax >= 3 {
		return 0
	}
	px := math.Pi * x
	return (math.Sin(px) / px) * (math.Sin(px/3.0) / (px / 3.0))
}

// resampleLanczos3 performs premultiplied-alpha separable Lanczos-3 resampling
// to avoid dark fringes around transparent outlines.
func resampleLanczos3(src *image.NRGBA, dstSize int) *image.NRGBA {
	sw := src.Bounds().Dx()
	sh := src.Bounds().Dy()
	if dstSize < 1 {
		return image.NewNRGBA(image.Rect(0, 0, 0, 0))
	}

	// Premultiplied float64 buffer (R, G, B, A in [0, 1]).
	in := make([]float64, sw*sh*4)
	for y := 0; y < sh; y++ {
		rowOff := y * src.Stride
		for x := 0; x < sw; x++ {
			p := rowOff + x*4
			a := float64(src.Pix[p+3]) / 255.0
			i := (y*sw + x) * 4
			in[i+0] = (float64(src.Pix[p+0]) / 255.0) * a
			in[i+1] = (float64(src.Pix[p+1]) / 255.0) * a
			in[i+2] = (float64(src.Pix[p+2]) / 255.0) * a
			in[i+3] = a
		}
	}

	// Horizontal pass: sw x sh -> dstSize x sh.
	tmp := make([]float64, dstSize*sh*4)
	scaleX := float64(sw) / float64(dstSize)
	supportX := 3.0
	filterScaleX := 1.0
	if scaleX > 1.0 {
		supportX *= scaleX
		filterScaleX = scaleX
	}
	for dx := 0; dx < dstSize; dx++ {
		center := (float64(dx)+0.5)*scaleX - 0.5
		left := int(math.Floor(center - supportX))
		right := int(math.Ceil(center + supportX))
		if left < 0 {
			left = 0
		}
		if right >= sw {
			right = sw - 1
		}
		weights := make([]float64, right-left+1)
		sumW := 0.0
		for sx := left; sx <= right; sx++ {
			w := lanczos3((float64(sx) - center) / filterScaleX)
			weights[sx-left] = w
			sumW += w
		}
		if sumW != 0 {
			inv := 1.0 / sumW
			for i := range weights {
				weights[i] *= inv
			}
		}
		for y := 0; y < sh; y++ {
			var r, g, b, a float64
			for sx := left; sx <= right; sx++ {
				w := weights[sx-left]
				si := (y*sw + sx) * 4
				r += in[si+0] * w
				g += in[si+1] * w
				b += in[si+2] * w
				a += in[si+3] * w
			}
			ti := (y*dstSize + dx) * 4
			tmp[ti+0] = r
			tmp[ti+1] = g
			tmp[ti+2] = b
			tmp[ti+3] = a
		}
	}

	// Vertical pass: dstSize x sh -> dstSize x dstSize.
	dst := image.NewNRGBA(image.Rect(0, 0, dstSize, dstSize))
	scaleY := float64(sh) / float64(dstSize)
	supportY := 3.0
	filterScaleY := 1.0
	if scaleY > 1.0 {
		supportY *= scaleY
		filterScaleY = scaleY
	}
	for dy := 0; dy < dstSize; dy++ {
		center := (float64(dy)+0.5)*scaleY - 0.5
		top := int(math.Floor(center - supportY))
		bottom := int(math.Ceil(center + supportY))
		if top < 0 {
			top = 0
		}
		if bottom >= sh {
			bottom = sh - 1
		}
		weights := make([]float64, bottom-top+1)
		sumW := 0.0
		for sy := top; sy <= bottom; sy++ {
			w := lanczos3((float64(sy) - center) / filterScaleY)
			weights[sy-top] = w
			sumW += w
		}
		if sumW != 0 {
			inv := 1.0 / sumW
			for i := range weights {
				weights[i] *= inv
			}
		}
		for x := 0; x < dstSize; x++ {
			var r, g, b, a float64
			for sy := top; sy <= bottom; sy++ {
				w := weights[sy-top]
				ti := (sy*dstSize + x) * 4
				r += tmp[ti+0] * w
				g += tmp[ti+1] * w
				b += tmp[ti+2] * w
				a += tmp[ti+3] * w
			}
			a = clamp01(a)
			var sr, sg, sb float64
			if a > 1e-6 {
				sr = clamp01(r / a)
				sg = clamp01(g / a)
				sb = clamp01(b / a)
			}
			di := dy*dst.Stride + x*4
			dst.Pix[di+0] = uint8(math.Round(sr * 255.0))
			dst.Pix[di+1] = uint8(math.Round(sg * 255.0))
			dst.Pix[di+2] = uint8(math.Round(sb * 255.0))
			dst.Pix[di+3] = uint8(math.Round(a * 255.0))
		}
	}
	return dst
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func buildIconFrames(squared *image.NRGBA) ([]iconFrame, error) {
	frames := make([]iconFrame, 0, len(iconSizes))
	for _, sz := range iconSizes {
		img := resampleLanczos3(squared, sz)
		if sz >= 256 {
			var buf bytes.Buffer
			enc := png.Encoder{CompressionLevel: png.BestCompression}
			if err := enc.Encode(&buf, img); err != nil {
				return nil, fmt.Errorf("encode %d png: %w", sz, err)
			}
			frames = append(frames, iconFrame{
				size:   sz,
				img:    img,
				data:   buf.Bytes(),
				isPNG:  true,
				planes: 1,
				bpp:    32,
			})
		} else {
			frames = append(frames, iconFrame{
				size:   sz,
				img:    img,
				data:   encodeDIB32(img),
				isPNG:  false,
				planes: 1,
				bpp:    32,
			})
		}
	}
	return frames, nil
}

// encodeDIB32 encodes a square NRGBA image as a 32-bit BI_RGB BITMAPINFOHEADER
// followed by bottom-up BGRA XOR pixels and a 4-byte-aligned 1bpp AND mask.
func encodeDIB32(img *image.NRGBA) []byte {
	sz := img.Bounds().Dx()
	andRowBytes := ((sz + 31) / 32) * 4
	xorBytes := sz * sz * 4
	andBytes := andRowBytes * sz
	total := 40 + xorBytes + andBytes

	buf := make([]byte, total)
	binary.LittleEndian.PutUint32(buf[0:4], 40)            // biSize
	binary.LittleEndian.PutUint32(buf[4:8], uint32(sz))    // biWidth
	binary.LittleEndian.PutUint32(buf[8:12], uint32(sz*2)) // biHeight (XOR + AND)
	binary.LittleEndian.PutUint16(buf[12:14], 1)           // biPlanes
	binary.LittleEndian.PutUint16(buf[14:16], 32)          // biBitCount
	binary.LittleEndian.PutUint32(buf[16:20], 0)           // biCompression = BI_RGB
	binary.LittleEndian.PutUint32(buf[20:24], uint32(xorBytes+andBytes))

	xorOff := 40
	andOff := 40 + xorBytes
	for y := 0; y < sz; y++ {
		srcY := sz - 1 - y // bottom-up
		dstRow := xorOff + y*sz*4
		maskRow := andOff + y*andRowBytes
		for x := 0; x < sz; x++ {
			sp := srcY*img.Stride + x*4
			r := img.Pix[sp+0]
			g := img.Pix[sp+1]
			b := img.Pix[sp+2]
			a := img.Pix[sp+3]

			dp := dstRow + x*4
			buf[dp+0] = b
			buf[dp+1] = g
			buf[dp+2] = r
			buf[dp+3] = a

			if a == 0 {
				byteIdx := maskRow + x/8
				bit := uint8(0x80 >> (x % 8))
				buf[byteIdx] |= bit
			}
		}
	}
	return buf
}

func encodeICO(frames []iconFrame) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))           // idReserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))           // idType = ICON
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(frames))) // idCount

	offset := uint32(6 + 16*len(frames))
	for _, fr := range frames {
		w := uint8(fr.size)
		h := uint8(fr.size)
		if fr.size >= 256 {
			w, h = 0, 0
		}
		buf.WriteByte(w)
		buf.WriteByte(h)
		buf.WriteByte(0) // bColorCount
		buf.WriteByte(0) // bReserved
		_ = binary.Write(&buf, binary.LittleEndian, fr.planes)
		_ = binary.Write(&buf, binary.LittleEndian, fr.bpp)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(fr.data)))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(fr.data))
	}
	for _, fr := range frames {
		buf.Write(fr.data)
	}
	return buf.Bytes()
}

func encodeGroupIcon(frames []iconFrame) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))           // idReserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))           // idType = ICON
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(frames))) // idCount
	for i, fr := range frames {
		w := uint8(fr.size)
		h := uint8(fr.size)
		if fr.size >= 256 {
			w, h = 0, 0
		}
		buf.WriteByte(w)
		buf.WriteByte(h)
		buf.WriteByte(0) // bColorCount
		buf.WriteByte(0) // bReserved
		_ = binary.Write(&buf, binary.LittleEndian, fr.planes)
		_ = binary.Write(&buf, binary.LittleEndian, fr.bpp)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(fr.data)))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(i+1)) // nID matches RT_ICON id
	}
	return buf.Bytes()
}

// buildWindowsAMD64Syso builds a PE/COFF object file containing a single .rsrc
// section with RT_ICON (1..N) and RT_GROUP_ICON (1) for Go's Windows amd64 linker.
func buildWindowsAMD64Syso(frames []iconFrame) []byte {
	rsrc, relocOffsets := buildRsrcSection(frames)

	const (
		coffHeaderSize = 20
		secHeaderSize  = 40
		relocSize      = 10
		symSize        = 18
	)

	rawDataPtr := uint32(coffHeaderSize + secHeaderSize)
	relocPtr := rawDataPtr + uint32(len(rsrc))
	symTablePtr := relocPtr + uint32(len(relocOffsets)*relocSize)

	var out bytes.Buffer

	// IMAGE_FILE_HEADER (20 bytes)
	_ = binary.Write(&out, binary.LittleEndian, uint16(imageFileMachineAMD64))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))   // NumberOfSections
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))   // TimeDateStamp
	_ = binary.Write(&out, binary.LittleEndian, symTablePtr) // PointerToSymbolTable
	_ = binary.Write(&out, binary.LittleEndian, uint32(1))   // NumberOfSymbols
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))   // SizeOfOptionalHeader
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))   // Characteristics

	// IMAGE_SECTION_HEADER ".rsrc" (40 bytes)
	var secName [8]byte
	copy(secName[:], ".rsrc")
	out.Write(secName[:])
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))                 // VirtualSize
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))                 // VirtualAddress
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(rsrc)))         // SizeOfRawData
	_ = binary.Write(&out, binary.LittleEndian, rawDataPtr)                // PointerToRawData
	_ = binary.Write(&out, binary.LittleEndian, relocPtr)                  // PointerToRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint32(0))                 // PointerToLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(relocOffsets))) // NumberOfRelocations
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))                 // NumberOfLinenumbers
	_ = binary.Write(&out, binary.LittleEndian, uint32(imageScnCntInitData|imageScnMemRead))

	// Section raw data
	out.Write(rsrc)

	// Relocations (IMAGE_REL_AMD64_ADDR32NB pointing to symbol 0 ".rsrc")
	for _, off := range relocOffsets {
		_ = binary.Write(&out, binary.LittleEndian, off)
		_ = binary.Write(&out, binary.LittleEndian, uint32(0)) // SymbolTableIndex = 0
		_ = binary.Write(&out, binary.LittleEndian, uint16(imageRelAMD64Addr32NB))
	}

	// Symbol table: single static symbol ".rsrc"
	out.Write(secName[:])
	_ = binary.Write(&out, binary.LittleEndian, uint32(0)) // Value
	_ = binary.Write(&out, binary.LittleEndian, int16(1))  // SectionNumber = 1 (.rsrc)
	_ = binary.Write(&out, binary.LittleEndian, uint16(0)) // Type
	out.WriteByte(imageSymClassStatic)                     // StorageClass
	out.WriteByte(0)                                       // NumberOfAuxSymbols

	// Empty COFF string table (4-byte size = 4)
	_ = binary.Write(&out, binary.LittleEndian, uint32(4))

	return out.Bytes()
}

func align8(n int) int {
	return (n + 7) &^ 7
}

func buildRsrcSection(frames []iconFrame) ([]byte, []uint32) {
	nIcons := len(frames)
	groupData := encodeGroupIcon(frames)

	// Directory layout offsets inside .rsrc:
	// Root dir: 16 + 2*8 = 32 bytes (types 3=RT_ICON, 14=RT_GROUP_ICON sorted ascending)
	const rootOff = 0
	const dirSize = 16
	const entrySize = 8
	const dataEntrySize = 16

	rootSize := dirSize + 2*entrySize
	iconTypeDirOff := rootOff + rootSize
	iconTypeDirSize := dirSize + nIcons*entrySize

	groupTypeDirOff := iconTypeDirOff + iconTypeDirSize
	groupTypeDirSize := dirSize + 1*entrySize

	// Language directories (1 lang entry each): nIcons for RT_ICON + 1 for RT_GROUP_ICON
	langDirSize := dirSize + entrySize
	iconLangDirOff := make([]int, nIcons)
	cur := groupTypeDirOff + groupTypeDirSize
	for i := 0; i < nIcons; i++ {
		iconLangDirOff[i] = cur
		cur += langDirSize
	}
	groupLangDirOff := cur
	cur += langDirSize

	// IMAGE_RESOURCE_DATA_ENTRY structs
	iconDataEntryOff := make([]int, nIcons)
	for i := 0; i < nIcons; i++ {
		iconDataEntryOff[i] = cur
		cur += dataEntrySize
	}
	groupDataEntryOff := cur
	cur += dataEntrySize

	// Raw payload data (8-byte aligned)
	cur = align8(cur)
	iconPayloadOff := make([]int, nIcons)
	for i, fr := range frames {
		iconPayloadOff[i] = cur
		cur = align8(cur + len(fr.data))
	}
	groupPayloadOff := cur
	cur = align8(cur + len(groupData))

	rsrc := make([]byte, cur)
	var relocs []uint32

	writeDirHeader := func(off int, numID uint16) {
		// Characteristics, TimeDateStamp, MajorVersion, MinorVersion = 0
		binary.LittleEndian.PutUint16(rsrc[off+12:off+14], 0)     // NumberOfNamedEntries
		binary.LittleEndian.PutUint16(rsrc[off+14:off+16], numID) // NumberOfIdEntries
	}
	writeDirEntry := func(off int, id uint32, targetOff int, isSubdir bool) {
		binary.LittleEndian.PutUint32(rsrc[off:off+4], id)
		v := uint32(targetOff)
		if isSubdir {
			v |= 0x80000000
		}
		binary.LittleEndian.PutUint32(rsrc[off+4:off+8], v)
	}
	writeDataEntry := func(off int, payloadOff int, payloadSize int) {
		// OffsetToData holds the section-relative offset; IMAGE_REL_AMD64_ADDR32NB converts it to RVA.
		binary.LittleEndian.PutUint32(rsrc[off:off+4], uint32(payloadOff))
		binary.LittleEndian.PutUint32(rsrc[off+4:off+8], uint32(payloadSize))
		// CodePage = 0, Reserved = 0
		relocs = append(relocs, uint32(off))
	}

	// Root directory: RT_ICON (3) then RT_GROUP_ICON (14)
	writeDirHeader(rootOff, 2)
	writeDirEntry(rootOff+dirSize+0*entrySize, rtIcon, iconTypeDirOff, true)
	writeDirEntry(rootOff+dirSize+1*entrySize, rtGroupIcon, groupTypeDirOff, true)

	// RT_ICON directory: IDs 1..N sorted ascending
	writeDirHeader(iconTypeDirOff, uint16(nIcons))
	for i := 0; i < nIcons; i++ {
		writeDirEntry(iconTypeDirOff+dirSize+i*entrySize, uint32(i+1), iconLangDirOff[i], true)
		writeDirHeader(iconLangDirOff[i], 1)
		writeDirEntry(iconLangDirOff[i]+dirSize, langENU, iconDataEntryOff[i], false)
		writeDataEntry(iconDataEntryOff[i], iconPayloadOff[i], len(frames[i].data))
		copy(rsrc[iconPayloadOff[i]:], frames[i].data)
	}

	// RT_GROUP_ICON directory: ID 1
	writeDirHeader(groupTypeDirOff, 1)
	writeDirEntry(groupTypeDirOff+dirSize, 1, groupLangDirOff, true)
	writeDirHeader(groupLangDirOff, 1)
	writeDirEntry(groupLangDirOff+dirSize, langENU, groupDataEntryOff, false)
	writeDataEntry(groupDataEntryOff, groupPayloadOff, len(groupData))
	copy(rsrc[groupPayloadOff:], groupData)

	return rsrc, relocs
}
