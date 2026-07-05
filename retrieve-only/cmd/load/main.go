package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jedipunkz/rag-playground/retrieve-only/internal/rag"
)

func main() {
	log.SetFlags(0)

	if len(os.Args) != 2 {
		log.Fatalf("usage: load <markdown-file-or-directory>")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	databaseURL := getenv("DATABASE_URL", "postgres://rag:rag@localhost:5432/rag?sslmode=disable")
	pool, err := rag.Connect(ctx, databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	if err := rag.EnsureSchema(ctx, pool); err != nil {
		log.Fatal(err)
	}

	files, err := collectMarkdownFiles(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	if len(files) == 0 {
		log.Fatalf("no markdown files found under %s", os.Args[1])
	}

	var totalChunks int
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			log.Fatalf("read %s: %v", file, err)
		}

		sourcePath := displayPath(file)
		doc := rag.BuildDocument(sourcePath, raw)
		documentID, err := rag.SaveDocument(ctx, pool, doc)
		if err != nil {
			log.Fatalf("import %s: %v", file, err)
		}
		totalChunks += len(doc.Chunks)
		fmt.Printf("imported document_id=%d chunks=%d source=%s\n", documentID, len(doc.Chunks), sourcePath)
	}

	fmt.Printf("done files=%d chunks=%d\n", len(files), totalChunks)
}

func getenv(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func collectMarkdownFiles(input string) ([]string, error) {
	info, err := os.Stat(input)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", input, err)
	}

	if !info.IsDir() {
		if isMarkdown(input) {
			return []string{input}, nil
		}
		return nil, fmt.Errorf("%s is not a markdown file", input)
	}

	var files []string
	err = filepath.WalkDir(input, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if isMarkdown(path) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", input, err)
	}
	sort.Strings(files)
	return files, nil
}

func isMarkdown(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".md" || ext == ".markdown"
}

func displayPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.ToSlash(filepath.Clean(path))
	}
	wd, err := os.Getwd()
	if err == nil {
		if rel, err := filepath.Rel(wd, abs); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(abs)
}
