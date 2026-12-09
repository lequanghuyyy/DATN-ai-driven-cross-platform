package tiki

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"time"
)

func publicMediaIP(ip net.IP) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast()
}

func publicationMediaHTTP() *http.Client {
	return &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil || port != "443" {
				return nil, ErrInvalid
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, ErrInvalid
			}
			for _, ip := range ips {
				if !publicMediaIP(ip.IP) {
					return nil, ErrInvalid
				}
			}
			// Dial the checked address directly, preventing DNS rebinding between validation and connect.
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		}},
	}
}

func (c *Client) validateMedia(ctx context.Context, raw string, document bool) error {
	if !publicPublicationURL(raw) {
		return ErrInvalid
	}
	client := c.mediaHTTP
	if client == nil {
		client = publicationMediaHTTP()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return ErrInvalid
	}
	// This separate transport never receives seller Authorization or application credentials.
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("TIKI_MEDIA_UNREACHABLE")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("TIKI_MEDIA_UNREACHABLE")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if err != nil || len(body) == 0 || len(body) > 8<<20 {
		return fmt.Errorf("TIKI_MEDIA_SIZE_INVALID")
	}
	if document && bytes.HasPrefix(body, []byte("%PDF-")) {
		return nil
	}
	minSide := 300
	if !document {
		minSide = 500
	}
	if !validPublicationImage(body, minSide) {
		return fmt.Errorf("TIKI_MEDIA_IMAGE_INVALID")
	}
	return nil
}

func validPublicationImage(body []byte, minSide int) bool {
	dimensions, _, err := image.DecodeConfig(bytes.NewReader(body))
	return err == nil && dimensions.Width >= minSide && dimensions.Height >= minSide && dimensions.Width <= 10000 && dimensions.Height <= 10000
}
