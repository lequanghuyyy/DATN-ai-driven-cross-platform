package safeimage

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type imageTransport func(*http.Request) (*http.Response, error)

func (f imageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func tinyPNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 2, 2)))
	return b.Bytes()
}
func publicDNS(context.Context, string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
}
func fakeFetcher(body []byte, mime string) *Fetcher {
	f := New([]string{"image.example"})
	f.lookup = publicDNS
	f.client.Transport = imageTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{mime}}, Body: io.NopCloser(bytes.NewReader(body)), Request: r, ContentLength: int64(len(body))}, nil
	})
	return f
}
func TestImageAddressPolicy(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "10.1.2.3", "100.64.0.1", "169.254.169.254", "172.31.1.2", "192.168.1.1", "192.0.2.1", "198.18.1.2", "203.0.113.1", "224.0.0.1", "::1", "::ffff:127.0.0.1", "fc00::1", "fe80::1", "2001:db8::1", "64:ff9b::7f00:1"} {
		if PublicIP(net.ParseIP(address)) {
			t.Errorf("accepted %s", address)
		}
	}
	for _, address := range []string{"93.184.216.34", "8.8.8.8", "2606:4700:4700::1111"} {
		if !PublicIP(net.ParseIP(address)) {
			t.Errorf("rejected public %s", address)
		}
	}
	for _, address := range []string{"64:ff9b:1::7f00:1", "100:0:0:1::1", "3fff::1", "5f00::1", "192.88.99.2"} {
		if PublicIP(net.ParseIP(address)) {
			t.Errorf("accepted special-purpose %s", address)
		}
	}
}

func TestImageDNSAndAdmissionShareOverallBudget(t *testing.T) {
	t.Run("background_gets_deadline", func(t *testing.T) {
		f := New([]string{"image.example"})
		f.lookup = func(ctx context.Context, _ string) ([]net.IPAddr, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > 8*time.Second {
				t.Fatal("DNS preflight has no overall budget")
			}
			return nil, fail("AUTHORED_DNS_FAILURE")
		}
		if _, e := f.Fetch(context.Background(), "https://image.example/a"); e == nil || e.Error() != "IMAGE_DNS_FAILED" {
			t.Fatalf("DNS failure changed: %v", e)
		}
	})
	t.Run("parent_deadline_cancels_dns", func(t *testing.T) {
		f := New([]string{"image.example"})
		f.lookup = func(ctx context.Context, _ string) ([]net.IPAddr, error) { <-ctx.Done(); return nil, ctx.Err() }
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		start := time.Now()
		if _, e := f.Fetch(ctx, "https://image.example/a"); e == nil || e.Error() != "IMAGE_TIMEOUT" || time.Since(start) > time.Second {
			t.Fatalf("DNS ignored cancellation: %v", e)
		}
	})
}
func TestImageURLMIMEBytePixelAndDecodeLimits(t *testing.T) {
	for _, url := range []string{"http://image.example/a", "https://127.0.0.1/a", "https://user:pass@image.example/a", "https://image.example:444/a", "https://image.example.evil/a", "https://image.example/a#fragment"} {
		f := fakeFetcher(tinyPNG(), "image/png")
		if _, e := f.Fetch(context.Background(), url); e == nil {
			t.Errorf("accepted URL %s", url)
		}
	}
	huge := append([]byte(nil), tinyPNG()...)
	binary.BigEndian.PutUint32(huge[16:20], 5000)
	binary.BigEndian.PutUint32(huge[20:24], 4000)
	binary.BigEndian.PutUint32(huge[29:33], crc32.ChecksumIEEE(huge[12:29]))
	for _, tc := range []struct {
		name         string
		body         []byte
		mime, reason string
	}{
		{"byte_limit", bytes.Repeat([]byte{1}, MaxBytes+1), "image/png", "IMAGE_BYTE_LIMIT"},
		{"mime", tinyPNG(), "image/jpeg", "IMAGE_MIME_DENIED"},
		{"svg", []byte(`<svg onload="alert(1)"/>`), "image/svg+xml", "IMAGE_MIME_DENIED"},
		{"pixel_limit", huge, "image/png", "IMAGE_PIXEL_LIMIT"},
		{"corrupt", tinyPNG()[:40], "image/png", "IMAGE_DECODE_FAILED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, e := fakeFetcher(tc.body, tc.mime).Fetch(context.Background(), "https://image.example/a")
			if e == nil || e.Error() != tc.reason {
				t.Fatalf("want %s got %v", tc.reason, e)
			}
		})
	}
	got, e := fakeFetcher(tinyPNG(), "image/png").Fetch(context.Background(), "https://image.example/a")
	if e != nil || got.Width != 2 || got.Height != 2 || len(got.Hash) != 64 {
		t.Fatalf("valid image failed: %v %#v", e, got)
	}
}
func TestImageDNSRebindingAndMixedAnswers(t *testing.T) {
	for _, mode := range []string{"private", "mixed", "rebind"} {
		t.Run(mode, func(t *testing.T) {
			f := New([]string{"image.example"})
			lookups, dials := 0, 0
			f.lookup = func(context.Context, string) ([]net.IPAddr, error) {
				lookups++
				if mode == "rebind" && lookups == 1 {
					return publicDNS(context.Background(), "")
				}
				ips := []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}
				if mode == "mixed" {
					ips = append(ips, net.IPAddr{IP: net.ParseIP("93.184.216.34")})
				}
				return ips, nil
			}
			f.dial = func(context.Context, string, string) (net.Conn, error) { dials++; return nil, fail("unexpected dial") }
			_, e := f.Fetch(context.Background(), "https://image.example/a")
			if e == nil || !strings.Contains(e.Error(), "IMAGE_ADDRESS_DENIED") || dials != 0 {
				t.Fatalf("unsafe DNS reached dial: %v lookups=%d dials=%d", e, lookups, dials)
			}
		})
	}
}
func TestImagePinnedDialRedirectAndTimeout(t *testing.T) {
	var requests int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("forwarded credentials")
		}
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "https://127.0.0.1/private", 302)
		case "/same":
			http.Redirect(w, r, "https://image.example/final", 302)
		case "/slow":
			time.Sleep(80 * time.Millisecond)
		default:
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(tinyPNG())
		}
	}))
	defer server.Close()
	setup := func() *Fetcher {
		f := New([]string{"image.example"})
		f.lookup = publicDNS
		f.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "93.184.216.34:443" {
				t.Errorf("DNS not pinned: %s", address)
			}
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		}
		f.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		return f
	} // TLS trust override is confined to this test transport.
	if _, e := setup().Fetch(context.Background(), "https://image.example/ok"); e != nil {
		t.Fatal(e)
	}
	before := requests
	if _, e := setup().Fetch(context.Background(), "https://image.example/redirect"); e == nil || requests != before+1 {
		t.Fatalf("internal redirect not stopped: %v requests=%d", e, requests-before)
	}
	f := setup()
	calls := 0
	f.lookup = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		calls++
		if calls >= 3 {
			return []net.IPAddr{{IP: net.ParseIP("10.0.0.1")}}, nil
		}
		return publicDNS(ctx, host)
	}
	before = requests
	if _, e := f.Fetch(context.Background(), "https://image.example/same"); e == nil || requests != before+1 {
		t.Fatalf("redirect DNS not rechecked: %v", e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	if _, e := setup().Fetch(ctx, "https://image.example/slow"); e == nil || e.Error() != "IMAGE_TIMEOUT" {
		t.Fatalf("timeout unbounded: %v", e)
	}
}
