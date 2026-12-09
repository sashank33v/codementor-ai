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
}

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

		return nil, errors.New(
			"invalid AI_SERVICE_URL",
		)
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()

	// Internal service traffic should not use external proxies.
	transport.Proxy = nil

	return &Client{
		baseURL: strings.TrimRight(
			parsedURL.String(),
			"/",
		),

		httpClient: &http.Client{
			Transport: transport,
			Timeout:   healthTimeout,

			// Do not follow unexpected redirects.
			CheckRedirect: func(
				req *http.Request,
				via []*http.Request,
			) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *Client) Close() {
	c.httpClient.CloseIdleConnections()
}

func (c *Client) Health(
	ctx context.Context,
) (*HealthResponse, error) {

	// Construct HTTP request.
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		c.baseURL+"/health",
		nil,
	)

	if err != nil {
		return nil, errors.New(
			"failed to create AI health request",
		)
	}

	request.Header.Set(
		"Accept",
		"application/json",
	)

	// Execute HTTP request.
	response, err := c.httpClient.Do(request)

	if err != nil {
		return nil, errors.New(
			"AI service connection failed",
		)
	}

	defer response.Body.Close()

	// Validate HTTP status.
	if response.StatusCode != http.StatusOK {
		return nil, errors.New(
			"AI service returned unsuccessful status",
		)
	}

	// Limit response body size.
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

	// Decode JSON response.
	var health HealthResponse

	if err := json.Unmarshal(body, &health); err != nil {
		return nil, errors.New(
			"invalid AI service health response",
		)
	}

	// Validate service identity and health.
	if health.Status != "healthy" ||
		health.Service != "codementor-ai-service" {

		return nil, errors.New(
			"AI service is unhealthy or unexpected",
		)
	}

	return &health, nil
}

func (c *Client) Ping(ctx context.Context) error {

	_, err := c.Health(ctx)

	return err
}
