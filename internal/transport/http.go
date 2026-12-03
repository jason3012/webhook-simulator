package transport

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

type Client struct {
	http *http.Client
}

func NewClient(timeout time.Duration) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Client{http: &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

func (client *Client) Send(ctx context.Context, route, deliveryID, payload string) (int, error) {
	status, _, err := client.SendWithRetryAfter(ctx, route, deliveryID, payload)
	return status, err
}

func (client *Client) SendWithRetryAfter(ctx context.Context, route, deliveryID, payload string) (int, string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, route, bytes.NewBufferString(payload))
	if err != nil {
		return 0, "", err
	}
	ip := net.ParseIP(request.URL.Hostname())
	if request.URL.Scheme != "http" || !ip.IsLoopback() || request.URL.User != nil {
		return 0, "", fmt.Errorf("fixture routes must use loopback HTTP")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Webhook-Delivery-ID", deliveryID)
	response, err := client.http.Do(request)
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close()
	if _, err := io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10)); err != nil {
		return 0, "", fmt.Errorf("read response: %w", err)
	}
	return response.StatusCode, response.Header.Get("Retry-After"), nil
}
