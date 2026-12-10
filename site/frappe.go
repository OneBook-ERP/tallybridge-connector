// Package site is the connector's client for the Tally ERPNext Sync Frappe app that runs on the
// customer's ERPNext site. It replaces the old cloud middleware: every call goes straight to
// /api/method/tally_erpnext_sync.api.connector.<method> with an API key/secret.
package site

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const methodPrefix = "/api/method/tally_erpnext_sync.api.connector."

// Client talks to one ERPNext site.
type Client struct {
	BaseURL string
	Token   string // "key:secret"
	HTTP    *http.Client
}

// New builds a client from the site URL and an API key/secret pair.
func New(baseURL, apiKey, apiSecret string) *Client {
	return FromToken(baseURL, apiKey+":"+apiSecret)
}

// FromToken builds a client from the site URL and a "key:secret" token.
func FromToken(baseURL, token string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// Call invokes a whitelisted method. params is sent as the JSON body; the method's return value
// (Frappe's "message" field) is decoded into out when out is non-nil.
func (c *Client) Call(ctx context.Context, method string, params map[string]interface{}, out interface{}) error {
	if c.BaseURL == "" || c.Token == "" {
		return fmt.Errorf("ERPNext site is not configured")
	}
	if params == nil {
		params = map[string]interface{}{}
	}
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+methodPrefix+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "token "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d: %s", method, resp.StatusCode, describeError(data))
	}
	if out == nil {
		return nil
	}
	var envelope struct {
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%s: unreadable response: %w", method, err)
	}
	if len(envelope.Message) == 0 {
		return nil
	}
	return json.Unmarshal(envelope.Message, out)
}

// Ping checks that the site is reachable and the credentials work.
func (c *Client) Ping(ctx context.Context) error {
	return c.Call(ctx, "ping", nil, nil)
}

// describeError pulls the human readable part out of a Frappe error body.
func describeError(data []byte) string {
	var e struct {
		Exception      string `json:"exception"`
		ServerMessages string `json:"_server_messages"`
	}
	if json.Unmarshal(data, &e) == nil {
		if e.ServerMessages != "" {
			var msgs []string
			if json.Unmarshal([]byte(e.ServerMessages), &msgs) == nil && len(msgs) > 0 {
				var m struct {
					Message string `json:"message"`
				}
				if json.Unmarshal([]byte(msgs[0]), &m) == nil && m.Message != "" {
					return m.Message
				}
			}
		}
		if e.Exception != "" {
			return e.Exception
		}
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
