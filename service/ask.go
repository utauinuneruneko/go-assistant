package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/utauinuneruneko/go-assistant/integration/ollama"
	"github.com/utauinuneruneko/go-assistant/models"
	"github.com/utauinuneruneko/go-assistant/repository"
)

// Service retrieves relevant chunks and asks Ollama to answer with them.
type Service struct {
	store      repository.Store
	client     *ollama.Client
	embedModel string
	chatModel  string
}

// NewService wires retrieval + generation.
func NewService(s repository.Store, c *ollama.Client, embedModel, chatModel string) *Service {
	if embedModel == "" {
		embedModel = "nomic-embed-text"
	}
	if chatModel == "" {
		chatModel = "qwen2.5:0.5b"
	}
	return &Service{
		store:      s,
		client:     c,
		embedModel: embedModel,
		chatModel:  chatModel,
	}
}

// Ask answers question using the topK most similar chunks of a workspace.
func (s *Service) Ask(ctx context.Context, workspaceID int64, question string, topK int) (*models.AskResult, error) {
	if _, err := s.store.GetWorkspace(workspaceID); err != nil {
		return nil, err // sql.ErrNoRows -> 404 in the handler
	}

	chunks, err := s.store.ListChunksByWorkspace(workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list chunks: %w", err)
	}

	candidates := make([]scoredChunk, 0, len(chunks))
	for _, ch := range chunks {
		if ch.EmbeddingJSON == "" {
			continue
		}
		var vec []float64
		if err := json.Unmarshal([]byte(ch.EmbeddingJSON), &vec); err != nil || len(vec) == 0 {
			continue // skip malformed rows instead of failing the whole request
		}
		candidates = append(candidates, scoredChunk{chunk: ch, vec: vec})
	}
	if len(candidates) == 0 {
		return nil, models.ErrNoChunks
	}

	vecs, err := s.client.Embed(ctx, s.embedModel, []string{question})
	if err != nil {
		return nil, fmt.Errorf("embed question: %w", err)
	}
	if len(vecs) != 1 || len(vecs[0]) == 0 {
		return nil, errors.New("ollama returned no embedding for the question")
	}
	queryVec := vecs[0]

	for i := range candidates {
		candidates[i].score = cosineSimilarity(queryVec, candidates[i].vec)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score == candidates[j].score {
			return candidates[i].chunk.ID < candidates[j].chunk.ID
		}
		return candidates[i].score > candidates[j].score
	})

	if topK <= 0 {
		topK = 5
	}
	if topK > len(candidates) {
		topK = len(candidates)
	}
	top := candidates[:topK]

	filenames := s.filenamesFor(top)

	prompt := buildPrompt(question, top, filenames)
	answer, err := s.client.Chat(ctx, s.chatModel, []ollama.ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: prompt},
	})
	if err != nil {
		return nil, fmt.Errorf("chat: %w", err)
	}

	citations := make([]models.Citation, 0, len(top))
	for i, sc := range top {
		citations = append(citations, models.Citation{
			Rank:       i + 1,
			ChunkID:    sc.chunk.ID,
			FileID:     sc.chunk.FileID,
			Filename:   filenames[sc.chunk.FileID],
			ChunkIndex: sc.chunk.ChunkIndex,
			Score:      sc.score,
			Content:    sc.chunk.Content,
		})
	}

	return &models.AskResult{Answer: answer, Citations: citations}, nil
}

type scoredChunk struct {
	chunk models.Chunk
	vec   []float64
	score float64
}

// filenamesFor resolves filenames for the selected chunks (best effort).
func (s *Service) filenamesFor(top []scoredChunk) map[int64]string {
	names := make(map[int64]string, len(top))
	for _, sc := range top {
		id := sc.chunk.FileID
		if _, done := names[id]; done {
			continue
		}
		f, err := s.store.GetFile(id)
		if err != nil {
			names[id] = "" // best effort: citation still carries file_id
			continue
		}
		names[id] = f.Filename
	}
	return names
}

// cosineSimilarity computes dot(a,b)/(|a|*|b|). Zero vectors score 0.
func cosineSimilarity(a, b []float64) float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	if n == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := 0; i < n; i++ {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

const systemPrompt = "You are a careful assistant answering questions over a private document collection. " +
	"Use only the provided context passages, answer in the same language as the question, " +
	"and cite the passages you used with [1], [2], ... markers."

// buildPrompt assembles the RAG prompt from the selected chunks.
func buildPrompt(question string, top []scoredChunk, filenames map[int64]string) string {
	var b strings.Builder
	b.WriteString("Context passages:\n\n")
	for i, sc := range top {
		name := filenames[sc.chunk.FileID]
		if name == "" {
			name = fmt.Sprintf("file#%d", sc.chunk.FileID)
		}
		fmt.Fprintf(&b, "[%d] (source: %s, chunk %d)\n%s\n\n", i+1, name, sc.chunk.ChunkIndex, sc.chunk.Content)
	}
	b.WriteString("Question: ")
	b.WriteString(question)
	b.WriteString("\n\nAnswer using only the context above. If the context does not contain the answer, " +
		"say that the information is not available in the documents.")
	return b.String()
}
