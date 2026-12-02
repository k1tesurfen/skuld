// Package notion is a thin, typed client for the parts of the Notion API that skuld uses:
// users/me, data sources (schema + query), pages (get/create/update) and blocks.
package notion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

const (
	// BaseURL is the public Notion API.
	BaseURL = "https://api.notion.com/v1"
	// Version is the pinned Notion-Version (verified in the phase 0 spike).
	Version = "2025-09-03"

	// Notion allows an average of 3 requests per second per integration.
	defaultRate  = rate.Limit(3)
	defaultBurst = 3
	maxRetries   = 3
)

// Client talks to the Notion API with a bearer token.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
	limiter *rate.Limiter
	sleep   func(context.Context, time.Duration) error
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithBaseURL overrides the API base URL (used by tests).
func WithBaseURL(u string) ClientOption { return func(c *Client) { c.baseURL = u } }

// WithoutWaits disables the client-side rate limit and the waits between retries (tests).
func WithoutWaits() ClientOption {
	return func(c *Client) {
		c.limiter = rate.NewLimiter(rate.Inf, 1)
		c.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	}
}

// New returns a client for the given token.
func New(token string, opts ...ClientOption) *Client {
	c := &Client{
		baseURL: BaseURL,
		token:   token,
		http:    &http.Client{Timeout: 20 * time.Second},
		limiter: rate.NewLimiter(defaultRate, defaultBurst),
		sleep:   sleepCtx,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// do sends one request (rate limited; 429 and, for idempotent methods, 5xx are retried) and
// decodes the JSON response into out (if non-nil).
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
	}
	// Appending children is a PATCH too, but repeating it would duplicate the blocks.
	idempotent := method == http.MethodGet || (method == http.MethodPatch && !strings.HasSuffix(path, "/children"))
	for attempt := 0; ; attempt++ {
		if err := c.limiter.Wait(ctx); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Notion-Version", Version)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return &NetworkError{Err: err}
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return &NetworkError{Err: err}
		}
		retry := resp.StatusCode == http.StatusTooManyRequests ||
			(idempotent && (resp.StatusCode == 502 || resp.StatusCode == 503 || resp.StatusCode == 504))
		if retry && attempt < maxRetries {
			if err := c.sleep(ctx, retryAfter(resp.Header, attempt)); err != nil {
				return err
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return newAPIError(method, path, resp.StatusCode, data)
		}
		if out != nil {
			if err := json.Unmarshal(data, out); err != nil {
				return fmt.Errorf("decode %s %s: %w", method, path, err)
			}
		}
		return nil
	}
}

func retryAfter(h http.Header, attempt int) time.Duration {
	if s, err := strconv.Atoi(h.Get("Retry-After")); err == nil && s > 0 {
		return time.Duration(s) * time.Second
	}
	return time.Duration(1<<attempt) * time.Second // 1s, 2s, 4s
}

// APIError is a non-2xx response: {"object":"error","status":…,"code":…,"message":…}.
type APIError struct {
	Method  string
	Path    string
	Status  int
	Code    string
	Message string
}

func newAPIError(method, path string, status int, body []byte) *APIError {
	e := &APIError{Method: method, Path: path, Status: status}
	var b struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &b) == nil {
		e.Code, e.Message = b.Code, b.Message
	}
	return e
}

func (e *APIError) Error() string {
	var hint string
	switch e.Status {
	case http.StatusUnauthorized:
		hint = "the token was rejected — run `skuld login`"
	case http.StatusForbidden:
		hint = "the token is not allowed to do this"
	case http.StatusNotFound:
		hint = "not found (or not shared with the token)"
	case http.StatusConflict:
		hint = "conflict, try again"
	case http.StatusTooManyRequests:
		hint = "rate limited, try again in a minute"
	default:
		if e.Status >= 500 {
			hint = "Notion server error"
		} else {
			hint = http.StatusText(e.Status)
		}
	}
	msg := fmt.Sprintf("Notion: %d %s", e.Status, hint)
	if e.Message != "" {
		msg += ": " + e.Message
	}
	return msg
}

// NetworkError means Notion could not be reached at all.
type NetworkError struct{ Err error }

func (e *NetworkError) Error() string { return "Notion not reachable (offline?): " + e.Err.Error() }
func (e *NetworkError) Unwrap() error { return e.Err }

// IsUnreachable reports whether err means Notion could not be reached (network or 5xx).
func IsUnreachable(err error) bool {
	var ne *NetworkError
	if errors.As(err, &ne) {
		return true
	}
	var ae *APIError
	return errors.As(err, &ae) && ae.Status >= 500
}

// IsStatus reports whether err is an APIError with the given status.
func IsStatus(err error, status int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == status
}
