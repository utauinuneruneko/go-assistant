// Package rag contains the Ollama HTTP client and RAG pipeline interfaces.
// 本轮仅定义占位结构体和接口，真正的 embedding / retrieval / generation
// 实现留到下一阶段接入。
package rag

import "net/http"

// OllamaClient talks to an Ollama server over HTTP.
type OllamaClient struct {
    BaseURL    string       // e.g. http://localhost:11434
    HTTPClient *http.Client
    Model      string       // default model for /api/generate
    EmbedModel string       // e.g. "nomic-embed-text"
}

// NewOllamaClient constructs a client with sensible defaults.
func NewOllamaClient(baseURL string) *OllamaClient {
    return &OllamaClient{
        BaseURL:    baseURL,
        HTTPClient: &http.Client{},
        Model:      "llama3",
        EmbedModel: "nomic-embed-text",
    }
}
