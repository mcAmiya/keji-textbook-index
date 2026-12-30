package textbook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	maxJSONBytes   int64 = 64 << 20
	guestUserAgent       = "textbook-sync/2.0"
)

// HTTPStatusError reports a non-200 response without exposing request headers.
type HTTPStatusError struct {
	URL        string
	StatusCode int
	Status     string
	Body       string
}

func (e *HTTPStatusError) Error() string {
	body := strings.Join(strings.Fields(e.Body), " ")
	if len(body) > 240 {
		body = body[:240] + "..."
	}
	if body != "" {
		return fmt.Sprintf("GET %s: HTTP %s: %s", e.URL, e.Status, body)
	}
	return fmt.Sprintf("GET %s: HTTP %s", e.URL, e.Status)
}

// Client is the HTTP client used for public metadata requests.
type Client struct {
	HTTP        *http.Client
	UserAgent   string
	MaxAttempts int
	RetryDelay  time.Duration
}

// NewClient returns a client with conservative retry and timeout settings.
func NewClient() *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 60 * time.Second
	return &Client{
		HTTP: &http.Client{
			Transport: transport,
			Timeout:   20 * time.Minute,
		},
		UserAgent:   guestUserAgent,
		MaxAttempts: 4,
		RetryDelay:  2 * time.Second,
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) attempts() int {
	if c.MaxAttempts > 0 {
		return c.MaxAttempts
	}
	return 1
}

func (c *Client) retryDelay() time.Duration {
	if c.RetryDelay > 0 {
		return c.RetryDelay
	}
	return 2 * time.Second
}

func (c *Client) getJSON(ctx context.Context, rawURL string, dst any) error {
	body, err := c.getBytes(ctx, rawURL, maxJSONBytes)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("decode GET %s: %w", rawURL, err)
	}
	return nil
}

func (c *Client) getBytes(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < c.attempts(); attempt++ {
		resp, err := c.get(ctx, rawURL)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			if attempt+1 == c.attempts() {
				return nil, lastErr
			}
			if err := sleepContext(ctx, retryBackoff(c.retryDelay(), attempt)); err != nil {
				return nil, err
			}
			continue
		}
		if resp.StatusCode == http.StatusOK {
			data, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
			resp.Body.Close()
			if readErr != nil {
				return nil, fmt.Errorf("read GET %s: %w", rawURL, readErr)
			}
			if int64(len(data)) > limit {
				return nil, fmt.Errorf("GET %s: response exceeds %d bytes", rawURL, limit)
			}
			return data, nil
		}
		statusErr := newHTTPStatusError(rawURL, resp)
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if retryableStatus(resp.StatusCode) && attempt+1 < c.attempts() {
			if err := sleepContext(ctx, retryBackoff(c.retryDelay(), attempt)); err != nil {
				return nil, err
			}
			continue
		}
		return nil, statusErr
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("GET %s: no attempt made", rawURL)
}

func (c *Client) get(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build GET %s: %w", rawURL, err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json, */*")
	return c.httpClient().Do(req)
}

func newHTTPStatusError(rawURL string, resp *http.Response) *HTTPStatusError {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	return &HTTPStatusError{URL: rawURL, StatusCode: resp.StatusCode, Status: resp.Status, Body: string(body)}
}

func retryableStatus(code int) bool {
	return code == http.StatusRequestTimeout || code == http.StatusTooManyRequests || code >= 500
}

func retryBackoff(base time.Duration, attempt int) time.Duration {
	delay := base * time.Duration(1<<attempt)
	if delay > 30*time.Second {
		return 30 * time.Second
	}
	return delay
}

func retryAfter(value string) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || seconds <= 0 {
		return 0
	}
	delay := time.Duration(seconds) * time.Second
	if delay > 30*time.Second {
		return 30 * time.Second
	}
	return delay
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
