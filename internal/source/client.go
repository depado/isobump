package source

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const UserAgent = "isobump/1.0"

const maxMetaBytes = 1 << 20

// Client fetches metadata with retries and memoizes small text responses, so
// sources sharing a file (Ubuntu desktop/server, both Proxmox products) fetch it once.
type Client struct {
	http *http.Client
	mu   sync.Mutex
	memo map[string]string
}

func NewClient() *Client {
	return &Client{
		http: &http.Client{
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				ResponseHeaderTimeout: 30 * time.Second,
				IdleConnTimeout:       90 * time.Second,
			},
		},
		memo: map[string]string{},
	}
}

// Do sends a request with the shared transport. Used for large downloads.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	return c.http.Do(req)
}

// text returns a small metadata document (1 MiB cap), cached by URL.
func (c *Client) text(ctx context.Context, url string) (string, error) {
	c.mu.Lock()
	if s, ok := c.memo[url]; ok {
		c.mu.Unlock()
		return s, nil
	}
	c.mu.Unlock()

	var lastErr error
	for attempt := range 3 {
		s, err := c.fetch(ctx, url)
		if err == nil {
			c.mu.Lock()
			c.memo[url] = s
			c.mu.Unlock()
			return s, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
		time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
	}
	return "", lastErr
}

func (c *Client) fetch(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept-Encoding", "identity") // sizes and hashes must be of the raw bytes
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxMetaBytes))
	if err != nil {
		return "", fmt.Errorf("%s: %w", url, err)
	}
	return string(b), nil
}

// Size asks the host for the file size. Best effort: 0 means unknown.
func (c *Client) Size(ctx context.Context, url string) int64 {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return 0
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept-Encoding", "identity") // sizes and hashes must be of the raw bytes
	resp, err := c.http.Do(req)
	if err != nil {
		return 0
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 0
	}
	return resp.ContentLength
}
