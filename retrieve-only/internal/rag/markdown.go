package rag

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"unicode"
)

const chunkRuneLimit = 1200
const chunkRuneOverlap = 160

type Document struct {
	SourcePath  string
	Title       string
	ContentHash string
	Chunks      []Chunk
}

type Chunk struct {
	Index      int
	Heading    string
	Content    string
	TokenCount int
	Embedding  []float32
}

func BuildDocument(sourcePath string, raw []byte) Document {
	hash := sha256.Sum256(raw)
	text := normalizeMarkdown(string(raw))
	title, sections := parseMarkdownSections(text)
	if title == "" {
		title = fallbackTitle(sourcePath)
	}

	doc := Document{
		SourcePath:  sourcePath,
		Title:       title,
		ContentHash: hex.EncodeToString(hash[:]),
	}

	for _, section := range sections {
		for _, content := range splitRunes(section.Content, chunkRuneLimit, chunkRuneOverlap) {
			content = strings.TrimSpace(content)
			if content == "" {
				continue
			}
			embeddingText := strings.Join([]string{title, section.Heading, content}, "\n")
			doc.Chunks = append(doc.Chunks, Chunk{
				Index:      len(doc.Chunks),
				Heading:    section.Heading,
				Content:    content,
				TokenCount: TokenCount(content),
				Embedding:  Embed(embeddingText),
			})
		}
	}

	if len(doc.Chunks) == 0 && strings.TrimSpace(text) != "" {
		content := strings.TrimSpace(text)
		doc.Chunks = append(doc.Chunks, Chunk{
			Index:      0,
			Heading:    title,
			Content:    content,
			TokenCount: TokenCount(content),
			Embedding:  Embed(title + "\n" + content),
		})
	}

	return doc
}

type markdownSection struct {
	Heading string
	Content string
}

func normalizeMarkdown(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.TrimPrefix(text, "\ufeff")
}

func parseMarkdownSections(text string) (string, []markdownSection) {
	lines := strings.Split(text, "\n")
	lines = dropFrontMatter(lines)

	var title string
	var sections []markdownSection
	currentHeading := ""
	var current strings.Builder
	inFence := false

	flush := func() {
		content := strings.TrimSpace(current.String())
		if content != "" {
			sections = append(sections, markdownSection{
				Heading: currentHeading,
				Content: content,
			})
			current.Reset()
		}
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}

		if !inFence {
			if level, heading, ok := markdownHeading(trimmed); ok {
				flush()
				currentHeading = heading
				if level == 1 && title == "" {
					title = heading
				}
				continue
			}
		}

		cleaned := cleanMarkdownLine(line)
		if strings.TrimSpace(cleaned) == "" {
			if current.Len() > 0 {
				current.WriteString("\n\n")
			}
			continue
		}
		current.WriteString(cleaned)
		current.WriteByte('\n')
	}
	flush()

	if len(sections) == 0 && strings.TrimSpace(text) != "" {
		sections = append(sections, markdownSection{Heading: title, Content: strings.TrimSpace(text)})
	}

	return title, sections
}

func dropFrontMatter(lines []string) []string {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return lines
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return lines[i+1:]
		}
	}
	return lines
}

func markdownHeading(line string) (int, string, bool) {
	if !strings.HasPrefix(line, "#") {
		return 0, "", false
	}
	level := 0
	for _, r := range line {
		if r != '#' {
			break
		}
		level++
	}
	if level == 0 || level > 6 || len(line) <= level || line[level] != ' ' {
		return 0, "", false
	}
	heading := strings.TrimSpace(line[level:])
	heading = strings.TrimRight(heading, "#")
	heading = strings.TrimSpace(heading)
	return level, heading, heading != ""
}

func cleanMarkdownLine(line string) string {
	trimmed := strings.TrimSpace(line)
	for strings.HasPrefix(trimmed, ">") {
		trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
	}
	if len(trimmed) >= 2 {
		prefix := trimmed[:2]
		if prefix == "- " || prefix == "* " || prefix == "+ " {
			trimmed = strings.TrimSpace(trimmed[2:])
		}
	}
	if cut := orderedListCut(trimmed); cut > 0 {
		trimmed = strings.TrimSpace(trimmed[cut:])
	}
	return strings.ReplaceAll(trimmed, "`", "")
}

func orderedListCut(line string) int {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(line) {
		return 0
	}
	if line[i] == '.' && unicode.IsSpace(rune(line[i+1])) {
		return i + 1
	}
	return 0
}

func splitRunes(text string, limit int, overlap int) []string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return nil
	}
	if len(runes) <= limit {
		return []string{string(runes)}
	}

	var chunks []string
	for start := 0; start < len(runes); {
		end := start + limit
		if end >= len(runes) {
			chunks = append(chunks, string(runes[start:]))
			break
		}
		end = nearestBoundary(runes, start, end)
		chunks = append(chunks, string(runes[start:end]))

		next := end - overlap
		if next <= start {
			next = end
		}
		start = next
	}
	return chunks
}

func nearestBoundary(runes []rune, start int, preferredEnd int) int {
	floor := start + chunkRuneLimit/2
	for i := preferredEnd; i > floor; i-- {
		if unicode.IsSpace(runes[i-1]) || runes[i-1] == '。' || runes[i-1] == '.' || runes[i-1] == '\n' {
			return i
		}
	}
	return preferredEnd
}

func fallbackTitle(sourcePath string) string {
	base := filepath.Base(sourcePath)
	ext := filepath.Ext(base)
	if ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	base = strings.ReplaceAll(base, "-", " ")
	base = strings.ReplaceAll(base, "_", " ")
	return strings.TrimSpace(base)
}
