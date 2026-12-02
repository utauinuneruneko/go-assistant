package handler

import (
    "net/http"

    "github.com/gin-gonic/gin"
)

// AskHandler handles /api/ask — the main RAG entry point (placeholder).
type AskHandler struct{}

// NewAskHandler constructs the handler.
func NewAskHandler() *AskHandler {
    return &AskHandler{}
}

// Ask POST /api/ask
// 本轮仅占位实现，返回 200 + placeholder 说明。
// 下一阶段会接入 rag.Service，做 workspace-level 检索 + Ollama 问答。
func (h *AskHandler) Ask(c *gin.Context) {
    // 预留：后续会 bind {workspace_id, question, options} 到 DTO。
    ok(c, http.StatusOK, gin.H{
        "message": "placeholder — RAG pipeline not yet wired up",
        "todo":    "wire internal/rag.Service here",
    })
}
