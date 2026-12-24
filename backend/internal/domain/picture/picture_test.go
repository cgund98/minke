package picture

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadSize(t *testing.T) {
	drawn := image.NewPaletted(image.Rect(0, 0, 40, 30), color.Palette{color.Black})
	var asPNG, asJPEG, asGIF bytes.Buffer
	require.NoError(t, png.Encode(&asPNG, drawn))
	require.NoError(t, jpeg.Encode(&asJPEG, drawn, nil))
	require.NoError(t, gif.Encode(&asGIF, drawn, nil))
	webP := func(chunk string, data ...byte) string {
		return "RIFF\x00\x00\x00\x00WEBP" + chunk + "\x00\x00\x00\x00" + string(data) + strings.Repeat("\x00", 10)
	}
	// The smallest one that libwebp makes: one pixel.
	onePixel, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	require.NoError(t, err)

	for name, test := range map[string]struct {
		content string
		want    Size
	}{
		"PNG":                {asPNG.String(), Size{40, 30}},
		"JPEG":               {asJPEG.String(), Size{40, 30}},
		"GIF":                {asGIF.String(), Size{40, 30}},
		"WebP, a real one":   {string(onePixel), Size{1, 1}},
		"WebP, extended":     {webP("VP8X", 0, 0, 0, 0, 0x9f, 0x05, 0, 0x83, 0x03, 0), Size{1440, 900}},
		"WebP, lossy":        {webP("VP8 ", 0, 0, 0, 0x9d, 0x01, 0x2a, 0xa0, 0x05, 0x84, 0x03), Size{1440, 900}},
		"WebP, lossless":     {webP("VP8L", 0x2f, 0x27, 0x40, 0x07, 0), Size{40, 30}},
		"WebP, broken":       {webP("VP8 ", 0, 0, 0, 0, 0, 0, 1, 0, 1, 0), Size{}},
		"WebP, unknown":      {webP("ABCD", 1, 2, 3, 4, 5, 6, 7, 8, 9, 10), Size{}},
		"as large as may be": {hugePNG(10_000, 5_000), Size{10_000, 5_000}},
		"too many pixels":    {hugePNG(10_000, 5_001), Size{}},
		"cut off":            {asPNG.String()[:20], Size{}},
		"text":               {"PNG, but in words", Size{}},
		"SVG":                {`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="30"/>`, Size{}},
		"empty":              {"", Size{}},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := ReadSize(strings.NewReader(test.content))
			assert.Equal(t, test.want, got)
			assert.Equal(t, test.want != Size{}, ok)
		})
	}
}

func TestContentType(t *testing.T) {
	drawn := image.NewPaletted(image.Rect(0, 0, 4, 3), color.Palette{color.Black})
	var asPNG, asJPEG, asGIF bytes.Buffer
	require.NoError(t, png.Encode(&asPNG, drawn))
	require.NoError(t, jpeg.Encode(&asJPEG, drawn, nil))
	require.NoError(t, gif.Encode(&asGIF, drawn, nil))
	// The decoder skips what is between the first two markers. Others take it for text.
	odd := append([]byte("\xff\xd8words"), asJPEG.Bytes()[2:]...)
	webP := []byte("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f\x27\x40\x07\x00" + strings.Repeat("\x00", 10))
	assert.Equal(t, "image/png", ContentType(asPNG.Bytes()))
	assert.Equal(t, "image/jpeg", ContentType(asJPEG.Bytes()))
	assert.Equal(t, "image/jpeg", ContentType(odd))
	assert.Equal(t, "image/gif", ContentType(asGIF.Bytes()))
	assert.Equal(t, "image/webp", ContentType(webP))
	assert.Equal(t, "application/octet-stream", ContentType([]byte("<html>")))
}

// hugePNG has only the beginning, which says how large it is.
func hugePNG(width, height uint32) string {
	header := []byte("IHDR")
	header = binary.BigEndian.AppendUint32(header, width)
	header = binary.BigEndian.AppendUint32(header, height)
	header = append(header, 8, 2, 0, 0, 0)
	file := binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), 13)
	file = append(file, header...)
	file = binary.BigEndian.AppendUint32(file, crc32.ChecksumIEEE(header))
	return string(append(file, "\x00\x00\x00\x00IDAT"...))
}
