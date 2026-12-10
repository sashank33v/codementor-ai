package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	healthTimeout      = 3 * time.Second
	maxHealthBodyBytes = 64 * 1024
)

type Client struct {
	baseURL    string
	httpClient *http.Client
}

type HealthResponse struct {
	Status    string `json:"status"`
	Service   string `json:"service"`
	Version   string `json:"version"`
	Timestamp string `json:"timestamp"`

	Dependencies map[string]struct {
		Status string `json:"status"`
	} `json:"dependencies"`
}

// Initialize reusable HTTP client.
func New(baseURL string) (*Client, error) {

	parsedURL, err := url.Parse(
		strings.TrimSpace(baseURL),
	)

	if err != nil ||
		parsedURL.Hostname() == "" ||
		(parsedURL.Scheme != "http" &&
			parsedURL.Scheme != "https") ||
		parsedURL.User != nil ||
		parsedURL.RawQuery != "" ||
		parsedURL.ForceQuery ||
		parsedURL.Fragment != "" ||
		(parsedURL.Path != "" && parsedURL.Path != "/") {

		return nil, errors.New("invalid AI_SERVICE_URL")
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()

	transport.Proxy = nil

	return &Client{
		baseURL: strings.TrimRight(
			parsedURL.String(),
			"/",
		),

		httpClient: &http.Client{
			Transport: transport,
			Timeout:   healthTimeout,

			CheckRedirect: func(
				req *http.Request,
				via []*http.Request,
			) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// Close idle HTTP connections.
func (c *Client) Close() {
	c.httpClient.CloseIdleConnections()
}

// Check Python application health.
func (c *Client) Health(
	ctx context.Context,
) (*HealthResponse, error) {

	return c.checkStatus(ctx, "/health", "healthy")
}

// Common HTTP request and response validation.
func (c *Client) checkStatus(
	ctx context.Context,
	path string,
	expectedStatus string,
) (*HealthResponse, error) {

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		c.baseURL+path,
		nil,
	)

	if err != nil {
		return nil, errors.New(
			"failed to create AI service request",
		)
	}

	request.Header.Set("Accept", "application/json")

	response, err := c.httpClient.Do(request)

	if err != nil {
		return nil, errors.New(
			"AI service connection failed",
		)
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, errors.New(
			"AI service returned unsuccessful status",
		)
	}

	body, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			maxHealthBodyBytes+1,
		),
	)

	if err != nil {
		return nil, errors.New(
			"failed to read AI service response",
		)
	}

	if len(body) > maxHealthBodyBytes {
		return nil, errors.New(
			"AI service response exceeded size limit",
		)
	}

	var health HealthResponse

	if err := json.Unmarshal(body, &health); err != nil {
		return nil, errors.New(
			"invalid AI service response",
		)
	}

	if health.Status != expectedStatus ||
		health.Service != "codementor-ai-service" {

		return nil, errors.New(
			"AI service status or identity is unexpected",
		)
	}

	return &health, nil
}

// Verify Python application liveness.
func (c *Client) Ping(ctx context.Context) error {

	_, err := c.Health(ctx)

	return err
}

// Verify Python service and its database readiness.
func (c *Client) ReadyPing(
	ctx context.Context,
) error {

	response, err := c.checkStatus(
		ctx,
		"/ready",
		"ready",
	)

	if err != nil {
		return err
	}

	database, exists := response.Dependencies["postgresql"]

	if !exists || database.Status != "up" {
		return errors.New(
			"AI database dependency is unavailable",
		)
	}

	return nil
}
