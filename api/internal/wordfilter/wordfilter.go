// Package wordfilter decides whether a text carries wording Funnies does not
// take: slurs and explicit sexual terms, from an embedded list. It folds the
// text the way people disguise such words (case, accents, look-alike digits and
// symbols, stretched letters, letters spread apart) and matches whole words and
// phrases, so a harmless word that merely contains a listed one is not caught.
package wordfilter

import (
	_ "embed"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Version identifies the shipped list. Bump it on every change to words.txt.
const Version = "1"

//go:embed words.txt
var shipped string

var (
	defaultOnce   sync.Once
	defaultFilter *Filter
)

// Default is the filter of the shipped list.
func Default() *Filter {
	defaultOnce.Do(func() { defaultFilter = New(shipped) })
	return defaultFilter
}

// Filter matches texts against a list of terms.
type Filter struct {
	terms []term
	// longest is the most letters in a term's compact form.
	longest int
}

// word is a folded word. A word whose letters were stretched (three or more of
// one letter in a row) also matches a listed word that is the same once every
// run is one letter: "fuuuuck" is "fuck". Without that stretch, "ass" is not
// "as".
type word struct {
	text      string // runs of at most two letters
	single    string // runs of one letter
	stretched bool
}

// term is a listed word or phrase, folded: its words, and the words run
// together for the match against letters spread apart.
type term struct {
	words   []word
	compact string
}

// New reads a list: one term or phrase per line, blank lines and lines
// starting with # ignored.
func New(list string) *Filter {
	f := &Filter{}
	for _, line := range strings.Split(list, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		words := tokens(fold(line, true))
		if len(words) == 0 {
			continue
		}
		var compact strings.Builder
		for _, w := range words {
			compact.WriteString(w.text)
		}
		f.terms = append(f.terms, term{words: words, compact: compact.String()})
		f.longest = max(f.longest, utf8.RuneCountInString(compact.String()))
	}
	return f
}

// Match reports whether any of the texts holds a listed term.
func (f *Filter) Match(texts ...string) bool {
	for _, text := range texts {
		if f.matchText(text) {
			return true
		}
	}
	return false
}

// matchText folds the text two ways. With look-alikes mapped, "$lut" is
// "slut" and "h3ll" is "hell", but "bad!" becomes "badi", a word that is not
// there; with them kept as separators the words around punctuation and
// digits stay whole. A listed term in either fold is a match.
func (f *Filter) matchText(text string) bool {
	for _, mapLookalikes := range []bool{true, false} {
		toks := tokens(fold(text, mapLookalikes))
		if len(toks) == 0 {
			continue
		}
		joined := joinSingles(toks, f.longest)
		for _, t := range f.terms {
			if containsSequence(toks, t.words) || joined[t.compact] {
				return true
			}
		}
	}
	return false
}

// lookalikes are the characters people write for letters.
var lookalikes = map[rune]rune{
	'0': 'o', '1': 'i', '3': 'e', '4': 'a', '5': 's', '7': 't',
	'@': 'a', '$': 's', '!': 'i',
}

// fold lowercases, removes accents, optionally maps look-alikes to the letters
// they stand for, and collapses a run of one letter to at most two. What is
// not a letter after that is a separator.
func fold(s string, mapLookalikes bool) string {
	s = norm.NFKC.String(s)
	s = strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	var last rune
	run := 0
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if mapLookalikes {
			if l, ok := lookalikes[r]; ok {
				r = l
			}
		}
		if !unicode.IsLetter(r) {
			r = ' '
		}
		if r == last {
			run++
			if run > 2 && r != ' ' {
				if run == 3 {
					b.WriteRune(stretchMark)
				}
				continue
			}
		} else {
			last, run = r, 1
		}
		b.WriteRune(r)
	}
	return b.String()
}

// stretchMark follows the second letter of a run that was longer, in a folded
// text, so tokens can tell a stretched word from a plain one.
const stretchMark = '\u0001'

// tokens splits a folded text into its words.
func tokens(folded string) []word {
	fields := strings.Fields(folded)
	out := make([]word, 0, len(fields))
	for _, f := range fields {
		w := word{text: strings.ReplaceAll(f, string(stretchMark), "")}
		w.stretched = len(w.text) != len(f)
		w.single = collapse(w.text)
		out = append(out, w)
	}
	return out
}

// collapse reduces every run of one letter to that letter.
func collapse(s string) string {
	var b strings.Builder
	var last rune
	for _, r := range s {
		if r != last {
			b.WriteRune(r)
		}
		last = r
	}
	return b.String()
}

// matches reports whether text word t is the listed word w.
func (t word) matches(w word) bool {
	return t.text == w.text || (t.stretched && t.single == w.single)
}

// joinSingles collects the words made by joining two to longest consecutive
// single letters, starting at any letter of a run: "s l u r" is "slur", and
// so is the tail of "I s l u r", where an ordinary one-letter word leads.
// Spans stop at longest, the longest listed term, so a long run of letters
// costs a run times longest joins, not a run squared.
func joinSingles(toks []word, longest int) map[string]bool {
	out := map[string]bool{}
	var run []string
	flush := func() {
		for i := range run {
			for j := i + 2; j <= len(run) && j-i <= longest; j++ {
				out[strings.Join(run[i:j], "")] = true
			}
		}
		run = run[:0]
	}
	for _, t := range toks {
		if utf8.RuneCountInString(t.text) == 1 {
			run = append(run, t.text)
			continue
		}
		flush()
	}
	flush()
	return out
}

// containsSequence reports whether want occurs among toks as consecutive words.
func containsSequence(toks, want []word) bool {
	for i := 0; i+len(want) <= len(toks); i++ {
		match := true
		for j, w := range want {
			if !toks[i+j].matches(w) {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
