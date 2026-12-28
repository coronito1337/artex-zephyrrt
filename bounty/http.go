package bounty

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
)

const (
	userAgent      = "ZephyrRT-Bounty/1.0"
	maxBodyBytes   = 16 << 20
	requestTimeout = 30 * time.Second
)

// httpDo performs one request with a bounded body and a small 429/503 retry.
// The URL is always a constant platform endpoint; no user-supplied host is
// fetched. auth mutates the request with the platform credentials.
func httpDo(ctx context.Context, method, url string, body any, auth func(*http.Request)) ([]byte, int, error) {
	client := &http.Client{Timeout: requestTimeout}
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(payload))
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", userAgent)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if auth != nil {
			auth(req)
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, 0, err
		}
		data, readErr := io.ReadAll(io.LimitReader(res.Body, maxBodyBytes+1))
		retryAfter := res.Header.Get("Retry-After")
		res.Body.Close()
		if readErr != nil {
			return nil, res.StatusCode, readErr
		}
		if len(data) > maxBodyBytes {
			return nil, res.StatusCode, errors.New("platform response is too large")
		}
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
			return data, res.StatusCode, ErrUnauthorized
		}
		if (res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500) && attempt < 2 {
			wait := time.Duration(1<<attempt) * time.Second
			if n, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && n > 0 && n <= 30 {
				wait = time.Duration(n) * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, res.StatusCode, ctx.Err()
			case <-time.After(wait):
			}
			lastErr = fmt.Errorf("platform returned %d", res.StatusCode)
			continue
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return data, res.StatusCode, fmt.Errorf("platform returned %d: %s", res.StatusCode, snippet(data))
		}
		return data, res.StatusCode, nil
	}
	return nil, 0, lastErr
}

func snippet(data []byte) string {
	s := strings.TrimSpace(string(data))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

func decodeJSON(data []byte, v any) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return errors.New("platform returned an empty response")
	}
	return json.Unmarshal(data, v)
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return ""
	}
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func boolValue(v any) bool {
	b, _ := v.(bool)
	return b
}
