package htmlpdf

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// pngServer serves a small PNG and counts requests.
func pngServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if strings.HasSuffix(r.URL.Path, ".css") {
			w.Write([]byte("p { color: red; }"))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(buf.Bytes())
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestDefaultOptionsStillLoadRemoteResources(t *testing.T) {
	srv, hits := pngServer(t)
	html := `<link rel="stylesheet" href="` + srv.URL + `/a.css">` +
		`<img src="` + srv.URL + `/a.png"><img src="` + srv.URL + `/a.png">`
	convertOK(t, NewDefault(), html)
	// One stylesheet plus one image (the second <img> is served from cache).
	if got := hits.Load(); got != 2 {
		t.Errorf("server hits = %d, want 2", got)
	}
}

func TestSecureOptionsBlockRemoteResources(t *testing.T) {
	srv, hits := pngServer(t)
	html := `<link rel="stylesheet" href="` + srv.URL + `/a.css">` +
		`<style>@import "` + srv.URL + `/b.css";</style>` +
		`<img src="` + srv.URL + `/a.png"><p>text</p>`
	convertOK(t, New(SecureOptions()), html)
	if got := hits.Load(); got != 0 {
		t.Errorf("server hits = %d, want 0", got)
	}
}

func TestBlockPrivateNetworkOption(t *testing.T) {
	srv, hits := pngServer(t)
	opts := DefaultOptions()
	opts.BlockPrivateNetwork = true
	convertOK(t, New(opts), `<img src="`+srv.URL+`/a.png"><link rel="stylesheet" href="`+srv.URL+`/a.css">`)
	if got := hits.Load(); got != 0 {
		t.Errorf("loopback server hit %d times, want 0", got)
	}
}

func TestSecureOptionsLocalFiles(t *testing.T) {
	tmp := t.TempDir()
	base := filepath.Join(tmp, "assets")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(base, "logo.png"), buf.Bytes(), 0o644)
	os.WriteFile(filepath.Join(tmp, "private.png"), buf.Bytes(), 0o644)

	opts := SecureOptions()
	opts.BasePath = base
	c := New(opts)

	inside := convertOK(t, c, `<img src="logo.png">`)
	outside := convertOK(t, c, `<img src="../private.png">`)
	if !bytes.Contains(inside, []byte("/Subtype /Image")) {
		t.Error("image inside BasePath was not embedded")
	}
	if bytes.Contains(outside, []byte("/Subtype /Image")) {
		t.Error("image outside BasePath was embedded")
	}
}

func TestInvalidAtPageIsIgnored(t *testing.T) {
	body := strings.Repeat("<p>line</p>", 200)
	countPages := func(pdf []byte) int { return bytes.Count(pdf, []byte("/Type /Page\n")) }
	want := countPages(convertOK(t, NewDefault(), body))

	for _, css := range []string{
		"@page { size: 2pt 2pt; margin: 0 }",
		"@page { margin: 500pt }",
		"@page { size: 100000in 1in }",
	} {
		if got := countPages(convertOK(t, NewDefault(), `<style>`+css+`</style>`+body)); got != want {
			t.Errorf("%s: %d pages, want %d (same as without @page)", css, got, want)
		}
	}

	// A valid @page rule still applies.
	if got := countPages(convertOK(t, NewDefault(), `<style>@page { size: a3 }</style>`+body)); got >= want {
		t.Errorf("valid @page size a3: %d pages, want fewer than %d", got, want)
	}
}

func TestInvalidPageOptions(t *testing.T) {
	cases := map[string]Options{
		"tiny page":       {PageSize: PageSize{Width: 5, Height: 5}},
		"negative margin": {PageSize: A4, Margin: Margin{Top: -10}},
		"margins too big": {PageSize: A4, Margin: Margin{Left: 300, Right: 300}},
	}
	for name, opts := range cases {
		var buf bytes.Buffer
		if err := New(opts).ConvertString("<p>x</p>", &buf); !errors.Is(err, ErrInvalidPage) {
			t.Errorf("%s: err = %v, want ErrInvalidPage", name, err)
		}
	}
	// A zero PageSize falls back to A4, as documented.
	convertOK(t, New(Options{}), "<p>x</p>")
}

func TestMaxPages(t *testing.T) {
	html := strings.Repeat(`<p style="page-break-after: always">page</p>`, 30)

	opts := DefaultOptions()
	opts.MaxPages = 10
	var buf bytes.Buffer
	if err := New(opts).ConvertString(html, &buf); !errors.Is(err, ErrTooManyPages) {
		t.Errorf("err = %v, want ErrTooManyPages", err)
	}

	opts.MaxPages = -1 // unlimited
	convertOK(t, New(opts), html)
}

func TestHugeFontSizeHitsDefaultPageLimit(t *testing.T) {
	var buf bytes.Buffer
	start := time.Now()
	err := NewDefault().ConvertString(`<p style="font-size: 99999999999pt">x</p>`, &buf)
	if !errors.Is(err, ErrTooManyPages) {
		t.Errorf("err = %v, want ErrTooManyPages", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestConvertContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var buf bytes.Buffer
	if err := NewDefault().ConvertContext(ctx, strings.NewReader("<p>x</p>"), &buf); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestConvertContextDeadlineStopsSlowResources(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	var html strings.Builder
	for i := 0; i < 20; i++ {
		html.WriteString(`<img src="` + srv.URL + `/` + strings.Repeat("a", i+1) + `.png">`)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	var buf bytes.Buffer
	err := NewDefault().ConvertContext(ctx, strings.NewReader(html.String()), &buf)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want context.DeadlineExceeded", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("conversion took %v after deadline", d)
	}
}

func TestMaxResourceBytes(t *testing.T) {
	srv, _ := pngServer(t)
	opts := DefaultOptions()
	opts.MaxResourceBytes = 10 // smaller than the PNG
	pdf := convertOK(t, New(opts), `<img src="`+srv.URL+`/a.png">`)
	if bytes.Contains(pdf, []byte("/Subtype /Image")) {
		t.Error("oversized image was embedded")
	}
}
