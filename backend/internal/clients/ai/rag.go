package ai

import (
	"context"
	"net/http"
	"time"
)

type RAGStatus struct {
	Status   string `json:"status"`
	Chunks   int    `json:"chunks"`
	Model    string `json:"model"`
	Revision string `json:"revision"`
}
type RAGQuery struct {
	Query    string `json:"query"`
	Language string `json:"language"`
	K        int    `json:"k,omitempty"`
}
type RAGAsk struct {
	RAGQuery
	ExplanationLanguage string `json:"explanation_language,omitempty"`
	UserID              string `json:"user_id,omitempty"`
}
type RAGHit struct {
	ChunkID     string  `json:"chunk_id"`
	Title       string  `json:"title"`
	Heading     string  `json:"heading"`
	Content     string  `json:"content"`
	DocumentURL string  `json:"document_url"`
	Location    string  `json:"location"`
	SourceName  string  `json:"source_name"`
	LicenseName string  `json:"license_name"`
	Similarity  float64 `json:"similarity"`
	Rank        int     `json:"rank"`
	FusionScore float64 `json:"fusion_score"`
}
type RAGCitation struct {
	Label string `json:"label"`
	RAGHit
}
type RAGAnswer struct {
	Status       string        `json:"status"`
	Answer       *string       `json:"answer"`
	Citations    []RAGCitation `json:"citations"`
	Provider     string        `json:"provider,omitempty"`
	LLMRequestID string        `json:"llm_request_id,omitempty"`
	Usage        TokenUsage    `json:"usage"`
}

func (c *LLMClient) RAGStatus(ctx context.Context) (RAGStatus, error) {
	var out RAGStatus
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := c.request(ctx, http.MethodGet, "/internal/rag/status", nil, &out)
	if err == nil && ((out.Status != "indexed" && out.Status != "empty") || out.Chunks < 0 || out.Model == "") {
		err = ErrLLMUnavailable
	}
	return out, err
}
func validHits(hits []RAGHit) bool {
	if len(hits) > 6 {
		return false
	}
	for _, h := range hits {
		if h.ChunkID == "" || h.DocumentURL == "" || h.Content == "" || h.Rank < 1 || h.Similarity < -1 || h.Similarity > 1 {
			return false
		}
	}
	return true
}
func (c *LLMClient) Retrieve(ctx context.Context, in RAGQuery) ([]RAGHit, error) {
	var out struct {
		Hits []RAGHit `json:"hits"`
	}
	if in.Query == "" || in.Language == "" || in.K < 0 || in.K > 6 {
		return nil, ErrLLMRejected
	}
	err := c.request(ctx, http.MethodPost, "/internal/rag/retrieve", in, &out)
	if err == nil && (out.Hits == nil || !validHits(out.Hits)) {
		err = ErrLLMUnavailable
	}
	return out.Hits, err
}
func (c *LLMClient) GroundedAnswer(ctx context.Context, in RAGAsk) (RAGAnswer, error) {
	var out RAGAnswer
	err := c.request(ctx, http.MethodPost, "/internal/rag/answer", in, &out)
	if err != nil {
		return out, err
	}
	if out.Status == "insufficient_context" && out.Answer == nil && len(out.Citations) == 0 {
		return out, nil
	}
	if out.Status != "answered" || out.Answer == nil || *out.Answer == "" || len(out.Citations) == 0 || out.LLMRequestID == "" {
		return RAGAnswer{}, ErrLLMUnavailable
	}
	hits := make([]RAGHit, 0, len(out.Citations))
	for _, cite := range out.Citations {
		if cite.Label == "" {
			return RAGAnswer{}, ErrLLMUnavailable
		}
		hits = append(hits, cite.RAGHit)
	}
	if !validHits(hits) {
		return RAGAnswer{}, ErrLLMUnavailable
	}
	return out, nil
}
