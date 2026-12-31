package resource

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// layout: tmp/base/ok.css, tmp/base/sub/nested.css, tmp/secret.txt
func setupDirs(t *testing.T) (base, secret string) {
	tmp := t.TempDir()
	base = filepath.Join(tmp, "base")
	writeFile(t, filepath.Join(base, "ok.css"), "ok")
	writeFile(t, filepath.Join(base, "sub", "nested.css"), "nested")
	secret = filepath.Join(tmp, "secret.txt")
	writeFile(t, secret, "secret")
	return base, secret
}

func TestRestrictToBasePath(t *testing.T) {
	base, secret := setupDirs(t)
	if err := os.Symlink(secret, filepath.Join(base, "link.txt")); err != nil {
		t.Fatal(err)
	}
	f := New(context.Background(), Policy{AllowLocal: true, BasePath: base, RestrictToBasePath: true})

	allowed := map[string]string{
		"ok.css":                             "ok",
		"sub/nested.css":                     "nested",
		"sub/../ok.css":                      "ok",
		filepath.Join(base, "ok.css"):        "ok",
		filepath.Join(base, "sub/../ok.css"): "ok",
	}
	for ref, want := range allowed {
		data, _, err := f.Fetch(ref)
		if err != nil || string(data) != want {
			t.Errorf("Fetch(%q) = %q, %v; want %q", ref, data, err, want)
		}
	}

	blocked := []string{
		"../secret.txt",
		"sub/../../secret.txt",
		secret,
		"link.txt", // symlink pointing outside BasePath
		"/etc/hosts",
	}
	for _, ref := range blocked {
		if data, _, err := f.Fetch(ref); !errors.Is(err, ErrBlocked) {
			t.Errorf("Fetch(%q) = %q, %v; want ErrBlocked", ref, data, err)
		}
	}
}

func TestRestrictWithEmptyBasePathBlocksAll(t *testing.T) {
	_, secret := setupDirs(t)
	f := New(context.Background(), Policy{AllowLocal: true, RestrictToBasePath: true})
	if _, _, err := f.Fetch(secret); !errors.Is(err, ErrBlocked) {
		t.Errorf("err = %v, want ErrBlocked", err)
	}
}

func TestUnrestrictedKeepsLegacyBehavior(t *testing.T) {
	base, secret := setupDirs(t)
	f := New(context.Background(), Policy{AllowLocal: true, BasePath: base})
	for _, ref := range []string{"ok.css", "../secret.txt", secret} {
		if _, _, err := f.Fetch(ref); err != nil {
			t.Errorf("Fetch(%q) unexpected error: %v", ref, err)
		}
	}
}

func TestLocalDisabled(t *testing.T) {
	base, _ := setupDirs(t)
	f := New(context.Background(), Policy{BasePath: base})
	if _, _, err := f.Fetch("ok.css"); !errors.Is(err, ErrBlocked) {
		t.Errorf("err = %v, want ErrBlocked", err)
	}
}

func TestUnsupportedSchemes(t *testing.T) {
	f := New(context.Background(), Policy{AllowLocal: true, AllowRemote: true})
	for _, ref := range []string{"file:///etc/passwd", "ftp://example.com/a.css", "gopher://x", "javascript:alert(1)"} {
		if _, _, err := f.Fetch(ref); !errors.Is(err, ErrBlocked) {
			t.Errorf("Fetch(%q) err = %v, want ErrBlocked", ref, err)
		}
	}
	if !hasURLScheme("file:x") || hasURLScheme(`c:\fonts\a.ttf`) || hasURLScheme("img/a:b.png") {
		t.Error("hasURLScheme misclassifies input")
	}
}

