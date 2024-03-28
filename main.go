package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/sergi/go-diff/diffmatchpatch"
	"github.com/umputun/go-flags"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"
)

var dmp = diffmatchpatch.New()
var httpClient = http.Client{Timeout: 1 * time.Minute}
var config = &Config{}
var allowedUserIds = map[int64]any{2170045: nil, 980797409: nil}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if _, err := flags.Parse(config); err != nil {
		log.Fatal(err)
	}

	opts := []bot.Option{
		bot.WithDefaultHandler(textCorrectionHandler),
	}

	b, err := bot.New(config.TgBotKey, opts...)
	if err != nil {
		panic(err.Error())
	}

	b.Start(ctx)

	select {
	case <-ctx.Done():
		return
	}
}

func textCorrectionHandler(ctx context.Context, b *bot.Bot, update *models.Update) {
	_, e := allowedUserIds[update.Message.From.ID]
	if !e {
		messageParams := bot.SendMessageParams{
			ChatID: update.Message.From.ID,
			Text:   "Тебе не доступен бот",
		}
		_, err := b.SendMessage(ctx, &messageParams)
		if err != nil {
			log.Println(err.Error())
		}
		return
	}
	sourceText := update.Message.Text
	sourceTextRunes := []rune(sourceText)
	if len(sourceTextRunes) > config.MessageMaxSize {
		messageParams := bot.SendMessageParams{
			ChatID: update.Message.Chat.ID,
			Text:   fmt.Sprintf("Размер сообщения %d превышает допустимый %d", len(sourceTextRunes), config.MessageMaxSize),
		}
		_, err := b.SendMessage(ctx, &messageParams)
		if err != nil {
			log.Println(err.Error())
		}
		return
	}

	awaitMessage, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:          update.Message.Chat.ID,
		MessageThreadID: update.Message.MessageThreadID,
		Text:            "Запрос принял. Обрабатываю...",
	})
	if err != nil {
		log.Println(err.Error())
	}

	patchedText := completion(sourceText)

	editMessageParams := bot.EditMessageTextParams{
		ChatID:    update.Message.Chat.ID,
		MessageID: awaitMessage.ID,
		Text:      patchedText,
	}
	msg, err := b.EditMessageText(ctx, &editMessageParams)
	if err != nil {
		log.Println(err.Error())
	}

	diffs := dmp.DiffMain(sourceText, patchedText, false)
	html := fmt.Sprintf("<html lang=\"ru\"> <head> <meta charset=\"utf-8\"> </head> <body>%s</body> </html>", dmp.DiffPrettyHtml(diffs))

	docParams := bot.SendDocumentParams{
		ChatID:          update.Message.Chat.ID,
		Caption:         "Исправления",
		MessageThreadID: msg.MessageThreadID,
		Document: &models.InputFileUpload{
			Filename: "Исправления.html",
			Data:     bytes.NewReader([]byte(html)),
		},
	}
	_, err = b.SendDocument(ctx, &docParams)
	if err != nil {
		log.Println(err.Error())
	}
}

func completion(txt string) string {
	req := gptReq{
		ModelUri: fmt.Sprintf("gpt://%s/yandexgpt", config.YandexFolder),
		CompletionOptions: CompletionOptions{
			Stream:      false,
			Temperature: "0",
			MaxTokens:   "2000",
		},
		Messages: []Message{
			{
				Role: "system",
				Text: "Исправь грамматические, орфографические и пунктуационные ошибки в тексте. " +
					"Сохраняй исходный порядок слов. " +
					"Даты и факты не изменять. " +
					"Звёздочками не обрамлять. " +
					"Букву \"ё\" не менять на \"е\". " +
					"Не фантазируй.",
			},
			{
				Role: "user",
				Text: txt,
			},
		},
	}
	marshal, _ := json.Marshal(req)
	body := bytes.NewReader(marshal)
	httpReq, _ := http.NewRequest("POST", config.CompletionEndpoint, body)
	httpReq.Header.Set("Authorization", fmt.Sprintf("Api-Key %s", config.YandexKey))
	resp, err := httpClient.Do(httpReq)
	defer resp.Body.Close()
	if err != nil {
		return err.Error()
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return err.Error()
	}
	var s gptRes
	err = json.Unmarshal(bodyBytes, &s)
	if err != nil {
		return err.Error()
	}

	return s.Result.Alternatives[0].Message.Text
}
