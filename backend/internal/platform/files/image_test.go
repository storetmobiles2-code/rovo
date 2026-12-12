// SPDX-License-Identifier: Apache-2.0

package files

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func testImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	return img
}

// JPEG returns a w×h JPEG with an EXIF segment (holding a fake GPS marker) after SOI.
func JPEGWithEXIF(t testing.TB, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, testImage(w, h), nil); err != nil {
		t.Fatal(err)
	}
	payload := []byte("Exif\x00\x00GPS-17.3850N-78.4867E")
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	out := append([]byte{}, buf.Bytes()[:2]...)
	out = append(out, seg...)
	out = append(out, payload...)
	return append(out, buf.Bytes()[2:]...)
}

func PNG(t testing.TB, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, testImage(w, h)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSniff(t *testing.T) {
	cases := map[string][]byte{
		TypeJPEG: JPEGWithEXIF(t, 40, 40),
		TypePNG:  PNG(t, 40, 40),
		TypeWebP: []byte("RIFF\x00\x00\x00\x00WEBPVP8 "),
		"":       []byte("%PDF-1.7\n"),
	}
	for want, b := range cases {
		if got := sniff(b); got != want {
			t.Errorf("sniff = %q, want %q", got, want)
		}
	}
}

func TestWebPDimensions(t *testing.T) {
	hdr := func(chunk string, body []byte) []byte {
		b := append([]byte("RIFF\x00\x00\x00\x00WEBP"+chunk+"\x00\x00\x00\x00"), body...)
		return append(b, make([]byte, 30)...)
	}
	// Lossy: frame tag, start code, then 14-bit width and height.
	lossy := hdr("VP8 ", []byte{0, 0, 0, 0x9d, 0x01, 0x2a, 0x20, 0x03, 0x58, 0x02})
	// Lossless: signature 0x2f, then (w-1) and (h-1) packed in 14 bits each.
	bits := uint32(799) | uint32(599)<<14
	lossless := hdr("VP8L", []byte{0x2f, byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)})
	// Extended: flags and reserved, then 24-bit (w-1) and (h-1).
	ext := hdr("VP8X", []byte{0, 0, 0, 0, 0x1f, 0x03, 0, 0x57, 0x02, 0})
	for name, b := range map[string][]byte{"lossy": lossy, "lossless": lossless, "extended": ext} {
		w, h, err := webpDimensions(b)
		if err != nil || w != 800 || h != 600 {
			t.Errorf("%s: %d×%d %v, want 800×600", name, w, h, err)
		}
	}
	if _, _, err := webpDimensions(hdr("VP8 ", []byte{0, 0, 0, 1, 2, 3})); err == nil {
		t.Error("bad VP8 start code was accepted")
	}
}

func TestCheckImage(t *testing.T) {
	ok := JPEGWithEXIF(t, 64, 48)
	if w, h, reason := checkImage(TypeJPEG, ok); reason != "" || w != 64 || h != 48 {
		t.Fatalf("good image: %d×%d %q", w, h, reason)
	}
	if _, _, reason := checkImage(TypePNG, ok); reason != RejectTypeMismatch {
		t.Fatalf("JPEG declared as PNG: %q", reason)
	}
	if _, _, reason := checkImage(TypeJPEG, []byte("%PDF-1.7 not an image")); reason != RejectTypeMismatch {
		t.Fatalf("PDF: %q", reason)
	}
	if _, _, reason := checkImage(TypePNG, PNG(t, 10, 10)); reason != RejectTooSmall {
		t.Fatalf("tiny image: %q", reason)
	}
	// A PNG header claiming 20000×20000 is refused from the header alone.
	bomb := PNG(t, 40, 40)
	binary.BigEndian.PutUint32(bomb[16:], 20000)
	binary.BigEndian.PutUint32(bomb[20:], 20000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29])) // IHDR CRC
	if _, _, reason := checkImage(TypePNG, bomb); reason != RejectTooManyPixels {
		t.Fatalf("pixel bomb: %q", reason)
	}
	if _, _, reason := checkImage(TypeJPEG, ok[:40]); reason != RejectUnreadable {
		t.Fatalf("truncated image: %q", reason)
	}
}

func TestReencodeStripsMetadataAndTrailingData(t *testing.T) {
	src := append(JPEGWithEXIF(t, 64, 64), []byte("<script>polyglot</script>")...)
	out, err := reencode(TypeJPEG, src)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("Exif")) || bytes.Contains(out, []byte("GPS")) || bytes.Contains(out, []byte("polyglot")) {
		t.Fatal("re-encoded JPEG still carries metadata or trailing data")
	}
	if sniff(out) != TypeJPEG {
		t.Fatal("re-encoded JPEG is not a JPEG")
	}
	p, err := reencode(TypePNG, PNG(t, 50, 40))
	if err != nil || sniff(p) != TypePNG {
		t.Fatalf("PNG re-encode: %v", err)
	}
	if _, err := reencode(TypeWebP, []byte("RIFF")); err == nil {
		t.Fatal("WebP re-encode should be refused")
	}
}
