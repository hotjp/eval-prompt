// Package bluge provides Bluge-based search implementation with gse tokenizer.
package bluge

import (
	"sync"

	"github.com/blugelabs/bluge/analysis"
	"github.com/go-ego/gse"
)

// GSETokenizer implements bluge Tokenizer interface using gse for Chinese segmentation.
type GSETokenizer struct {
	seg  gse.Segmenter
	once sync.Once
}

// NewGSETokenizer creates a new gse tokenizer.
func NewGSETokenizer() *GSETokenizer {
	return &GSETokenizer{}
}

func (t *GSETokenizer) init() {
	t.once.Do(func() {
		// Load default dictionary
		t.seg.LoadDict()
	})
}

// Tokenize tokenizes input text using gse CutSearch mode.
func (t *GSETokenizer) Tokenize(input []byte) analysis.TokenStream {
	t.init()

	// Use Cut which returns []string directly - simplest approach
	// CutSearch with true uses HMM for better Chinese segmentation
	words := t.seg.CutSearch(string(input), true)

	tokens := make([]*analysis.Token, 0, len(words))
	pos := 0
	for _, word := range words {
		if word == "" || word == " " {
			continue
		}
		token := &analysis.Token{
			Term:         []byte(word),
			Start:        pos,
			End:          pos + len(word),
			PositionIncr: 1,
		}
		tokens = append(tokens, token)
		pos += len(word)
	}

	return tokens
}

// GSELowercaseFilter is a lowercase filter for English terms.
type GSELowercaseFilter struct{}

// NewGSELowercaseFilter creates a new lowercase filter.
func NewGSELowercaseFilter() *GSELowercaseFilter {
	return &GSELowercaseFilter{}
}

// Filter applies lowercase transformation to tokens.
func (f *GSELowercaseFilter) Filter(tokens analysis.TokenStream) analysis.TokenStream {
	for _, token := range tokens {
		lower := make([]byte, len(token.Term))
		for i, c := range token.Term {
			if c >= 'A' && c <= 'Z' {
				lower[i] = c + ('a' - 'A')
			} else {
				lower[i] = c
			}
		}
		token.Term = lower
	}
	return tokens
}

// GSEStopWordsFilter filters out common stop words.
type GSEStopWordsFilter struct {
	stopWords map[string]bool
}

// NewGSEStopWordsFilter creates a new stop words filter with default English/Chinese stop words.
func NewGSEStopWordsFilter() *GSEStopWordsFilter {
	stopWords := map[string]bool{
		// English stop words
		"a": true, "an": true, "the": true, "and": true, "or": true,
		"but": true, "in": true, "on": true, "at": true, "to": true,
		"for": true, "of": true, "with": true, "by": true, "from": true,
		"as": true, "is": true, "was": true, "are": true, "were": true,
		"been": true, "be": true, "have": true, "has": true, "had": true,
		"do": true, "does": true, "did": true, "will": true, "would": true,
		"could": true, "should": true, "may": true, "might": true,
		// Chinese stop words
		"的": true, "了": true, "在": true, "是": true, "我": true,
		"有": true, "和": true, "就": true, "不": true, "人": true,
		"都": true, "一": true, "一个": true, "上": true, "也": true,
		"很": true, "到": true, "说": true, "要": true, "去": true,
		"你": true, "会": true, "着": true, "没有": true, "看": true,
		"好": true, "自己": true,
	}
	return &GSEStopWordsFilter{stopWords: stopWords}
}

// Filter removes stop words from token stream.
func (f *GSEStopWordsFilter) Filter(tokens analysis.TokenStream) analysis.TokenStream {
	result := make([]*analysis.Token, 0, len(tokens))
	for _, token := range tokens {
		term := string(token.Term)
		if !f.stopWords[term] {
			result = append(result, token)
		}
	}
	return result
}

// NewGSEAnalyzer creates a complete analyzer with gse tokenizer and filters.
func NewGSEAnalyzer() *analysis.Analyzer {
	tokenizer := NewGSETokenizer()
	lowercaseFilter := NewGSELowercaseFilter()
	stopWordsFilter := NewGSEStopWordsFilter()

	return &analysis.Analyzer{
		Tokenizer: tokenizer,
		TokenFilters: []analysis.TokenFilter{
			lowercaseFilter,
			stopWordsFilter,
		},
	}
}
