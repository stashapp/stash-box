package search

import (
	_ "embed"
	"strings"
	"unicode"

	"github.com/clipperhouse/uax29/v2/words"
)

// Output of pg_search 0.23.5's unicode_words tokenizer, probed with the
// Unicode 17 emoji-test sequences. Include unqualified forms it recognizes.
//
//go:embed emoji.txt
var emojiText string
var emojiWords = func() map[string]bool {
	result := make(map[string]bool)
	for word := range strings.Lines(emojiText) {
		result[strings.TrimSuffix(word, "\n")] = true
	}
	return result
}()

func wordCharacter(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Other_Alphabetic, r)
}

func unicodeWords(text string, limit int, emit func(string)) {
	it := words.FromString(text)
	for it.Next() {
		word := it.Value()
		if strings.IndexFunc(word, wordCharacter) < 0 && !emojiWords[word] {
			continue
		}
		// Unicode's unconditional lowercase expansion for dotted capital I.
		word = strings.ReplaceAll(word, "İ", "i\u0307")
		emit(strings.ToLower(word))
		limit--
		if limit == 0 {
			return
		}
	}
}

// The text COPY export escapes control characters and literal backslashes.
var copyEscapes = strings.NewReplacer(`\\`, `\`, `\b`, "\b", `\f`, "\f", `\n`, "\n", `\r`, "\r", `\t`, "\t", `\v`, "\v")

// Keep the original spelling as a search term and also consider the parts of
// release names and handles such as studio.performer.title or first_last.
func expandFilenameWords(query string) string {
	if !strings.ContainsAny(query, "._") {
		return query
	}
	var expanded strings.Builder
	expanded.WriteString(query)
	for field := range strings.FieldsSeq(query) {
		if strings.Contains(field, "://") || strings.IndexFunc(field, unicode.IsLetter) < 0 {
			continue
		}
		parts := strings.FieldsFunc(field, func(r rune) bool { return r == '.' || r == '_' })
		if len(parts) < 2 {
			continue
		}
		for _, part := range parts {
			expanded.WriteByte(' ')
			expanded.WriteString(part)
		}
	}
	return expanded.String()
}
