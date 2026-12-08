// Package corrector implements the Telegram side of the text correction bot.
package corrector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"bot-yandex-gpt/internal/yandexgpt"
)

const (
	msgForbidden = "Тебе не доступен бот"
	msgTooLong   = "Размер сообщения %d превышает допустимый %d"
	msgAccepted  = "Запрос принял. Обрабатываю..."
	msgFailed    = "Не удалось обработать текст. Попробуйте позже."
	msgTruncated = "Ответ не поместился в лимит модели. Пришлите текст частями."
	msgFiltered  = "Модель отказалась обрабатывать этот текст."
)

// TextCorrector fixes mistakes in a text.
type TextCorrector interface {
	Correct(ctx context.Context, text string) (string, error)
}

// Messenger is the subset of the Telegram API used by the handler.
type Messenger interface {
	SendMessage(ctx context.Context, params *bot.SendMessageParams) (*models.Message, error)
	EditMessageText(ctx context.Context, params *bot.EditMessageTextParams) (*models.Message, error)
	SendDocument(ctx context.Context, params *bot.SendDocumentParams) (*models.Message, error)
}

// Handler answers incoming messages with corrected text and a diff report.
type Handler struct {
	corrector TextCorrector
	allowed   map[int64]struct{}
	maxRunes  int
	log       *slog.Logger
}

// New returns a handler serving only allowedUsers.
func New(corrector TextCorrector, allowedUsers []int64, maxRunes int, log *slog.Logger) *Handler {
	allowed := make(map[int64]struct{}, len(allowedUsers))
	for _, id := range allowedUsers {
		allowed[id] = struct{}{}
	}
	return &Handler{corrector: corrector, allowed: allowed, maxRunes: maxRunes, log: log}
}

// Handle is a [bot.HandlerFunc].
func (h *Handler) Handle(ctx context.Context, b *bot.Bot, update *models.Update) {
	// Edited messages, channel posts and the like carry no Message or sender.
	msg := update.Message
	if msg == nil || msg.From == nil {
		return
	}
	if err := h.process(ctx, b, msg); err != nil {
		h.log.ErrorContext(ctx, "process message",
			"user_id", msg.From.ID, "chat_id", msg.Chat.ID, "error", err)
	}
}

func (h *Handler) process(ctx context.Context, tg Messenger, msg *models.Message) error {
	if _, ok := h.allowed[msg.From.ID]; !ok {
		_, err := tg.SendMessage(ctx, &bot.SendMessageParams{ChatID: msg.From.ID, Text: msgForbidden})
		if err != nil {
			return fmt.Errorf("send refusal: %w", err)
		}
		return nil
	}

	// Stickers, photos and service messages have nothing to correct.
	if strings.TrimSpace(msg.Text) == "" {
		return nil
	}

	if n := utf8.RuneCountInString(msg.Text); n > h.maxRunes {
		_, err := send(ctx, tg, msg, fmt.Sprintf(msgTooLong, n, h.maxRunes))
		return err
	}

	placeholder, err := send(ctx, tg, msg, msgAccepted)
	if err != nil {
		return err
	}

	corrected, err := h.corrector.Correct(ctx, msg.Text)
	if err != nil {
		// Details go to the log only: they may expose the API internals.
		return errors.Join(
			fmt.Errorf("correct text: %w", err),
			edit(ctx, tg, msg, placeholder.ID, failureText(err)),
		)
	}

	// The corrected text can outgrow the Telegram limit for a single message.
	parts := split(corrected, telegramLimit)
	if err := edit(ctx, tg, msg, placeholder.ID, parts[0]); err != nil {
		return err
	}
	for _, part := range parts[1:] {
		if _, err := send(ctx, tg, msg, part); err != nil {
			return err
		}
	}

	_, err = tg.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:          msg.Chat.ID,
		MessageThreadID: msg.MessageThreadID,
		Caption:         "Исправления",
		Document: &models.InputFileUpload{
			Filename: "Исправления.html",
			Data:     strings.NewReader(report(msg.Text, corrected)),
		},
	})
	if err != nil {
		return fmt.Errorf("send report: %w", err)
	}
	return nil
}

func failureText(err error) string {
	switch {
	case errors.Is(err, yandexgpt.ErrTruncated):
		return msgTruncated
	case errors.Is(err, yandexgpt.ErrFiltered):
		return msgFiltered
	default:
		return msgFailed
	}
}

func send(ctx context.Context, tg Messenger, to *models.Message, text string) (*models.Message, error) {
	sent, err := tg.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:          to.Chat.ID,
		MessageThreadID: to.MessageThreadID,
		Text:            text,
	})
	if err != nil {
		return nil, fmt.Errorf("send message: %w", err)
	}
	return sent, nil
}

func edit(ctx context.Context, tg Messenger, in *models.Message, id int, text string) error {
	_, err := tg.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:    in.Chat.ID,
		MessageID: id,
		Text:      text,
	})
	if err != nil {
		return fmt.Errorf("edit message: %w", err)
	}
	return nil
}