func TestLocalSizeLimitAndNonRegular(t *testing.T) {
	base, _ := setupDirs(t)
	writeFile(t, filepath.Join(base, "big.css"), strings.Repeat("x", 100))
	f := New(context.Background(), Policy{AllowLocal: true, BasePath: base, MaxBytes: 50})
	if _, _, err := f.Fetch("big.css"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("big file err = %v, want ErrTooLarge", err)
	}
	if _, _, err := f.Fetch("sub"); !errors.Is(err, ErrBlocked) {
		t.Errorf("directory err = %v, want ErrBlocked", err)
	}
	if runtime.GOOS != "windows" {
		fifo := filepath.Join(base, "fifo")
		if err := syscall.Mkfifo(fifo, 0o644); err == nil {
			// Opening a FIFO with no writer blocks forever; it must be
			// rejected before open, in both restricted and legacy modes.
			legacy := New(context.Background(), Policy{AllowLocal: true, BasePath: base})
			restricted := New(context.Background(), Policy{AllowLocal: true, BasePath: base, RestrictToBasePath: true})
			for _, fetcher := range []*Fetcher{legacy, restricted} {
				if _, _, err := fetcher.Fetch("fifo"); !errors.Is(err, ErrBlocked) {
					t.Errorf("fifo err = %v, want ErrBlocked", err)
				}
			}
		}
	}
}

func TestRemoteDisabled(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	f := New(context.Background(), Policy{AllowLocal: true})
	if _, _, err := f.Fetch(srv.URL); !errors.Is(err, ErrBlocked) {
		t.Errorf("err = %v, want ErrBlocked", err)
	}
	if hits.Load() != 0 {
		t.Errorf("server hit %d times", hits.Load())
	}
}

func TestBlockPrivateNetwork(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("body"))
	}))
	defer srv.Close()

	open := New(context.Background(), Policy{AllowRemote: true})
	defer open.Close()
	if data, _, err := open.Fetch(srv.URL); err != nil || string(data) != "body" {
		t.Fatalf("unrestricted fetch = %q, %v", data, err)
	}

	strict := New(context.Background(), Policy{AllowRemote: true, BlockPrivateNetwork: true})
	defer strict.Close()
	before := hits.Load()
	localhostURL := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	for _, u := range []string{srv.URL, localhostURL} {
		if _, _, err := strict.Fetch(u); !errors.Is(err, ErrBlocked) {
			t.Errorf("Fetch(%s) err = %v, want ErrBlocked", u, err)
		}
	}
	if hits.Load() != before {
		t.Errorf("blocked requests reached the server")
	}
}

// Redirect targets go through the same dialer, so BlockPrivateNetwork also
// applies to them; here we check redirects are followed and that redirects
// to non-http schemes are refused.
func TestRedirects(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("internal"))
	}))
	defer internal.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
			return
		}
		http.Redirect(w, r, internal.URL, http.StatusFound)
	}))
	defer redirector.Close()

	f := New(context.Background(), Policy{AllowRemote: true})
	defer f.Close()
	if data, _, err := f.Fetch(redirector.URL); err != nil || string(data) != "internal" {
		t.Fatalf("redirect fetch = %q, %v", data, err)
	}
	if _, _, err := f.Fetch(redirector.URL + "/file"); !errors.Is(err, ErrBlocked) {
		t.Errorf("redirect to file:// err = %v, want ErrBlocked", err)
	}
}

func TestRemoteSizeLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chunked" {
			w.(http.Flusher).Flush() // forces chunked encoding, no Content-Length
		}
		w.Write([]byte(strings.Repeat("x", 1000)))
	}))
	defer srv.Close()
	f := New(context.Background(), Policy{AllowRemote: true, MaxBytes: 100})
	defer f.Close()
	for _, u := range []string{srv.URL, srv.URL + "/chunked"} {
		if _, _, err := f.Fetch(u); !errors.Is(err, ErrTooLarge) {
			t.Errorf("Fetch(%s) err = %v, want ErrTooLarge", u, err)
		}
	}
}

func TestContextCancelled(t *testing.T) {
	base, _ := setupDirs(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := New(ctx, Policy{AllowLocal: true, BasePath: base})
	if _, _, err := f.Fetch("ok.css"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestIsPublicAddr(t *testing.T) {
	public := []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111", "::ffff:8.8.8.8"}
	private := []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "0.0.0.0", "255.255.255.255", "224.0.0.1",
		"::1", "::", "fe80::1", "fc00::1", "fd12::1", "::ffff:127.0.0.1",
		"::ffff:169.254.169.254", "64:ff9b::a9fe:a9fe", "2002:7f00:1::1",
	}
	for _, s := range public {
		if !IsPublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s should be public", s)
		}
	}
	for _, s := range private {
		if IsPublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s should not be public", s)
		}
	}
}
