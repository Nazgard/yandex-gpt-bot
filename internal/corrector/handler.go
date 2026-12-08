// Package corrector implements the Telegram side of the text correction bot.
package corrector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"bot-yandex-gpt/internal/yandexgpt"
)

const (
	msgForbidden = "Тебе не доступен бот"
	msgTooLong   = "Размер сообщения %d превышает допустимый %d"
	msgFailed    = "Не удалось обработать текст. Попробуйте позже."
	msgTruncated = "Ответ не поместился в лимит модели. Пришлите текст частями."
	msgFiltered  = "Модель отказалась обрабатывать этот текст."

	// reactionSeen marks a message as accepted for processing.
	reactionSeen = "👀"
)

// errStopped is the cancellation cause set when the user stops the generation.
var errStopped = errors.New("stopped by user")

// TextCorrector fixes mistakes in a text. A non-nil onText receives the partial
// result while it is being generated.
type TextCorrector interface {
	Correct(ctx context.Context, text string, onText func(string)) (string, error)
}

// Messenger is the subset of the Telegram API used by the handler.
type Messenger interface {
	SendMessage(ctx context.Context, params *bot.SendMessageParams) (*models.Message, error)
	SendMessageDraft(ctx context.Context, params *bot.SendMessageDraftParams) (bool, error)
	SetMessageReaction(ctx context.Context, params *bot.SetMessageReactionParams) (bool, error)
	SendDocument(ctx context.Context, params *bot.SendDocumentParams) (*models.Message, error)
}

// generation identifies one answer being produced.
type generation struct {
	chatID  int64
	draftID int
}

// Handler answers incoming messages with corrected text and the list of changes.
type Handler struct {
	corrector TextCorrector
	allowed   map[int64]struct{}
	maxRunes  int
	log       *slog.Logger

	mu      sync.Mutex // guards running
	running map[generation]context.CancelCauseFunc
}

// New returns a handler serving only allowedUsers.
func New(corrector TextCorrector, allowedUsers []int64, maxRunes int, log *slog.Logger) *Handler {
	allowed := make(map[int64]struct{}, len(allowedUsers))
	for _, id := range allowedUsers {
		allowed[id] = struct{}{}
	}
	return &Handler{
		corrector: corrector,
		allowed:   allowed,
		maxRunes:  maxRunes,
		log:       log,
		running:   make(map[generation]context.CancelCauseFunc),
	}
}

// Handle is a [bot.HandlerFunc].
func (h *Handler) Handle(ctx context.Context, b *bot.Bot, update *models.Update) {
	if stopped := update.StoppedMessageGeneration; stopped != nil {
		h.stop(generation{stopped.Chat.ID, stopped.DraftID})
		return
	}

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

	// A reaction is only a courtesy: some chats forbid them.
	if err := react(ctx, tg, msg, reactionSeen); err != nil {
		h.log.WarnContext(ctx, "set reaction", "error", err)
	}

	corrected, err := h.correct(ctx, tg, msg)
	switch {
	case errors.Is(err, errStopped):
		return react(ctx, tg, msg, "")
	case err != nil:
		// Details go to the log only: they may expose the API internals.
		_, sendErr := send(ctx, tg, msg, failureText(err))
		return errors.Join(fmt.Errorf("correct text: %w", err), sendErr)
	}

	answers, needFile := compose(msg.Text, corrected)
	for _, a := range answers {
		if err := reply(ctx, tg, msg, a); err != nil {
			return err
		}
	}
	if !needFile {
		return nil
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

// correct runs the corrector. In private chats the text is shown as a draft
// while it is generated, and the user can stop the generation.
func (h *Handler) correct(ctx context.Context, tg Messenger, msg *models.Message) (string, error) {
	// Telegram supports drafts only in private chats.
	if msg.Chat.Type != models.ChatTypePrivate {
		return h.corrector.Correct(ctx, msg.Text, nil)
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	key := generation{msg.Chat.ID, msg.ID}
	h.mu.Lock()
	h.running[key] = cancel
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.running, key)
		h.mu.Unlock()
	}()

	preview := &draft{ctx: ctx, tg: tg, msg: msg, log: h.log}
	corrected, err := h.corrector.Correct(ctx, msg.Text, preview.update)
	if errors.Is(context.Cause(ctx), errStopped) {
		return "", errStopped
	}
	return corrected, err
}

func (h *Handler) stop(key generation) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if cancel, ok := h.running[key]; ok {
		cancel(errStopped)
	}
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

// react sets the bot reaction on a message; an empty emoji removes it.
func react(ctx context.Context, tg Messenger, msg *models.Message, emoji string) error {
	reactions := []models.ReactionType{}
	if emoji != "" {
		reactions = append(reactions, models.ReactionType{
			Type:              models.ReactionTypeTypeEmoji,
			ReactionTypeEmoji: &models.ReactionTypeEmoji{Type: models.ReactionTypeTypeEmoji, Emoji: emoji},
		})
	}

	_, err := tg.SetMessageReaction(ctx, &bot.SetMessageReactionParams{
		ChatID:    msg.Chat.ID,
		MessageID: msg.ID,
		Reaction:  reactions,
	})
	if err != nil {
		return fmt.Errorf("set reaction: %w", err)
	}
	return nil
}

// reply answers the incoming message in the same chat and thread.
func reply(ctx context.Context, tg Messenger, in *models.Message, a answer) error {
	params := &bot.SendMessageParams{
		ChatID:          in.Chat.ID,
		MessageThreadID: in.MessageThreadID,
		Text:            a.text,
		ParseMode:       a.parseMode,
		ReplyParameters: &models.ReplyParameters{MessageID: in.ID, AllowSendingWithoutReply: true},
	}
	if a.copyText != "" {
		params.ReplyMarkup = &models.InlineKeyboardMarkup{
			InlineKeyboard: [][]models.InlineKeyboardButton{{
				{Text: "📋 Скопировать", CopyText: &models.CopyTextButton{Text: a.copyText}},
			}},
		}
	}

	if _, err := tg.SendMessage(ctx, params); err != nil {
		return fmt.Errorf("send message: %w", err)
	}
	return nil
}
