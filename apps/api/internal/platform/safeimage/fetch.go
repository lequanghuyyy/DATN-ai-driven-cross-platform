// Package safeimage downloads public, allowlisted HTTPS images without passing
// any connector credentials. DNS answers are checked and pinned on every dial.
package safeimage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const MaxBytes = 8 << 20
const MaxPixels = 16_000_000

type Result struct {
	Data          []byte
	MIME, Hash    string
	Width, Height int
}
type Error struct{ Code string }

func (e *Error) Error() string { return e.Code }
func fail(code string) error   { return &Error{code} }

type Fetcher struct {
	hosts  map[string]bool
	client *http.Client
	slots  chan struct{}
	lookup func(context.Context, string) ([]net.IPAddr, error)
	dial   func(context.Context, string, string) (net.Conn, error)
}

var denied = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("224.0.0.0/4"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("100::/64"), netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("fc00::/7"), netip.MustParsePrefix("fe80::/10"), netip.MustParsePrefix("ff00::/8"),
	// IANA special-purpose translation, dummy, documentation and local routing
	// space is not an image origin merely because Go calls it global unicast.
	netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("100:0:0:1::/64"), netip.MustParsePrefix("3fff::/20"), netip.MustParsePrefix("5f00::/16"), netip.MustParsePrefix("192.88.99.0/24"),
}

func PublicIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range denied {
		if p.Contains(a) {
			return false
		}
	}
	return true
}
func New(hosts []string) *Fetcher {
	f := &Fetcher{hosts: map[string]bool{}, slots: make(chan struct{}, 4), lookup: net.DefaultResolver.LookupIPAddr, dial: (&net.Dialer{Timeout: 4 * time.Second}).DialContext}
	for _, host := range hosts {
		host = strings.ToLower(strings.TrimSpace(host))
		if host != "" && !strings.ContainsAny(host, "/:@*\\ \t\r\n") && !strings.Contains(host, "..") {
			f.hosts[host] = true
		}
	}
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, ResponseHeaderTimeout: 5 * time.Second, TLSHandshakeTimeout: 4 * time.Second, MaxResponseHeaderBytes: 32768, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, e := net.SplitHostPort(address)
		if e != nil || port != "443" || !f.hosts[strings.ToLower(host)] {
			return nil, fail("IMAGE_URL_DENIED")
		}
		ips, e := f.resolve(ctx, host)
		if e != nil {
			return nil, e
		}
		return f.dial(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
	}}
	f.client = &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 {
			return fail("IMAGE_REDIRECT_LIMIT")
		}
		if e := f.validateURL(req.URL); e != nil {
			return e
		}
		_, e := f.resolve(req.Context(), req.URL.Hostname())
		return e
	}}
	return f
}
func (f *Fetcher) validateURL(u *url.URL) error {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.Port() != "" && u.Port() != "443" || !f.hosts[strings.ToLower(u.Hostname())] || net.ParseIP(u.Hostname()) != nil {
		return fail("IMAGE_URL_DENIED")
	}
	return nil
}
func (f *Fetcher) resolve(ctx context.Context, host string) ([]net.IPAddr, error) {
	ips, e := f.lookup(ctx, host)
	if ctx.Err() != nil {
		return nil, fail("IMAGE_TIMEOUT")
	}
	if e != nil || len(ips) == 0 {
		return nil, fail("IMAGE_DNS_FAILED")
	}
	for _, ip := range ips {
		if ip.Zone != "" || !PublicIP(ip.IP) {
			return nil, fail("IMAGE_ADDRESS_DENIED")
		}
	}
	return ips, nil
}
func (f *Fetcher) Fetch(ctx context.Context, raw string) (Result, error) {
	var result Result
	if f == nil || len(raw) > 2048 {
		return result, fail("IMAGE_URL_DENIED")
	}
	// Bound admission and DNS preflight as well as the HTTP exchange.
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	select {
	case f.slots <- struct{}{}:
		defer func() { <-f.slots }()
	case <-ctx.Done():
		return result, fail("IMAGE_TIMEOUT")
	}
	u, e := url.Parse(raw)
	if e != nil || f.validateURL(u) != nil {
		return result, fail("IMAGE_URL_DENIED")
	}
	// Validate before constructing a request as well as at each connection/redirect.
	if _, e = f.resolve(ctx, u.Hostname()); e != nil {
		return result, e
	}
	request, e := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if e != nil {
		return result, fail("IMAGE_URL_DENIED")
	}
	request.Header.Set("Accept", "image/png,image/jpeg")
	response, e := f.client.Do(request)
	if e != nil {
		var own *Error
		if errors.As(e, &own) {
			return result, own
		}
		var ne net.Error
		if errors.Is(e, context.DeadlineExceeded) || errors.As(e, &ne) && ne.Timeout() {
			return result, fail("IMAGE_TIMEOUT")
		}
		return result, fail("IMAGE_FETCH_FAILED")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return result, fail(fmt.Sprintf("IMAGE_HTTP_%d", response.StatusCode))
	}
	if response.ContentLength > MaxBytes {
		return result, fail("IMAGE_BYTE_LIMIT")
	}
	data, e := io.ReadAll(io.LimitReader(response.Body, MaxBytes+1))
	if e != nil {
		return result, fail("IMAGE_BODY_FAILED")
	}
	if len(data) == 0 || len(data) > MaxBytes {
		return result, fail("IMAGE_BYTE_LIMIT")
	}
	declared, _, e := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if e != nil || declared != "image/png" && declared != "image/jpeg" || http.DetectContentType(data) != declared {
		return result, fail("IMAGE_MIME_DENIED")
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil {
		return result, fail("IMAGE_DECODE_FAILED")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return result, fail("IMAGE_PIXEL_LIMIT")
	}
	if format != "png" && format != "jpeg" {
		return result, fail("IMAGE_MIME_DENIED")
	}
	decoded, _, e := image.Decode(bytes.NewReader(data))
	if e != nil || decoded.Bounds().Dx() != cfg.Width || decoded.Bounds().Dy() != cfg.Height {
		return result, fail("IMAGE_DECODE_FAILED")
	}
	return Result{Data: data, MIME: declared, Hash: fmt.Sprintf("%x", sha256.Sum256(data)), Width: cfg.Width, Height: cfg.Height}, nil
}
