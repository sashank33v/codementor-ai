package ai

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// LLMClient is server-to-server only. Never expose its credential to browsers.
type LLMClient struct {
	base  *Client
	token string
	http  *http.Client
}

type GenerationRequest struct {
	Task                string `json:"task"`
	UserInput           string `json:"user_input"`
	Context             string `json:"context,omitempty"`
	ExplanationLanguage string `json:"explanation_language,omitempty"`
	Output              string `json:"output,omitempty"`
	MaxOutputTokens     int    `json:"max_output_tokens,omitempty"`
	UserID              string `json:"user_id,omitempty"`
}

type TokenUsage struct {
	InputTokens       *int64 `json:"input_tokens"`
	OutputTokens      *int64 `json:"output_tokens"`
	TotalTokens       *int64 `json:"total_tokens"`
	ReasoningTokens   *int64 `json:"reasoning_tokens"`
	CachedInputTokens *int64 `json:"cached_input_tokens"`
}

type Attempt struct {
	Provider  string     `json:"provider"`
	Model     string     `json:"model"`
	Status    string     `json:"status"`
	ErrorCode string     `json:"error_code,omitempty"`
	Usage     TokenUsage `json:"usage"`
	LatencyMS int64      `json:"latency_ms"`
}

type GenerationResponse struct {
	RequestID     string  `json:"request_id"`
	Provider      string  `json:"provider"`
	Model         string  `json:"model"`
	PromptVersion string  `json:"prompt_version"`
	Text          *string `json:"text"`
	Structured    *struct {
		Answer string `json:"answer"`
	} `json:"structured"`
	Usage            TokenUsage `json:"usage"`
	Attempts         []Attempt  `json:"attempts"`
	KnownTotalTokens int64      `json:"known_total_tokens"`
	UsageComplete    bool       `json:"usage_complete"`
}

type LLMStatus struct {
	Status    string   `json:"status"`
	Providers []string `json:"providers"`
}

var ErrLLMUnavailable = errors.New("LLM service unavailable")
var ErrLLMBusy = errors.New("LLM service capacity or budget exceeded")
var ErrLLMRejected = errors.New("LLM request rejected")

func NewLLM(baseURL, token string) (*LLMClient, error) {
	key, err := hex.DecodeString(token)
	if err != nil || len(key) != 32 {
		return nil, errors.New("invalid LLM internal credential")
	}
	base, err := New(baseURL)
	if err != nil {
		return nil, err
	}
	client := *base.httpClient
	client.Timeout = 80 * time.Second
	return &LLMClient{base: base, token: token, http: &client}, nil
}

func (c *LLMClient) Close() { c.base.Close() }

func (c *LLMClient) request(ctx context.Context, method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil || len(b) > 65536 {
			return ErrLLMRejected
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base.baseURL+path, body)
	if err != nil {
		return ErrLLMUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return ErrLLMUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 429:
		return ErrLLMBusy
	case 400, 413, 415, 422:
		return ErrLLMRejected
	default:
		return ErrLLMUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 262145))
	if err != nil || len(b) > 262144 || json.Unmarshal(b, out) != nil {
		return ErrLLMUnavailable
	}
	return nil
}

func (c *LLMClient) Status(ctx context.Context) (LLMStatus, error) {
	var result LLMStatus
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := c.request(ctx, http.MethodGet, "/internal/llm/status", nil, &result)
	if err == nil && result.Status != "configured" && result.Status != "disabled" {
		err = ErrLLMUnavailable
	}
	return result, err
}

func (c *LLMClient) Generate(ctx context.Context, input GenerationRequest) (GenerationResponse, error) {
	var result GenerationResponse
	if input.UserInput == "" || len(input.UserInput)+len(input.Context) > 32768 {
		return result, ErrLLMRejected
	}
	err := c.request(ctx, http.MethodPost, "/internal/llm/generate", input, &result)
	if err != nil {
		return result, err
	}
	if result.RequestID == "" || result.Model == "" || result.PromptVersion == "" || len(result.Attempts) < 1 || len(result.Attempts) > 3 || (result.Provider != "gemini" && result.Provider != "groq" && result.Provider != "ollama") {
		return GenerationResponse{}, ErrLLMUnavailable
	}
	if input.Output == "json" {
		if result.Structured == nil || result.Structured.Answer == "" || result.Text != nil {
			return GenerationResponse{}, ErrLLMUnavailable
		}
	} else if result.Text == nil || *result.Text == "" || result.Structured != nil {
		return GenerationResponse{}, ErrLLMUnavailable
	}
	return result, nil
}
