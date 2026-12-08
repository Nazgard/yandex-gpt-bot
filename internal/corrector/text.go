package corrector

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/go-telegram/bot/models"
	"github.com/sergi/go-diff/diffmatchpatch"
)

const (
	// telegramLimit is the maximum message length in UTF-16 code units.
	telegramLimit = 4096
	// copyLimit is the maximum length of the text behind a copy button.
	copyLimit = 256

	titleChanges   = "Что исправлено"
	titleUnchanged = "✅ Ошибок не нашлось"
)

// answer is one message to send.
type answer struct {
	text      string
	parseMode models.ParseMode
	copyText  string // adds a copy button when not empty
}

// compose lays out the corrected text and the list of changes as messages.
// Short texts get a copy button, longer ones a code block that is copied by a
// tap. needFile reports that the changes are too long to be shown in the chat.
func compose(original, corrected string) (answers []answer, needFile bool) {
	short := length(corrected) <= copyLimit

	for _, part := range split(corrected, telegramLimit) {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		a := answer{text: html.EscapeString(part), parseMode: models.ParseModeHTML}
		if short {
			a.copyText = part
		} else {
			a.text = "<pre>" + a.text + "</pre>"
		}
		answers = append(answers, a)
	}

	note, size := titleUnchanged, length(titleUnchanged)
	if strings.TrimSpace(original) != strings.TrimSpace(corrected) {
		markup, visible := markChanges(original, corrected)
		note = "<blockquote expandable><b>" + titleChanges + "</b>\n" + markup + "</blockquote>"
		size = length(titleChanges) + 1 + visible
	}

	const separator = "\n\n"
	switch {
	case size > telegramLimit:
		return answers, true
	case len(answers) == 1 && length(corrected)+len(separator)+size <= telegramLimit:
		answers[0].text += separator + note
	default:
		answers = append(answers, answer{text: note, parseMode: models.ParseModeHTML})
	}
	return answers, false
}

// markChanges returns Telegram HTML with removed words struck through and added
// words underlined, along with the number of characters the user will see.
func markChanges(original, corrected string) (markup string, visible int) {
	var out strings.Builder
	var previous diffmatchpatch.Operation

	for _, d := range diffWords(original, corrected) {
		// Keep a removed word and its replacement visually apart.
		if previous == diffmatchpatch.DiffDelete && d.Type == diffmatchpatch.DiffInsert {
			out.WriteByte(' ')
			visible++
		}
		previous = d.Type
		visible += length(d.Text)

		text := html.EscapeString(d.Text)
		switch d.Type {
		case diffmatchpatch.DiffDelete:
			out.WriteString("<s>" + text + "</s>")
		case diffmatchpatch.DiffInsert:
			out.WriteString("<u>" + text + "</u>")
		default:
			out.WriteString(text)
		}
	}
	return out.String(), visible
}

// diffWords compares texts word by word: a character diff is unreadable in chat.
func diffWords(original, corrected string) []diffmatchpatch.Diff {
	// Every distinct token is encoded as one rune, starting above the surrogates.
	const base = 0xE000
	var tokens []string
	codes := make(map[string]rune)

	encode := func(text string) []rune {
		var encoded []rune
		for _, token := range tokenize(text) {
			code, ok := codes[token]
			if !ok {
				code = base + rune(len(tokens))
				codes[token] = code
				tokens = append(tokens, token)
			}
			encoded = append(encoded, code)
		}
		return encoded
	}

	dmp := diffmatchpatch.New()
	diffs := dmp.DiffCleanupSemantic(dmp.DiffMainRunes(encode(original), encode(corrected), false))

	for i := range diffs {
		var text strings.Builder
		for _, code := range diffs[i].Text {
			text.WriteString(tokens[code-base])
		}
		diffs[i].Text = text.String()
	}
	return diffs
}

// tokenize splits text into words, runs of spaces and single other characters.
func tokenize(text string) []string {
	kind := func(r rune) int {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
			return 1
		case unicode.IsSpace(r):
			return 2
		default:
			return 0
		}
	}

	var tokens []string
	start, current := 0, -1
	for i, r := range text {
		k := kind(r)
		if i > 0 && (k == 0 || k != current) {
			tokens = append(tokens, text[start:i])
			start = i
		}
		current = k
	}
	if text != "" {
		tokens = append(tokens, text[start:])
	}
	return tokens
}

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

// length returns the number of UTF-16 code units in text.
func length(text string) int {
	units := 0
	for _, r := range text {
		units += utf16.RuneLen(r)
	}
	return units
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
