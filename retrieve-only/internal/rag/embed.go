package rag

import (
	"hash/fnv"
	"math"
	"strconv"
	"strings"
	"unicode"
)

const EmbeddingDimensions = 384

// Embed turns text into a deterministic normalized vector. It is intentionally
// small and local so the playground works without API keys or model downloads.
func Embed(text string) []float32 {
	vec := make([]float32, EmbeddingDimensions)
	for _, token := range Tokens(text) {
		h := hashToken(token)
		idx := int(h % uint64(EmbeddingDimensions))
		if h&(1<<63) == 0 {
			vec[idx] += 1
		} else {
			vec[idx] -= 1
		}
	}

	var sum float64
	for _, v := range vec {
		sum += float64(v * v)
	}
	if sum == 0 {
		vec[0] = 1
		return vec
	}

	norm := float32(math.Sqrt(sum))
	for i := range vec {
		vec[i] /= norm
	}
	return vec
}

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

func hashToken(token string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(token))
	return h.Sum64()
}
