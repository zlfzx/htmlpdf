// Package resource loads external resources (stylesheets, images) for a
// conversion under a configurable security policy.
package resource

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked is returned when a resource is rejected by the loading policy.
var ErrBlocked = errors.New("htmlpdf: resource blocked by policy")

// ErrTooLarge is returned when a resource exceeds the configured size limit.
var ErrTooLarge = errors.New("htmlpdf: resource exceeds size limit")

const (
	defaultTimeout      = 30 * time.Second
	defaultMaxRedirects = 5
)

// Policy controls which resources may be loaded and how.
type Policy struct {
	// AllowRemote permits http:// and https:// URLs.
	AllowRemote bool
	// AllowLocal permits reading files from the filesystem.
	AllowLocal bool
	// BasePath is the directory relative paths are resolved against.
	BasePath string
	// RestrictToBasePath rejects any file outside BasePath, including via
	// "..", absolute paths, or symlinks. With an empty BasePath every local
	// file is rejected.
	RestrictToBasePath bool
	// BlockPrivateNetwork rejects connections to loopback, private,
	// link-local and other non-public addresses (checked on the resolved IP
	// of every connection, including redirects). Proxies from the
	// environment are not used when this is set.
	BlockPrivateNetwork bool
	// MaxBytes limits the size of a single resource. <= 0 means unlimited.
	MaxBytes int64
	// Timeout limits a single HTTP request. <= 0 means 30s.
	Timeout time.Duration
}

// Fetcher loads resources according to a Policy. It is bound to a context:
// cancelling the context aborts in-flight and future fetches.
type Fetcher struct {
	ctx       context.Context
	p         Policy
	client    *http.Client
	transport *http.Transport
}

// New creates a Fetcher for one conversion. Call Close when done.
func New(ctx context.Context, p Policy) *Fetcher {
	if ctx == nil {
		ctx = context.Background()
	}
	if p.Timeout <= 0 {
		p.Timeout = defaultTimeout
	}
	f := &Fetcher{ctx: ctx, p: p}
	if p.AllowRemote {
		f.client, f.transport = newClient(p)
	}
	return f
}

// Close releases idle network connections.
func (f *Fetcher) Close() {
	if f.transport != nil {
		f.transport.CloseIdleConnections()
	}
}

// Fetch loads ref, which is either an http(s) URL or a filesystem path.
// contentType is set for remote resources only.
func (f *Fetcher) Fetch(ref string) (data []byte, contentType string, err error) {
	if err := f.ctx.Err(); err != nil {
		return nil, "", err
	}
	lower := strings.ToLower(strings.TrimSpace(ref))
	switch {
	case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
		return f.fetchRemote(ref)
	case hasURLScheme(lower):
		return nil, "", fmt.Errorf("%w: unsupported URL scheme in %q", ErrBlocked, ref)
	default:
		data, err := f.readLocal(ref)
		return data, "", err
	}
}

// hasURLScheme reports whether s starts with "scheme:". Single-letter
// schemes are treated as Windows drive letters, not URL schemes.
func hasURLScheme(s string) bool {
	i := strings.IndexByte(s, ':')
	if i < 2 {
		return false
	}
	for j := 0; j < i; j++ {
		c := s[j]
		switch {
		case c >= 'a' && c <= 'z':
		case j > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		default:
			return false
		}
	}
	return true
}

