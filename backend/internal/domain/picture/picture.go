// Package picture tells which files are pictures that Minke can show.
package picture

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"  // For image.DecodeConfig.
	_ "image/jpeg" // The same.
	_ "image/png"  // The same.
	"io"
)

const (
	// MaxBytes is the size of the largest file that counts as a picture.
	MaxBytes = 20 << 20
	// maxPixels keeps a small file from filling the memory of the window.
	maxPixels = 50_000_000
)

// Size is how large a picture is, in pixels.
type Size struct{ Width, Height int }

// ReadSize returns the size of a PNG, JPEG, GIF, or WebP, whatever the file is called.
// It reads only the beginning, so the rest may still be broken. The caller checks MaxBytes.
func ReadSize(r io.Reader) (Size, bool) {
	size, _, ok := read(r)
	return size, ok
}

// ContentType returns the media type of what ReadSize accepts, and a type that nothing
// shows for anything else. Another way to guess it could disagree with ReadSize.
func ContentType(content []byte) string {
	_, format, ok := read(bytes.NewReader(content))
	if !ok {
		return "application/octet-stream"
	}
	return "image/" + format
}

func read(r io.Reader) (size Size, format string, ok bool) {
	content := bufio.NewReader(r)
	size, ok = webPSize(content)
	format = "webp"
	if !ok {
		var config image.Config
		var err error
		if config, format, err = image.DecodeConfig(content); err != nil {
			return Size{}, "", false
		}
		size = Size{Width: config.Width, Height: config.Height}
	}
	if size.Width <= 0 || size.Height <= 0 || size.Width > maxPixels/size.Height {
		return Size{}, "", false
	}
	return size, format, true
}

// webPSize reads the first chunk of a WebP, which has one of three forms:
// https://developers.google.com/speed/webp/docs/riff_container.
func webPSize(content *bufio.Reader) (Size, bool) {
	head, err := content.Peek(30)
	if err != nil || string(head[:4]) != "RIFF" || string(head[8:12]) != "WEBP" {
		return Size{}, false
	}
	switch data := head[20:]; string(head[12:16]) {
	case "VP8X":
		return Size{Width: 1 + littleEndian24(data[4:]), Height: 1 + littleEndian24(data[7:])}, true
	case "VP8L":
		if data[0] != 0x2f {
			return Size{}, false
		}
		bits := binary.LittleEndian.Uint32(data[1:])
		return Size{Width: 1 + int(bits&0x3fff), Height: 1 + int(bits>>14&0x3fff)}, true
	case "VP8 ":
		if string(data[3:6]) != "\x9d\x01\x2a" {
			return Size{}, false
		}
		return Size{
			Width:  int(binary.LittleEndian.Uint16(data[6:]) & 0x3fff),
			Height: int(binary.LittleEndian.Uint16(data[8:]) & 0x3fff),
		}, true
	}
	return Size{}, false
}

func littleEndian24(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
