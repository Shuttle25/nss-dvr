package dvr

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"time"
)

// Client communicates with an NSS DVR device over HTTP.
type Client struct {
	cfg    Config
	http   *http.Client // short requests (10s total timeout)
	stream *http.Client // long-lived streams: no total timeout
	auth   *DigestAuth
	base   string // e.g. "http://192.168.1.100:7000"
}

// New creates a new DVR client with the given configuration.
func New(cfg Config) (*Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("dvr: cookie jar: %w", err)
	}

	c := &Client{
		cfg:  cfg,
		auth: NewDigestAuth(cfg.Username, cfg.Password),
		http: &http.Client{
			Jar:     jar,
			Timeout: 10 * time.Second,
		},
		stream: &http.Client{
			Jar: jar,
			Transport: &http.Transport{
				DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
				ResponseHeaderTimeout: 10 * time.Second,
			},
		},
		base: fmt.Sprintf("http://%s:%d", cfg.Host, cfg.Port),
	}
	return c, nil
}

// doRequest performs an authenticated HTTP request with digest auth retry.
func (c *Client) doRequest(method, path string, body io.Reader) (*http.Response, error) {
	return c.do(context.Background(), c.http, method, path, body)
}

func (c *Client) do(ctx context.Context, hc *http.Client, method, path string, body io.Reader) (*http.Response, error) {
	return c.doType(ctx, hc, method, path, "", body)
}

// doType is do with an optional Content-Type. A body that is an io.Seeker
// (e.g. *bytes.Reader) is rewound so the digest retry re-sends it.
func (c *Client) doType(ctx context.Context, hc *http.Client, method, path, contentType string, body io.Reader) (*http.Response, error) {
	url := c.base + path

	// First attempt — may get 401 with WWW-Authenticate challenge.
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.auth.CMSID() != "" {
		req.AddCookie(&http.Cookie{Name: "CMSID", Value: c.auth.CMSID()})
	}

	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusUnauthorized {
		c.extractCMSID(resp)
		return resp, nil
	}

	// Parse challenge and retry with digest auth.
	wwwAuth := resp.Header.Get("WWW-Authenticate")
	resp.Body.Close()

	realm, nonce, qop := ParseWWWAuthenticate(wwwAuth)

	if sk, ok := body.(io.Seeker); ok {
		if _, err := sk.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
	req2, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req2.Header.Set("Content-Type", contentType)
	}
	c.auth.ApplyToRequest(req2, method, path, realm, nonce, qop)

	resp2, err := hc.Do(req2)
	if err != nil {
		return nil, err
	}
	c.extractCMSID(resp2)
	return resp2, nil
}

// extractCMSID saves the CMSID cookie from a response if present.
func (c *Client) extractCMSID(resp *http.Response) {
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "CMSID" {
			c.auth.SetCMSID(cookie.Value)
			return
		}
	}
}

// Close releases any resources held by the client.
func (c *Client) Close() error {
	c.http.CloseIdleConnections()
	c.stream.CloseIdleConnections()
	return nil
}
