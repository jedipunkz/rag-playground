package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jedipunkz/rag-playground/retrieve-only/internal/rag"
)

type server struct {
	db *sql.DB
}

type searchResponse struct {
	Query   string             `json:"query"`
	Limit   int                `json:"limit"`
	Results []rag.SearchResult `json:"results"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func main() {
	log.SetFlags(0)

	ctx := context.Background()
	databaseURL := getenv("DATABASE_URL", "postgres://rag:rag@localhost:5432/rag?sslmode=disable")
	db, err := rag.Connect(ctx, databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err := rag.EnsureSchema(ctx, db); err != nil {
		log.Fatal(err)
	}

	s := server{db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /search", s.search)

	addr := getenv("ADDR", ":8080")
	log.Printf("search app listening on %s", addr)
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
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s server) search(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "query parameter q is required"})
		return
	}

	limit := parseLimit(r.URL.Query().Get("limit"))
	results, err := rag.Search(r.Context(), s.db, query, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, searchResponse{
		Query:   query,
		Limit:   limit,
		Results: results,
	})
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

func getenv(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
