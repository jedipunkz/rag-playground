package rag

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type OllamaClient struct {
	BaseURL       string
	EmbedModel    string
	GenerateModel string
	HTTPClient    *http.Client
}

func NewOllamaClient(baseURL string, embedModel string, generateModel string) OllamaClient {
	return OllamaClient{
		BaseURL:       strings.TrimRight(baseURL, "/"),
		EmbedModel:    embedModel,
		GenerateModel: generateModel,
		HTTPClient: &http.Client{
			Timeout: 2 * time.Minute,
		},
	}
}

func (c OllamaClient) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/version", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("ollama version: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ollama version status: %s", resp.Status)
	}
	return nil
}

func (c OllamaClient) Embed(ctx context.Context, text string) ([]float32, error) {
	vectors, err := c.EmbedBatch(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	return vectors[0], nil
}

func (c OllamaClient) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}

	reqBody := embedRequest{
		Model:    c.EmbedModel,
		Input:    texts,
		Truncate: false,
	}
	var respBody embedResponse
	if err := c.postJSON(ctx, "/api/embed", reqBody, &respBody); err != nil {
		return nil, err
	}
	if len(respBody.Embeddings) != len(texts) {
		return nil, fmt.Errorf("ollama returned %d embeddings for %d inputs", len(respBody.Embeddings), len(texts))
	}
	for i, vector := range respBody.Embeddings {
		if len(vector) != EmbeddingDimensions {
			return nil, fmt.Errorf("embedding %d has %d dimensions; expected %d for the database schema", i, len(vector), EmbeddingDimensions)
		}
	}
	return respBody.Embeddings, nil
}

func (c OllamaClient) Generate(ctx context.Context, prompt string) (string, error) {
	reqBody := generateRequest{
		Model:  c.GenerateModel,
		Prompt: prompt,
		Stream: false,
		Options: generateOptions{
			Temperature: 0.2,
		},
	}
	var respBody generateResponse
	if err := c.postJSON(ctx, "/api/generate", reqBody, &respBody); err != nil {
		return "", err
	}
	return strings.TrimSpace(respBody.Response), nil
}

func (c OllamaClient) postJSON(ctx context.Context, path string, reqBody any, respBody any) error {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(reqBody); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("ollama %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		var errBody ollamaError
		if decodeErr := json.NewDecoder(resp.Body).Decode(&errBody); decodeErr == nil && errBody.Error != "" {
			return fmt.Errorf("ollama %s status %s: %s", path, resp.Status, errBody.Error)
		}
		return fmt.Errorf("ollama %s status %s", path, resp.Status)
	}

	if err := json.NewDecoder(resp.Body).Decode(respBody); err != nil {
		return fmt.Errorf("decode ollama %s response: %w", path, err)
	}
	return nil
}

type embedRequest struct {
	Model    string   `json:"model"`
	Input    []string `json:"input"`
	Truncate bool     `json:"truncate"`
}

type embedResponse struct {
	Model      string      `json:"model"`
	Embeddings [][]float32 `json:"embeddings"`
}

type generateRequest struct {
	Model   string          `json:"model"`
	Prompt  string          `json:"prompt"`
	Stream  bool            `json:"stream"`
	Options generateOptions `json:"options"`
}

type generateOptions struct {
	Temperature float32 `json:"temperature"`
}

type generateResponse struct {
	Model    string `json:"model"`
	Response string `json:"response"`
	Done     bool   `json:"done"`
}

type ollamaError struct {
	Error string `json:"error"`
}
