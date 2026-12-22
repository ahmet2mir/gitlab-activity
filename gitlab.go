package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Item is a raw API object. Numbers are kept as json.Number so that ids
// round-trip exactly and every field returned by GitLab is preserved.
type Item = map[string]any

// Client is a minimal GitLab REST API v4 client.
// Every request goes through a shared semaphore (at most `concurrency` calls
// in flight) and a minimum interval between request starts, so the instance
// is never hammered whatever the number of goroutines.
type Client struct {
	base  string
	token string
	http  *http.Client

	sem      chan struct{}
	interval time.Duration
	mu       sync.Mutex
	next     time.Time
}

func NewClient(baseURL, token string, concurrency int, rate float64) *Client {
	c := &Client{
		base:  strings.TrimRight(baseURL, "/") + "/api/v4",
		token: token,
		http:  &http.Client{Timeout: 120 * time.Second},
		sem:   make(chan struct{}, max(1, concurrency)),
	}
	if rate > 0 {
		c.interval = time.Duration(float64(time.Second) / rate)
	}
	return c
}

// acquire blocks until a concurrency slot is free and the rate allows a new
// request; the returned function releases the slot.
func (c *Client) acquire(ctx context.Context) (func(), error) {
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	c.mu.Lock()
	now := time.Now()
	start := c.next
	if start.Before(now) {
		start = now
	}
	c.next = start.Add(c.interval)
	c.mu.Unlock()
	select {
	case <-time.After(time.Until(start)):
	case <-ctx.Done():
		<-c.sem
		return nil, ctx.Err()
	}
	return func() { <-c.sem }, nil
}

// APIError is returned for non-2xx responses.
type APIError struct {
	Status int
	Path   string
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("GET %s: %d %s", e.Path, e.Status, strings.TrimSpace(e.Body))
}

func decode(data []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(out)
}

// get performs a GET request with retries on rate limiting and server errors.
func (c *Client) get(ctx context.Context, path string, q url.Values, out any) (http.Header, error) {
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	backoff := 2 * time.Second
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("PRIVATE-TOKEN", c.token)
		req.Header.Set("User-Agent", "gitlab-activity")

		release, err := c.acquire(ctx)
		if err != nil {
			return nil, err
		}
		resp, err := c.http.Do(req)
		var body []byte
		if err == nil {
			body, err = io.ReadAll(resp.Body)
			resp.Body.Close()
		}
		release()
		retryable := err != nil || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		if retryable && attempt < 6 {
			wait := backoff
			if resp != nil {
				if s, convErr := strconv.Atoi(resp.Header.Get("Retry-After")); convErr == nil && s > 0 {
					wait = time.Duration(s) * time.Second
				}
			}
			log.Printf("  retrying %s in %s (attempt %d)", path, wait, attempt)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
			backoff *= 2
			continue
		}
		if err != nil {
			return nil, err
		}
		if resp.StatusCode/100 != 2 {
			return nil, &APIError{Status: resp.StatusCode, Path: path, Body: string(body)}
		}
		if out != nil {
			if err := decode(body, out); err != nil {
				return nil, fmt.Errorf("decode %s: %w", path, err)
			}
		}
		return resp.Header, nil
	}
}

// collect walks every page of an offset-paginated endpoint.
func (c *Client) collect(ctx context.Context, path string, q url.Values) ([]Item, error) {
	params := url.Values{}
	for k, v := range q {
		params[k] = v
	}
	params.Set("per_page", "100")
	var all []Item
	for page := "1"; page != ""; {
		params.Set("page", page)
		var items []Item
		h, err := c.get(ctx, path, params, &items)
		if err != nil {
			return all, err
		}
		all = append(all, items...)
		if len(items) == 0 {
			break
		}
		page = h.Get("X-Next-Page")
	}
	return all, nil
}

// str returns a field of a raw item as a string ("" when absent or null).
func str(it Item, key string) string {
	switch v := it[key].(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}
