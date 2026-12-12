// Package purge drops URLs from the CDN's cache, so a hidden meme stops being
// served from the edge at once and not when its cache lifetime ends.
package purge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

// Batch is the most URLs one Cloudflare purge request takes.
const Batch = 30

// Purger drops URLs from a cache. A failure is the caller's to log: a missed
// purge only costs the cache lifetime.
type Purger interface {
	Purge(ctx context.Context, urls []string) error
}

// Logging is the purger used when no CDN is configured: it logs what it would
// drop, and drops nothing.
type Logging struct {
	Log *slog.Logger
}

// Purge logs the URLs.
func (l Logging) Purge(ctx context.Context, urls []string) error {
	l.Log.DebugContext(ctx, "cache purge skipped, no CDN configured", "urls", len(urls))
	return nil
}

// Cloudflare purges a zone's cache by URL.
type Cloudflare struct {
	zone  string
	token string
	base  string
	http  *http.Client
}

// NewCloudflare purges zone with the API token. base is the API's address,
// https://api.cloudflare.com/client/v4 when empty; client is a default client
// with a timeout when nil.
func NewCloudflare(zone, token, base string, client *http.Client) *Cloudflare {
	if base == "" {
		base = "https://api.cloudflare.com/client/v4"
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Cloudflare{zone: zone, token: token, base: base, http: client}
}

type purgeBody struct {
	Files []string `json:"files"`
}

type purgeAnswer struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
}

// Purge posts the URLs to zones/{zone}/purge_cache, 30 at a time. It goes on
// past a failed batch, so one bad batch does not keep the rest cached, and
// returns the first failure.
func (c *Cloudflare) Purge(ctx context.Context, urls []string) error {
	var first error
	for len(urls) > 0 {
		n := min(len(urls), Batch)
		if err := c.post(ctx, urls[:n]); err != nil && first == nil {
			first = err
		}
		urls = urls[n:]
	}
	return first
}

func (c *Cloudflare) post(ctx context.Context, urls []string) error {
	body, err := json.Marshal(purgeBody{Files: urls})
	if err != nil {
		return err
	}
	endpoint := c.base + "/zones/" + url.PathEscape(c.zone) + "/purge_cache"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("purge %d urls: %w", len(urls), err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var ans purgeAnswer
	_ = json.Unmarshal(raw, &ans)
	if resp.StatusCode != http.StatusOK || !ans.Success {
		// The token is never in the message; the API's own errors are.
		msg := ""
		if len(ans.Errors) > 0 {
			msg = ": " + ans.Errors[0].Message
		}
		return fmt.Errorf("purge %d urls: status %d%s", len(urls), resp.StatusCode, msg)
	}
	return nil
}
