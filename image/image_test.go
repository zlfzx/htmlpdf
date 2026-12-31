package image

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	imgpkg "image"
	"image/png"
	"testing"
)

// pngWithDimensions encodes a 1x1 PNG and rewrites its IHDR to declare the
// given dimensions, producing a tiny file that claims to be huge.
func pngWithDimensions(t *testing.T, w, h uint32) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, imgpkg.NewGray(imgpkg.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	// 8-byte signature, then IHDR: length(4) "IHDR"(4) width(4) height(4) ...
	binary.BigEndian.PutUint32(data[16:20], w)
	binary.BigEndian.PutUint32(data[20:24], h)
	crc := crc32.ChecksumIEEE(data[12:29]) // chunk type + 13 bytes of data
	binary.BigEndian.PutUint32(data[29:33], crc)
	return data
}

func TestRejectsDecompressionBomb(t *testing.T) {
	bomb := pngWithDimensions(t, 100000, 100000)
	l := NewLoaderWithFetcher(func(string) ([]byte, string, error) { return bomb, "image/png", nil }, 96, true)
	if _, err := l.Load("bomb.png"); err == nil {
		t.Fatal("expected error for 10-gigapixel image")
	}

	ok := pngWithDimensions(t, 1000, 1000)
	l = NewLoaderWithFetcher(func(string) ([]byte, string, error) { return ok, "image/png", nil }, 96, true)
	img, err := l.Load("ok.png")
	if err != nil || img.Width != 1000 {
		t.Fatalf("1000x1000 image: %+v, %v", img, err)
	}
}

func TestCachesFailures(t *testing.T) {
	calls := 0
	failure := errors.New("unreachable")
	l := NewLoaderWithFetcher(func(string) ([]byte, string, error) {
		calls++
		return nil, "", failure
	}, 96, true)
	for i := 0; i < 5; i++ {
		if _, err := l.Load("https://slow.example/a.png"); !errors.Is(err, failure) {
			t.Fatalf("err = %v, want wrapped failure", err)
		}
	}
	if calls != 1 {
		t.Errorf("fetcher called %d times, want 1", calls)
	}
}

func TestFormatFromContentTypeOrExtension(t *testing.T) {
	data := pngWithDimensions(t, 2, 2)
	tests := []struct {
		src, contentType, want string
	}{
		{"https://x/a", "image/jpeg", "jpeg"},
		{"logo.gif", "", "gif"},
		{"photo.JPG", "", "jpeg"},
		{"logo.png", "", "png"},
	}
	for _, tt := range tests {
		l := NewLoaderWithFetcher(func(string) ([]byte, string, error) { return data, tt.contentType, nil }, 96, true)
		img, err := l.Load(tt.src)
		if err != nil || img.Format != tt.want {
			t.Errorf("Load(%q, %q) format = %v, %v; want %q", tt.src, tt.contentType, img, err, tt.want)
		}
	}
}
