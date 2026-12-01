package push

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

// ExpoConfig configures Expo Push Notifications delivery for frontend/app mobile clients.
type ExpoConfig struct {
	Endpoint    string
	AccessToken string
	Enabled     bool
	Timeout     time.Duration
}

// ExpoClient implements agent.PushNotifier using the Expo Push API.
type ExpoClient struct {
	endpoint    string
	accessToken string
	enabled     bool
	httpClient  *http.Client
}

// NewExpoClient builds an Expo Push Notification adapter.
func NewExpoClient(cfg ExpoConfig) *ExpoClient {
	ep := strings.TrimSpace(cfg.Endpoint)
	if ep == "" {
		ep = "https://exp.host/--/api/v2/push/send"
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &ExpoClient{
		endpoint:    ep,
		accessToken: strings.TrimSpace(cfg.AccessToken),
		enabled:     cfg.Enabled,
		httpClient:  &http.Client{Timeout: timeout},
	}
}

type expoPushMessage struct {
	To    string         `json:"to"`
	Sound string         `json:"sound,omitempty"`
	Title string         `json:"title,omitempty"`
	Body  string         `json:"body"`
	Data  map[string]any `json:"data,omitempty"`
}

// SendMessagePush delivers a push notification to all provided Expo Push Tokens in batches of 100.
func (c *ExpoClient) SendMessagePush(ctx context.Context, tokens []string, title, body string, data map[string]any) error {
	if c == nil || !c.enabled || len(tokens) == 0 {
		return nil
	}
	msgs := make([]expoPushMessage, 0, len(tokens))
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		msgs = append(msgs, expoPushMessage{
			To:    tok,
			Sound: "default",
			Title: title,
			Body:  body,
			Data:  data,
		})
	}
	if len(msgs) == 0 {
		return nil
	}

	const batchSize = 100
	for start := 0; start < len(msgs); start += batchSize {
		end := min(start+batchSize, len(msgs))
		payload, err := json.Marshal(msgs[start:end])
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		if c.accessToken != "" {
			req.Header.Set("Authorization", "Bearer "+c.accessToken)
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("send expo push: %w", err)
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("expo push status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}
	}
	return nil
}
