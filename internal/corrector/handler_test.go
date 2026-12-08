package corrector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type fakeTelegram struct{ calls []string }

func (f *fakeTelegram) SendMessage(_ context.Context, p *bot.SendMessageParams) (*models.Message, error) {
	f.calls = append(f.calls, "send: "+p.Text)
	return &models.Message{ID: 7}, nil
}

func (f *fakeTelegram) EditMessageText(_ context.Context, p *bot.EditMessageTextParams) (*models.Message, error) {
	f.calls = append(f.calls, fmt.Sprintf("edit %d: %s", p.MessageID, p.Text))
	return &models.Message{ID: p.MessageID}, nil
}

func (f *fakeTelegram) SendDocument(_ context.Context, p *bot.SendDocumentParams) (*models.Message, error) {
	f.calls = append(f.calls, "document: "+p.Caption)
	return &models.Message{}, nil
}

type fakeCorrector struct {
	text string
	err  error
}

func (f fakeCorrector) Correct(context.Context, string) (string, error) { return f.text, f.err }

func TestProcess(t *testing.T) {
	const allowed = 1

	tests := []struct {
		name      string
		user      int64
		text      string
		corrector fakeCorrector
		want      []string
		wantErr   bool
	}{
		{
			name: "corrects text", user: allowed, text: "превет",
			corrector: fakeCorrector{text: "привет"},
			want:      []string{"send: " + msgAccepted, "edit 7: привет", "document: Исправления"},
		},
		{name: "unknown user", user: 2, text: "превет", want: []string{"send: " + msgForbidden}},
		{name: "no text", user: allowed},
		{
			name: "too long", user: allowed, text: "одиннадцать",
			want: []string{"send: " + fmt.Sprintf(msgTooLong, 11, 10)},
		},
		{
			name: "api failure is not shown to the user", user: allowed, text: "превет",
			corrector: fakeCorrector{err: errors.New("secret details")},
			want:      []string{"send: " + msgAccepted, "edit 7: " + msgFailed},
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(tt.corrector, []int64{allowed}, 10, slog.New(slog.NewTextHandler(io.Discard, nil)))
			tg := &fakeTelegram{}

			err := h.process(t.Context(), tg, &models.Message{From: &models.User{ID: tt.user}, Text: tt.text})
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if !slices.Equal(tg.calls, tt.want) {
				t.Errorf("calls = %q, want %q", tg.calls, tt.want)
			}
		})
	}
}

func TestHandleIgnoresUpdatesWithoutSender(t *testing.T) {
	h := New(fakeCorrector{}, nil, 10, slog.Default())
	// Both would panic on the nil *bot.Bot if they were not skipped.
	h.Handle(t.Context(), nil, &models.Update{})
	h.Handle(t.Context(), nil, &models.Update{Message: &models.Message{}})
}

func TestSplit(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		limit int
		want  []string
	}{
		{"fits", "abc", 3, []string{"abc"}},
		{"newline wins over space", "ab\ncd ef", 7, []string{"ab\n", "cd ef"}},
		{"space", "abc def", 5, []string{"abc ", "def"}},
		{"hard cut keeps runes whole", "абвгд", 2, []string{"аб", "вг", "д"}},
		{"surrogate pairs count twice", "😀😀😀", 4, []string{"😀😀", "😀"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := split(tt.text, tt.limit); !slices.Equal(got, tt.want) {
				t.Errorf("split() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReportEscapesHTML(t *testing.T) {
	got := report("<b>", "<b>!")
	if strings.Contains(got, "<b>") || !strings.Contains(got, "&lt;b&gt;") {
		t.Errorf("user text is not escaped: %s", got)
	}
}
