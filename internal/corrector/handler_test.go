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
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type fakeTelegram struct{ calls []string }

func (f *fakeTelegram) SendMessage(_ context.Context, p *bot.SendMessageParams) (*models.Message, error) {
	f.calls = append(f.calls, "send: "+p.Text)
	return &models.Message{ID: 7}, nil
}

func (f *fakeTelegram) SendMessageDraft(_ context.Context, p *bot.SendMessageDraftParams) (bool, error) {
	f.calls = append(f.calls, "draft "+p.DraftID+": "+p.Text)
	return true, nil
}

func (f *fakeTelegram) SetMessageReaction(_ context.Context, p *bot.SetMessageReactionParams) (bool, error) {
	call := "unreact"
	if len(p.Reaction) > 0 {
		call = "react " + p.Reaction[0].ReactionTypeEmoji.Emoji
	}
	f.calls = append(f.calls, call)
	return true, nil
}

func (f *fakeTelegram) SendDocument(_ context.Context, p *bot.SendDocumentParams) (*models.Message, error) {
	f.calls = append(f.calls, "document: "+p.Caption)
	return &models.Message{}, nil
}

type fakeCorrector struct {
	text string
	err  error
}

func (f fakeCorrector) Correct(_ context.Context, _ string, onText func(string)) (string, error) {
	if onText != nil && f.err == nil {
		onText("при")
	}
	return f.text, f.err
}

type correctorFunc func(context.Context) (string, error)

func (f correctorFunc) Correct(ctx context.Context, _ string, _ func(string)) (string, error) {
	return f(ctx)
}

func message(user int64, text string) *models.Message {
	return &models.Message{
		ID:   7,
		From: &models.User{ID: user},
		Chat: models.Chat{ID: user, Type: models.ChatTypePrivate},
		Text: text,
	}
}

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
			want: []string{"react 👀", "draft 7: при",
				"send: привет\n\n<blockquote expandable><b>Что исправлено</b>\n<s>превет</s> <u>привет</u></blockquote>"},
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
			want:      []string{"react 👀", "send: " + msgFailed},
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(tt.corrector, []int64{allowed}, 10, slog.New(slog.NewTextHandler(io.Discard, nil)))
			tg := &fakeTelegram{}

			err := h.process(t.Context(), tg, message(tt.user, tt.text))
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

func TestStop(t *testing.T) {
	started := make(chan struct{})
	endless := correctorFunc(func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	})
	h := New(endless, []int64{1}, 10, slog.Default())
	tg := &fakeTelegram{}

	done := make(chan error, 1)
	go func() { done <- h.process(t.Context(), tg, message(1, "превет")) }()
	<-started

	h.Handle(t.Context(), nil, &models.Update{
		StoppedMessageGeneration: &models.MessageGenerationStopped{Chat: models.Chat{ID: 1}, DraftID: 7},
	})

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("generation was not stopped")
	}
	if want := []string{"react 👀", "unreact"}; !slices.Equal(tg.calls, want) {
		t.Errorf("calls = %q, want %q", tg.calls, want)
	}
}

func TestCompose(t *testing.T) {
	long := strings.Repeat("а ", 200)
	huge := strings.Repeat("б ", 3000)

	tests := []struct {
		name, before, after string
		messages            int
		needFile            bool
		contains            string
	}{
		{"unchanged", "Верно <тут>", "Верно <тут>", 1, false, "Верно &lt;тут&gt;"},
		{"long uses code block", long, long, 1, false, "<pre>"},
		{"punctuation", "да конечно", "да, конечно", 1, false, "да<u>,</u> конечно"},
		{"changes too long", huge, strings.ReplaceAll(huge, "б", "в"), 2, true, "<pre>"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			answers, needFile := compose(tt.before, tt.after)
			if len(answers) != tt.messages || needFile != tt.needFile {
				t.Fatalf("compose() = %d messages, needFile %v", len(answers), needFile)
			}
			if !strings.Contains(answers[0].text, tt.contains) {
				t.Errorf("text = %q, want it to contain %q", answers[0].text, tt.contains)
			}
		})
	}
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
