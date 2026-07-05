package rag

import (
	"strconv"
	"strings"
	"unicode"
)

const EmbeddingDimensions = 384

func TokenCount(text string) int {
	return len(Tokens(text))
}

func Tokens(text string) []string {
	var tokens []string
	var ascii strings.Builder
	var unicodeRun []rune

	flushASCII := func() {
		if ascii.Len() > 0 {
			tokens = append(tokens, ascii.String())
			ascii.Reset()
		}
	}
	flushUnicodeRun := func() {
		if len(unicodeRun) == 0 {
			return
		}
		for _, r := range unicodeRun {
			tokens = append(tokens, string(r))
		}
		for i := 0; i+1 < len(unicodeRun); i++ {
			tokens = append(tokens, string(unicodeRun[i:i+2]))
		}
		for i := 0; i+2 < len(unicodeRun); i++ {
			tokens = append(tokens, string(unicodeRun[i:i+3]))
		}
		unicodeRun = unicodeRun[:0]
	}

	for _, r := range strings.ToLower(text) {
		if r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			flushUnicodeRun()
			ascii.WriteRune(r)
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			flushASCII()
			unicodeRun = append(unicodeRun, unicode.ToLower(r))
			continue
		}
		flushASCII()
		flushUnicodeRun()
	}
	flushASCII()
	flushUnicodeRun()

	return tokens
}

func VectorLiteral(vec []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, v := range vec {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(v), 'f', 6, 32))
	}
	b.WriteByte(']')
	return b.String()
}

func EmbeddingText(title string, heading string, content string) string {
	var parts []string
	if title != "" {
		parts = append(parts, "Title: "+title)
	}
	if heading != "" {
		parts = append(parts, "Heading: "+heading)
	}
	parts = append(parts, content)
	return strings.Join(parts, "\n")
}
