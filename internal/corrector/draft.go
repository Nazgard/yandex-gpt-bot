package corrector

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// draftInterval limits how often the draft is redrawn to respect rate limits.
const draftInterval = 700 * time.Millisecond

// draft streams a partial answer to a private chat. Telegram replaces it with
// the next message the bot sends there.
type draft struct {
	ctx    context.Context
	tg     Messenger
	msg    *models.Message
	log    *slog.Logger
	last   time.Time
	broken bool
}

// update shows text unless the draft was redrawn too recently. A failure only
// switches the preview off: the final answer does not depend on it.
func (d *draft) update(text string) {
	if d.broken || time.Since(d.last) < draftInterval {
		return
	}
	d.last = time.Now()

	text = text[:prefixLen(text, telegramLimit)]
	_, err := d.tg.SendMessageDraft(d.ctx, &bot.SendMessageDraftParams{
		ChatID:          d.msg.Chat.ID,
		MessageThreadID: d.msg.MessageThreadID,
		DraftID:         strconv.Itoa(d.msg.ID),
		Text:            text,
		CanStop:         true,
	})
	if err != nil && d.ctx.Err() == nil {
		d.broken = true
		d.log.WarnContext(d.ctx, "send draft", "error", err)
	}
}
