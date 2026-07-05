package rag

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

const schemaSQL = `
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS documents (
  id BIGSERIAL PRIMARY KEY,
  source_path TEXT NOT NULL,
  title TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (source_path, content_hash)
);

CREATE TABLE IF NOT EXISTS chunks (
  id BIGSERIAL PRIMARY KEY,
  document_id BIGINT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
  chunk_index INTEGER NOT NULL,
  heading TEXT NOT NULL DEFAULT '',
  content TEXT NOT NULL,
  token_count INTEGER NOT NULL,
  embedding vector(384) NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (document_id, chunk_index)
);

CREATE INDEX IF NOT EXISTS documents_source_path_idx ON documents (source_path);
CREATE INDEX IF NOT EXISTS chunks_document_id_idx ON chunks (document_id);
CREATE INDEX IF NOT EXISTS chunks_embedding_hnsw_idx ON chunks USING hnsw (embedding vector_cosine_ops);
`

type SearchResult struct {
	ChunkID    int64   `json:"chunk_id"`
	DocumentID int64   `json:"document_id"`
	SourcePath string  `json:"source_path"`
	Title      string  `json:"title"`
	Heading    string  `json:"heading"`
	ChunkIndex int     `json:"chunk_index"`
	Score      float64 `json:"score"`
	Content    string  `json:"content"`
}

func Connect(ctx context.Context, databaseURL string) (*sql.DB, error) {
	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)

	deadline := time.Now().Add(60 * time.Second)
	var lastErr error
	for {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		lastErr = db.PingContext(pingCtx)
		cancel()
		if lastErr == nil {
			return db, nil
		}
		if time.Now().After(deadline) {
			_ = db.Close()
			return nil, fmt.Errorf("connect database: %w", lastErr)
		}
		select {
		case <-ctx.Done():
			_ = db.Close()
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func EnsureSchema(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("ensure schema: %w", err)
	}
	return nil
}

func SaveDocument(ctx context.Context, db *sql.DB, doc Document) (int64, error) {
	if doc.SourcePath == "" {
		return 0, errors.New("source path is required")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin import transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.ExecContext(ctx, `DELETE FROM documents WHERE source_path = $1`, doc.SourcePath); err != nil {
		return 0, fmt.Errorf("replace existing document: %w", err)
	}

	var documentID int64
	err = tx.QueryRowContext(ctx, `
INSERT INTO documents (source_path, title, content_hash)
VALUES ($1, $2, $3)
RETURNING id
`, doc.SourcePath, doc.Title, doc.ContentHash).Scan(&documentID)
	if err != nil {
		return 0, fmt.Errorf("insert document: %w", err)
	}

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO chunks (document_id, chunk_index, heading, content, token_count, embedding)
VALUES ($1, $2, $3, $4, $5, $6::vector)
`)
	if err != nil {
		return 0, fmt.Errorf("prepare chunk insert: %w", err)
	}
	defer stmt.Close()

	for _, chunk := range doc.Chunks {
		if _, err := stmt.ExecContext(
			ctx,
			documentID,
			chunk.Index,
			chunk.Heading,
			chunk.Content,
			chunk.TokenCount,
			VectorLiteral(chunk.Embedding),
		); err != nil {
			return 0, fmt.Errorf("insert chunk: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit import transaction: %w", err)
	}
	return documentID, nil
}

func Search(ctx context.Context, db *sql.DB, queryEmbedding []float32, limit int) ([]SearchResult, error) {
	if limit <= 0 {
		limit = 5
	}
	if len(queryEmbedding) != EmbeddingDimensions {
		return nil, fmt.Errorf("query embedding has %d dimensions; expected %d", len(queryEmbedding), EmbeddingDimensions)
	}
	vector := VectorLiteral(queryEmbedding)

	rows, err := db.QueryContext(ctx, `
SELECT
  c.id,
  c.document_id,
  d.source_path,
  d.title,
  c.heading,
  c.chunk_index,
  c.content,
  c.embedding <=> $1::vector AS distance
FROM chunks c
JOIN documents d ON d.id = c.document_id
ORDER BY c.embedding <=> $1::vector
LIMIT $2
`, vector, limit)
	if err != nil {
		return nil, fmt.Errorf("query chunks: %w", err)
	}
	defer rows.Close()

	var results []SearchResult
	for rows.Next() {
		var result SearchResult
		var distance float64
		if err := rows.Scan(
			&result.ChunkID,
			&result.DocumentID,
			&result.SourcePath,
			&result.Title,
			&result.Heading,
			&result.ChunkIndex,
			&result.Content,
			&distance,
		); err != nil {
			return nil, fmt.Errorf("scan result: %w", err)
		}
		result.Score = 1 - distance
		if result.Score < 0 {
			result.Score = 0
		}
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read results: %w", err)
	}
	return results, nil
}