func (f *Fetcher) fetchRemote(url string) ([]byte, string, error) {
	if !f.p.AllowRemote {
		return nil, "", fmt.Errorf("%w: remote resources are disabled (%s)", ErrBlocked, url)
	}
	req, err := http.NewRequestWithContext(f.ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d fetching %s", resp.StatusCode, url)
	}
	if f.p.MaxBytes > 0 && resp.ContentLength > f.p.MaxBytes {
		return nil, "", fmt.Errorf("%w: %s is %d bytes, limit is %d", ErrTooLarge, url, resp.ContentLength, f.p.MaxBytes)
	}
	data, err := f.readLimited(resp.Body, url)
	if err != nil {
		return nil, "", err
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func (f *Fetcher) readLocal(path string) ([]byte, error) {
	if !f.p.AllowLocal {
		return nil, fmt.Errorf("%w: local files are disabled (%s)", ErrBlocked, path)
	}

	var file *os.File
	var err error
	if f.p.RestrictToBasePath {
		file, err = f.openInBase(path)
	} else {
		if !filepath.IsAbs(path) && f.p.BasePath != "" {
			path = filepath.Join(f.p.BasePath, path)
		}
		if err := checkRegular(os.Stat(path)); err != nil {
			return nil, err
		}
		file, err = os.Open(path)
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a regular file", ErrBlocked, path)
	}
	if f.p.MaxBytes > 0 && info.Size() > f.p.MaxBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes, limit is %d", ErrTooLarge, path, info.Size(), f.p.MaxBytes)
	}
	return f.readLimited(file, path)
}

// openInBase opens path inside BasePath using os.Root, which rejects
// escapes through "..", absolute paths and symlinks.
func (f *Fetcher) openInBase(path string) (*os.File, error) {
	if f.p.BasePath == "" {
		return nil, fmt.Errorf("%w: local files are restricted to BasePath, but BasePath is empty (%s)", ErrBlocked, path)
	}
	rel := filepath.FromSlash(path)
	if filepath.IsAbs(rel) {
		base, err := filepath.Abs(f.p.BasePath)
		if err != nil {
			return nil, err
		}
		if rel, err = filepath.Rel(base, rel); err != nil {
			return nil, fmt.Errorf("%w: %s is outside BasePath", ErrBlocked, path)
		}
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%w: %s is outside BasePath", ErrBlocked, path)
	}

	root, err := os.OpenRoot(f.p.BasePath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(rel)
	if err == nil {
		err = checkRegular(info, nil)
		if err != nil {
			return nil, err
		}
	}
	var file *os.File
	if err == nil {
		file, err = root.Open(rel)
	}
	if err != nil {
		if errors.Is(err, ErrBlocked) {
			return nil, err
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %s: %v", ErrBlocked, path, err)
	}
	return file, nil
}

// checkRegular rejects anything but regular files before they are opened:
// opening a FIFO blocks, and devices or directories never yield a file.
func checkRegular(info os.FileInfo, err error) error {
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a regular file", ErrBlocked, info.Name())
	}
	return nil
}

func (f *Fetcher) readLimited(r io.Reader, name string) ([]byte, error) {
	if f.p.MaxBytes <= 0 {
		return io.ReadAll(r)
	}
	data, err := io.ReadAll(io.LimitReader(r, f.p.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > f.p.MaxBytes {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", ErrTooLarge, name, f.p.MaxBytes)
	}
	return data, nil
}

func newClient(p Policy) (*http.Client, *http.Transport) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: p.Timeout,
	}
	if p.BlockPrivateNetwork {
		// Checking the address at dial time covers DNS rebinding and
		// redirects. A proxy would make the dialed address the proxy's,
		// so proxies are disabled.
		dialer.Control = blockNonPublic
		transport.Proxy = nil
	}
	transport.DialContext = dialer.DialContext

	client := &http.Client{
		Timeout:   p.Timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= defaultMaxRedirects {
				return fmt.Errorf("stopped after %d redirects", defaultMaxRedirects)
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("%w: redirect to unsupported scheme %q", ErrBlocked, req.URL.Scheme)
			}
			return nil
		},
	}
	return client, transport
}

func blockNonPublic(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: cannot parse address %q", ErrBlocked, address)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("%w: cannot parse address %q", ErrBlocked, address)
	}
	if !IsPublicAddr(addr) {
		return fmt.Errorf("%w: %s is not a public address", ErrBlocked, addr)
	}
	return nil
}

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, incl. broadcast
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 (may map to private IPv4)
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local-use NAT64
	netip.MustParsePrefix("2002::/16"),       // 6to4 (may embed private IPv4)
	netip.MustParsePrefix("100::/64"),        // discard-only
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("fec0::/10"),       // deprecated site-local
	netip.MustParsePrefix("::ffff:0:0:0/96"), // IPv4-translated
}

// IsPublicAddr reports whether addr is a globally routable unicast address.
func IsPublicAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() || addr.IsLoopback() || addr.IsPrivate() || addr.IsUnspecified() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() || addr.IsMulticast() {
		return false
	}
	for _, p := range nonPublicPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}
