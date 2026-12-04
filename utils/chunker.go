package utils

import "strings"

// Chunker splits a document into overlapping character windows.
// Character (rune) based splitting keeps CJK text intact — never split on bytes.
type Chunker struct {
	ChunkSize int // target window size in runes
	Overlap   int // runes shared between adjacent windows
	MaxChunks int // hard cap per file, guards against abuse
}

// NewChunker builds a Chunker, applying defaults for non-positive values.
func NewChunker(size, overlap, max int) *Chunker {
	if size <= 0 {
		size = 800
	}
	if overlap < 0 || overlap >= size {
		overlap = size / 8
	}
	if max <= 0 {
		max = 500
	}
	return &Chunker{ChunkSize: size, Overlap: overlap, MaxChunks: max}
}

// Split returns the text broken into overlapping chunks, trimmed and non-empty.
func (c *Chunker) Split(text string) []string {
	text = normalizeText(text)
	if text == "" {
		return nil
	}

	runes := []rune(text)
	if len(runes) <= c.ChunkSize {
		return []string{text}
	}

	chunks := make([]string, 0, len(runes)/c.ChunkSize+1)
	for start := 0; start < len(runes); {
		end := start + c.ChunkSize
		if end > len(runes) {
			end = len(runes)
		}

		// Prefer a natural boundary in the latter half of the window.
		if end < len(runes) {
			for i := end; i > start+c.ChunkSize/2; i-- {
				if isBreakRune(runes[i-1]) {
					end = i
					break
				}
			}
		}

		if piece := strings.TrimSpace(string(runes[start:end])); piece != "" {
			chunks = append(chunks, piece)
		}
		if len(chunks) >= c.MaxChunks {
			break
		}

		next := end - c.Overlap
		if next <= start {
			next = start + 1 // guarantee forward progress
		}
		start = next
	}
	return chunks
}

// normalizeText unifies newlines and collapses runs of blank lines.
func normalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	var b strings.Builder
	b.Grow(len(s))
	newlines := 0
	for _, r := range s {
		if r == '\n' {
			newlines++
			if newlines > 2 {
				continue
			}
		} else {
			newlines = 0
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// isBreakRune reports whether a rune is a sensible chunk boundary.
func isBreakRune(r rune) bool {
	switch r {
	case '\n', ' ', '\t',
		'。', '！', '？', '；', '，', '、',
		'.', '!', '?', ';', ',':
		return true
	}
	return false
}
