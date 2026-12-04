// Package rag contains the Ollama HTTP client, the text chunker and the
// embedding indexer used to build the RAG corpus.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// errEndpointNotFound signals that /api/embed is unavailable (old Ollama),
// in which case the client falls back to the legacy /api/embeddings endpoint.
var errEndpointNotFound = errors.New("ollama /api/embed not found")

// httpError carries a non-2xx Ollama response.
type httpError struct {
	StatusCode int
	Body       string
}

func (e *httpError) Error() string {
	return fmt.Sprintf("ollama http %d: %s", e.StatusCode, e.Body)
}

// Client talks to an Ollama server over HTTP.
type Client struct {
	BaseURL    string // e.g. http://localhost:11434
	HTTPClient *http.Client
	Model      string // default model for /api/generate
	EmbedModel string // e.g. "nomic-embed-text"
}

// NewClient constructs a client with sensible defaults.
func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		HTTPClient: &http.Client{Timeout: 60 * time.Second},
		Model:      "llama3",
		EmbedModel: "nomic-embed-text",
	}
}

type embedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embedResponse struct {
	Embeddings [][]float64 `json:"embeddings"`
}

type legacyEmbedRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
}

type legacyEmbedResponse struct {
	Embedding []float64 `json:"embedding"`
}

// Embed converts a batch of texts into vectors via /api/embed.
// Results are returned in the same order as inputs.
func (c *Client) Embed(ctx context.Context, model string, inputs []string) ([][]float64, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if model == "" {
		model = c.EmbedModel
	}

	embs, err := c.embedModern(ctx, model, inputs)
	if errors.Is(err, errEndpointNotFound) {
		return c.embedLegacy(ctx, model, inputs)
	}
	return embs, err
}

// embedModern calls POST /api/embed with retry on transient errors.
func (c *Client) embedModern(ctx context.Context, model string, inputs []string) ([][]float64, error) {
	body, err := json.Marshal(embedRequest{Model: model, Input: inputs})
	if err != nil {
		return nil, err
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, backoff(attempt)); err != nil {
				return nil, err
			}
		}
		embs, err := c.postModern(ctx, body, len(inputs))
		if err == nil {
			return embs, nil
		}
		lastErr = err
		if !retryable(err) {
			break
		}
	}
	return nil, lastErr
}

func (c *Client) postModern(ctx context.Context, body []byte, want int) ([][]float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusNotFound {
		return nil, errEndpointNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newHTTPError(resp.StatusCode, data)
	}

	var out embedResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode embed response: %w", err)
	}
	if len(out.Embeddings) != want {
		return nil, fmt.Errorf("ollama returned %d embeddings for %d inputs", len(out.Embeddings), want)
	}
	return out.Embeddings, nil
}

// embedLegacy is the fallback for Ollama versions without /api/embed:
// one request per input against /api/embeddings.
func (c *Client) embedLegacy(ctx context.Context, model string, inputs []string) ([][]float64, error) {
	out := make([][]float64, 0, len(inputs))
	for _, text := range inputs {
		body, err := json.Marshal(legacyEmbedRequest{Model: model, Prompt: text})
		if err != nil {
			return nil, err
		}
		vec, err := c.postLegacy(ctx, body)
		if err != nil {
			return nil, err
		}
		out = append(out, vec)
	}
	return out, nil
}

func (c *Client) postLegacy(ctx context.Context, body []byte) ([]float64, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, backoff(attempt)); err != nil {
				return nil, err
			}
		}
		vec, err := c.doLegacy(ctx, body)
		if err == nil {
			return vec, nil
		}
		lastErr = err
		if !retryable(err) {
			break
		}
	}
	return nil, lastErr
}

func (c *Client) doLegacy(ctx context.Context, body []byte) ([]float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newHTTPError(resp.StatusCode, data)
	}

	var out legacyEmbedResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode legacy embed response: %w", err)
	}
	if len(out.Embedding) == 0 {
		return nil, errors.New("ollama returned an empty embedding")
	}
	return out.Embedding, nil
}

// ChatMessage is a single message in an Ollama chat conversation.
type ChatMessage struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []ChatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

type chatResponse struct {
	Message ChatMessage `json:"message"`
}

// Chat runs a non-streaming chat completion via POST /api/chat and returns the
// assistant message content.
func (c *Client) Chat(ctx context.Context, model string, messages []ChatMessage) (string, error) {
	if model == "" {
		model = c.Model
	}
	body, err := json.Marshal(chatRequest{Model: model, Messages: messages, Stream: false})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", newHTTPError(resp.StatusCode, data)
	}

	var out chatResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("decode chat response: %w", err)
	}
	answer := strings.TrimSpace(out.Message.Content)
	if answer == "" {
		return "", errors.New("ollama returned an empty chat response")
	}
	return answer, nil
}

func newHTTPError(status int, data []byte) error {
	msg := strings.TrimSpace(string(data))
	if strings.Contains(strings.ToLower(msg), "support embedding") {
		msg = "model does not support embeddings — run `ollama pull nomic-embed-text` " +
			"and pass --embed-model accordingly: " + msg
	}
	return &httpError{StatusCode: status, Body: msg}
}

// retryable reports whether an error is worth retrying (network or 5xx).
func retryable(err error) bool {
	var he *httpError
	if errors.As(err, &he) {
		return he.StatusCode >= 500
	}
	return true // network / timeout errors
}

func backoff(attempt int) time.Duration {
	return time.Duration(200*(1<<uint(attempt-1))) * time.Millisecond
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
