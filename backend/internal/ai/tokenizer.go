package ai

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"strings"
	"unicode"
)

const (
	clipBosID      = 49406
	clipEosID      = 49407
	clipPadID      = 49407
	clipMaxLength  = 77
	clipUnkID      = 49407
	clipVocabulary = 49408
)

// Tokenizer implements the CLIP byte-level BPE tokenizer.
type Tokenizer struct {
	vocab       map[string]int
	ranks       map[string]int
	byteEncoder map[byte]rune
	pat         *regexp.Regexp
}

var clipPartPattern = regexp.MustCompile(`(?i)<\|startoftext\|>|<\|endoftext\|>|'s|'t|'re|'ve|'m|'ll|'d|[\p{L}]+|[\p{N}]|[^\s\p{L}\p{N}]+`)

// LoadTokenizer reads vocab.json and merges.txt from dir.
func LoadTokenizer(dir string) (*Tokenizer, error) {
	vocabData, err := os.ReadFile(dir + "/vocab.json")
	if err != nil {
		return nil, fmt.Errorf("read vocab: %w", err)
	}
	vocab := make(map[string]int, clipVocabulary)
	if err := json.Unmarshal(vocabData, &vocab); err != nil {
		return nil, fmt.Errorf("parse vocab: %w", err)
	}

	f, err := os.Open(dir + "/merges.txt")
	if err != nil {
		return nil, fmt.Errorf("open merges: %w", err)
	}
	defer f.Close()
	ranks := make(map[string]int, 49152)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	lineNo := 0
	rank := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		lineNo++
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ranks[line] = rank
		rank++
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read merges: %w", err)
	}

	return &Tokenizer{
		vocab:       vocab,
		ranks:       ranks,
		byteEncoder: buildByteEncoder(),
		pat:         clipPartPattern,
	}, nil
}

func buildByteEncoder() map[byte]rune {
	var direct []int
	for b := int('!'); b <= int('~'); b++ {
		direct = append(direct, b)
	}
	for b := 161; b <= 172; b++ {
		direct = append(direct, b)
	}
	for b := 174; b <= 255; b++ {
		direct = append(direct, b)
	}

	bs := append([]int(nil), direct...)
	cs := append([]int(nil), direct...)
	remapped := 0
	for b := 0; b < 256; b++ {
		found := false
		for _, d := range direct {
			if d == b {
				found = true
				break
			}
		}
		if !found {
			bs = append(bs, b)
			cs = append(cs, 256+remapped)
			remapped++
		}
	}
	m := make(map[byte]rune, 256)
	for i, b := range bs {
		m[byte(b)] = rune(cs[i])
	}
	return m
}

// Encode returns the padded [1,77] int64 input_ids for CLIP's text encoder.
func (t *Tokenizer) Encode(text string) []int64 {
	ids := t.tokenIDs(text)
	if len(ids) > clipMaxLength {
		ids = ids[:clipMaxLength]
		ids[clipMaxLength-1] = clipEosID
	}
	out := make([]int64, clipMaxLength)
	copy(out, ids)
	for i := len(ids); i < clipMaxLength; i++ {
		out[i] = clipPadID
	}
	return out
}

func (t *Tokenizer) tokenIDs(text string) []int64 {
	cleaned := cleanText(text)
	matches := t.pat.FindAllString(cleaned, -1)
	ids := make([]int64, 0, len(matches)+2)
	ids = append(ids, clipBosID)
	for _, tok := range matches {
		if tok == "<|startoftext|>" {
			ids = append(ids, clipBosID)
			continue
		}
		if tok == "<|endoftext|>" {
			ids = append(ids, clipEosID)
			continue
		}
		var b strings.Builder
		for _, c := range []byte(tok) {
			b.WriteRune(t.byteEncoder[c])
		}
		for _, piece := range t.bpe(b.String()) {
			if id, ok := t.vocab[piece]; ok {
				ids = append(ids, int64(id))
			} else {
				ids = append(ids, clipUnkID)
			}
		}
	}
	ids = append(ids, clipEosID)
	return ids
}

func cleanText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsSpace(r) {
			if b.Len() > 0 {
				space = true
			}
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (t *Tokenizer) bpe(token string) []string {
	if token == "" {
		return nil
	}
	runes := []rune(token)
	word := make([]string, len(runes))
	for i, r := range runes {
		if i == len(runes)-1 {
			word[i] = string(r) + "</w>"
		} else {
			word[i] = string(r)
		}
	}
	if len(word) == 1 {
		return word
	}
	for len(word) > 1 {
		bestRank := math.MaxInt
		bestA, bestB := "", ""
		found := false
		for i := 0; i < len(word)-1; i++ {
			key := word[i] + " " + word[i+1]
			if r, ok := t.ranks[key]; ok && r < bestRank {
				bestRank = r
				bestA, bestB = word[i], word[i+1]
				found = true
			}
		}
		if !found {
			break
		}
		merged := make([]string, 0, len(word))
		for i := 0; i < len(word); {
			if i < len(word)-1 && word[i] == bestA && word[i+1] == bestB {
				merged = append(merged, bestA+bestB)
				i += 2
			} else {
				merged = append(merged, word[i])
				i++
			}
		}
		word = merged
	}
	return word
}
