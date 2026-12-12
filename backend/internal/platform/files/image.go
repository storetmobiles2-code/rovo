// SPDX-License-Identifier: Apache-2.0

package files

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
)

// Image limits (E15-S02, 12 §6.2). The pixel cap is checked from the header before any full
// decode, so a small file that claims a huge canvas (a "pixel bomb") never allocates it.
const (
	MaxImageBytes  = 5 << 20
	MaxImageSide   = 8000
	MaxImagePixels = 40_000_000
)

// Content types accepted for images.
const (
	TypeJPEG = "image/jpeg"
	TypePNG  = "image/png"
	TypeWebP = "image/webp"
)

// Reasons an upload is rejected; stored in file_objects.scan_result and returned to the client.
const (
	RejectSizeMismatch   = "SIZE_MISMATCH"
	RejectHashMismatch   = "HASH_MISMATCH"
	RejectTypeMismatch   = "TYPE_MISMATCH"
	RejectUnreadable     = "UNREADABLE_IMAGE"
	RejectTooManyPixels  = "TOO_MANY_PIXELS"
	RejectTooSmall       = "IMAGE_TOO_SMALL"
	minImageSide         = 32
	jpegReencodeQuality  = 90
	errUnknownImageShape = "files: unrecognised image"
)

// sniff returns the image content type that the magic bytes show, or "".
func sniff(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return TypeJPEG
	case len(b) >= 8 && bytes.Equal(b[:8], []byte("\x89PNG\r\n\x1a\n")):
		return TypePNG
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return TypeWebP
	}
	return ""
}

// dimensions reads the canvas size from the header only.
func dimensions(contentType string, b []byte) (int, int, error) {
	if contentType == TypeWebP {
		return webpDimensions(b)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

// webpDimensions parses the first chunk of a WebP file (lossy VP8, lossless VP8L or extended
// VP8X), per the WebP container specification.
func webpDimensions(b []byte) (int, int, error) {
	if len(b) < 30 {
		return 0, 0, errors.New(errUnknownImageShape)
	}
	switch string(b[12:16]) {
	case "VP8 ":
		// Frame tag (3 bytes) then the key-frame start code 9d 01 2a, then 14-bit sizes.
		if b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return 0, 0, errors.New(errUnknownImageShape)
		}
		w := int(binary.LittleEndian.Uint16(b[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(b[28:30]) & 0x3fff)
		return w, h, nil
	case "VP8L":
		if b[20] != 0x2f {
			return 0, 0, errors.New(errUnknownImageShape)
		}
		bits := binary.LittleEndian.Uint32(b[21:25])
		return int(bits&0x3fff) + 1, int((bits>>14)&0x3fff) + 1, nil
	case "VP8X":
		w := int(uint32(b[24])|uint32(b[25])<<8|uint32(b[26])<<16) + 1
		h := int(uint32(b[27])|uint32(b[28])<<8|uint32(b[29])<<16) + 1
		return w, h, nil
	}
	return 0, 0, errors.New(errUnknownImageShape)
}

// checkImage validates an uploaded image: the bytes must be the declared type, readable, and
// within the side and pixel limits. It returns the size and a rejection reason ("" when fine).
func checkImage(contentType string, b []byte) (w, h int, reason string) {
	if sniff(b) != contentType {
		return 0, 0, RejectTypeMismatch
	}
	w, h, err := dimensions(contentType, b)
	if err != nil {
		return 0, 0, RejectUnreadable
	}
	if w > MaxImageSide || h > MaxImageSide || w*h > MaxImagePixels {
		return w, h, RejectTooManyPixels
	}
	if w < minImageSide || h < minImageSide {
		return w, h, RejectTooSmall
	}
	return w, h, ""
}

// reencode decodes and re-encodes a JPEG or PNG. The result carries pixels only: EXIF (with any
// GPS position), comments and anything appended to the file (polyglots) are dropped (12 §6.2).
func reencode(contentType string, b []byte) ([]byte, error) {
	var out bytes.Buffer
	switch contentType {
	case TypeJPEG:
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: jpegReencodeQuality})
		if err != nil {
			return nil, err
		}
	case TypePNG:
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if err := png.Encode(&out, img); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("files: cannot re-encode " + contentType)
	}
	return out.Bytes(), nil
}
