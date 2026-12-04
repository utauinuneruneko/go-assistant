package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/utauinuneruneko/go-assistant/models"
)

// AskService is the retrieval + generation entry point used by AskHandler.
type AskService interface {
	Ask(ctx context.Context, workspaceID int64, question string, topK int) (*models.AskResult, error)
}

// AskHandler handles POST /api/workspaces/:id/ask.
type AskHandler struct {
	service AskService
}

// NewAskHandler constructs the handler.
func NewAskHandler(svc AskService) *AskHandler {
	return &AskHandler{service: svc}
}

// AskRequest is the ask endpoint payload.
type AskRequest struct {
	Question string `json:"question" binding:"required"`
	TopK     int    `json:"top_k"`
}

// Ask POST /api/workspaces/:id/ask
// Embeds the question, retrieves the top_k most similar chunks of the workspace
// by cosine similarity, then asks the chat model to answer with those chunks.
func (h *AskHandler) Ask(c *gin.Context) {
	workspaceID, err := parseID(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	var req AskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	req.Question = strings.TrimSpace(req.Question)
	if req.Question == "" {
		fail(c, http.StatusBadRequest, "bad_request", "question must not be empty")
		return
	}

	topK := req.TopK
	if topK <= 0 {
		topK = 5
	}
	if topK > 50 {
		topK = 50
	}

	result, err := h.service.Ask(c.Request.Context(), workspaceID, req.Question, topK)
	if err != nil {
		switch {
		case errors.Is(err, sql.ErrNoRows):
			fail(c, http.StatusNotFound, "not_found", "workspace not found")
		case errors.Is(err, models.ErrNoChunks):
			fail(c, http.StatusBadRequest, "no_chunks",
				"workspace has no indexed chunks yet — upload a text file and wait for embedding to finish")
		default:
			fail(c, http.StatusInternalServerError, "rag_error", err.Error())
		}
		return
	}

	ok(c, http.StatusOK, result)
}
