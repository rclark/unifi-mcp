package unifi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/coder/websocket"
)

const maxMessageBytes = 1 << 20

// Subscribe opens a WebSocket at base+path. It passes each message to fn until
// fn returns false or ctx ends. The end of ctx after connecting is not an error.
func (c *Client) Subscribe(ctx context.Context, path string, query url.Values, fn func([]byte) bool) error {
	u := c.base.JoinPath(path)
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}

	hc := *c.http
	hc.Timeout = 0
	conn, resp, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{
		HTTPClient: &hc,
		HTTPHeader: http.Header{"X-API-Key": {c.apiKey}, "User-Agent": {c.userAgent}},
	})
	if err != nil {
		if resp != nil && resp.StatusCode >= 300 {
			return &APIError{Method: http.MethodGet, URL: u.Redacted(), StatusCode: resp.StatusCode}
		}
		return fmt.Errorf("unifi: connecting to %s: %w", u.Redacted(), err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxMessageBytes)

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ce websocket.CloseError
			if errors.As(err, &ce) && ce.Code == websocket.StatusNormalClosure {
				return nil
			}
			return fmt.Errorf("unifi: reading from %s: %w", u.Redacted(), err)
		}
		if !fn(data) {
			return conn.Close(websocket.StatusNormalClosure, "")
		}
	}
}
