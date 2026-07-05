package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jedipunkz/rag-playground/full-rag-ollama/internal/rag"
)

type server struct {
	db     *sql.DB
	ollama rag.OllamaClient
}

type searchResponse struct {
	Query   string             `json:"query"`
	Limit   int                `json:"limit"`
	Results []rag.SearchResult `json:"results"`
}

type promptResponse struct {
	Query   string             `json:"query"`
	Limit   int                `json:"limit"`
	Prompt  string             `json:"prompt"`
	Results []rag.SearchResult `json:"results"`
}

type answerResponse struct {
	Query   string             `json:"query"`
	Limit   int                `json:"limit"`
	Answer  string             `json:"answer"`
	Prompt  string             `json:"prompt,omitempty"`
	Results []rag.SearchResult `json:"results"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func main() {
	log.SetFlags(0)

	ctx := context.Background()
	databaseURL := getenv("DATABASE_URL", "postgres://rag:rag@localhost:5432/rag?sslmode=disable")
	ollama := rag.NewOllamaClient(
		getenv("OLLAMA_BASE_URL", "http://localhost:11434"),
		getenv("EMBED_MODEL", "all-minilm"),
		getenv("GENERATE_MODEL", "llama3.2"),
	)

	db, err := rag.Connect(ctx, databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err := rag.EnsureSchema(ctx, db); err != nil {
		log.Fatal(err)
	}

	s := server{db: db, ollama: ollama}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /search", s.search)
	mux.HandleFunc("GET /prompt", s.prompt)
	mux.HandleFunc("GET /answer", s.answer)

	addr := getenv("ADDR", ":8080")
	log.Printf("full rag app listening on %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

func (s server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: err.Error()})
		return
	}
	if err := s.ollama.Health(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s server) search(w http.ResponseWriter, r *http.Request) {
	query, limit, results, err := s.retrieve(r)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, searchResponse{
		Query:   query,
		Limit:   limit,
		Results: results,
	})
}

func (s server) prompt(w http.ResponseWriter, r *http.Request) {
	query, limit, results, err := s.retrieve(r)
	if err != nil {
		writeError(w, err)
		return
	}
	prompt := rag.BuildAnswerPrompt(query, results)
	writeJSON(w, http.StatusOK, promptResponse{
		Query:   query,
		Limit:   limit,
		Prompt:  prompt,
		Results: results,
	})
}

func (s server) answer(w http.ResponseWriter, r *http.Request) {
	query, limit, results, err := s.retrieve(r)
	if err != nil {
		writeError(w, err)
		return
	}
	prompt := rag.BuildAnswerPrompt(query, results)

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	answer, err := s.ollama.Generate(ctx, prompt)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}

	response := answerResponse{
		Query:   query,
		Limit:   limit,
		Answer:  answer,
		Results: results,
	}
	if r.URL.Query().Get("debug") == "1" || r.URL.Query().Get("debug") == "true" {
		response.Prompt = prompt
	}
	writeJSON(w, http.StatusOK, response)
}

func (s server) retrieve(r *http.Request) (string, int, []rag.SearchResult, error) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		return "", 0, nil, errBadRequest("query parameter q is required")
	}

	limit := parseLimit(r.URL.Query().Get("limit"))
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	queryEmbedding, err := s.ollama.Embed(ctx, query)
	if err != nil {
		return "", 0, nil, err
	}
	results, err := rag.Search(ctx, s.db, queryEmbedding, limit)
	if err != nil {
		return "", 0, nil, err
	}
	return query, limit, results, nil
}

func parseLimit(raw string) int {
	if raw == "" {
		return 5
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit <= 0 {
		return 5
	}
	if limit > 20 {
		return 20
	}
	return limit
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	var badRequest errBadRequest
	if errors.As(err, &badRequest) {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
}

func getenv(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

type errBadRequest string

func (e errBadRequest) Error() string {
	return string(e)
}
