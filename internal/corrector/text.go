package corrector

import (
	"strings"
	"unicode/utf16"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// telegramLimit is the maximum message length in UTF-16 code units.
const telegramLimit = 4096

// report renders an HTML page highlighting the changes between before and after.
func report(before, after string) string {
	dmp := diffmatchpatch.New()
	diffs := dmp.DiffMain(before, after, false)
	return `<html lang="ru"> <head> <meta charset="utf-8"> </head> <body>` +
		dmp.DiffPrettyHtml(diffs) +
		`</body> </html>`
}

// split cuts text into parts of at most limit UTF-16 code units,
// preferring to break after a newline or a space.
func split(text string, limit int) []string {
	var parts []string
	for {
		end := prefixLen(text, limit)
		if end == len(text) {
			return append(parts, text)
		}
		if i := strings.LastIndexByte(text[:end], '\n'); i > 0 {
			end = i + 1
		} else if i := strings.LastIndexByte(text[:end], ' '); i > 0 {
			end = i + 1
		}
		parts = append(parts, text[:end])
		text = text[end:]
	}
}

// prefixLen returns the byte length of the longest prefix of text
// that fits into limit UTF-16 code units.
func prefixLen(text string, limit int) int {
	units := 0
	for i, r := range text {
		units += utf16.RuneLen(r)
		if units > limit {
			return i
		}
	}
	return len(text)
}
