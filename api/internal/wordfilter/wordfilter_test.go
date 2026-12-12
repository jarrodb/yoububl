package wordfilter_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/wordfilter"
)

// testList holds harmless stand-ins, so the tests carry no slurs.
const testList = `
# comments and blank lines are ignored

blorp
snazzle
grobnik quux
ass
hell
`

func TestMatch(t *testing.T) {
	t.Parallel()
	f := wordfilter.New(testList)

	tests := []struct {
		name string
		text string
		want bool
	}{
		{name: "the plain word", text: "what a blorp", want: true},
		{name: "upper case", text: "BLORP", want: true},
		{name: "mixed case", text: "BlOrP", want: true},
		{name: "punctuation around", text: "oh, blorp!", want: true},
		{name: "in a sentence", text: "you utter snazzle of a person", want: true},
		{name: "a phrase", text: "a grobnik quux appears", want: true},
		{name: "a phrase across a line break", text: "grobnik\nquux", want: true},
		{name: "a phrase with extra spaces", text: "grobnik     quux", want: true},
		{name: "half a phrase", text: "a grobnik alone"},
		{name: "a phrase out of order", text: "quux grobnik"},
		{name: "accents", text: "blórp", want: true},
		{name: "combining marks", text: "blórp", want: true},
		{name: "full width letters", text: "ｂｌｏｒｐ", want: true},
		{name: "digits for letters", text: "bl0rp", want: true},
		{name: "a split word is two words", text: "$naz zle"},
		{name: "a dollar for s", text: "$nazzle", want: true},
		{name: "at for a, in a phrase", text: "gr0bnik qu@@x"},
		{name: "a stretched word in a phrase", text: "grobnik quuuuuux", want: true},
		{name: "a stretched word is its listed word", text: "asssss", want: true},
		{name: "a short word is not a stretched listed one", text: "as it is"},
		{name: "a word of two letters that is not stretched", text: "ass"[:2] + " good"},
		{name: "five for s", text: "5nazzle", want: true},
		{name: "leet 7 and 4", text: "7h4t 5nazzle", want: true},
		{name: "stretched letters", text: "bloooooorp", want: true},
		{name: "doubled letters stay", text: "snazzzzzzle", want: true},
		{name: "letters spread apart", text: "b l o r p", want: true},
		{name: "letters spread apart after a one-letter word", text: "I b l o r p", want: true},
		{name: "letters spread apart before a one-letter word", text: "b l o r p a lot", want: true},
		{name: "letters spread by dots", text: "s.n.a.z.z.l.e", want: true},
		{name: "letters spread by dashes in a sentence", text: "you b-l-o-r-p you", want: true},
		{name: "a phrase spread apart", text: "g r o b n i k q u u x", want: true},
		{name: "a word that holds a listed one", text: "blorpish glasses"},
		{name: "a word inside another", text: "reblorpable"},
		{name: "the start of a longer word", text: "assemble the class", want: false},
		{name: "a short listed word on its own", text: "kick ass", want: true},
		{name: "not inside a longer word", text: "a classic bass guitar"},
		{name: "a listed word with a bang is still the word", text: "hell!", want: true},
		{name: "empty", text: ""},
		{name: "only separators", text: " ... --- "},
		{name: "a clean caption", text: "I can't believe it's not butter"},
		{name: "single letters that spell nothing", text: "a b c d e f"},
		{name: "single letters among words", text: "I a m here"},
		{name: "unicode letters that are not listed", text: "über été"},
		{name: "a long text without the word", text: strings.Repeat("harmless words ", 200)},
		{name: "a long text with the word at the end", text: strings.Repeat("harmless words ", 200) + "blorp", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, f.Match(tt.text), "%q", tt.text)
		})
	}
}

func TestMatchAnyText(t *testing.T) {
	t.Parallel()
	f := wordfilter.New(testList)
	assert.False(t, f.Match())
	assert.False(t, f.Match("fine", "also fine"))
	assert.True(t, f.Match("fine", "not fine, blorp"))
}

func TestNewIgnoresCommentsAndBlankLines(t *testing.T) {
	t.Parallel()
	f := wordfilter.New("# blorp\n\n   \n  # snazzle\nfroop\n")
	assert.False(t, f.Match("blorp snazzle"), "a commented term is not a term")
	assert.True(t, f.Match("froop"))
	assert.False(t, wordfilter.New("").Match("anything"))
}

func TestShippedList(t *testing.T) {
	t.Parallel()
	f := wordfilter.Default()
	require.NotNil(t, f)
	assert.Same(t, f, wordfilter.Default())
	assert.NotEmpty(t, wordfilter.Version)
	// The shipped list loads, and ordinary captions pass. (Its own terms
	// are not in tests.)
	for _, text := range []string{
		"Hello world", "I will have the sandwich", "Meanwhile, at the office", "Scunthorpe", "A classic bass guitar", "Cockatoo", "Therapist", "Grape juice",
	} {
		assert.False(t, f.Match(text), text)
	}
}

//nolint:paralleltest // AllocsPerRun refuses to run in a parallel test.
func TestLongRunOfSingleLettersStaysCheap(t *testing.T) {
	f := wordfilter.New(testList)
	// The longest caption a meme area takes, all single letters, with a listed term at the end.
	text := strings.Repeat("x ", 995) + "b l o r p"
	allocs := testing.AllocsPerRun(3, func() {
		if !f.Match(text) {
			t.Fatal("the spread term at the end is not found")
		}
	})
	assert.Less(t, allocs, 200_000.0, "joins grow with the run times the longest term, not the run squared")
}
