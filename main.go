// Command bot-yandex-gpt is a Telegram bot that fixes mistakes in texts with YandexGPT.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/umputun/go-flags"

	"bot-yandex-gpt/internal/corrector"
	"bot-yandex-gpt/internal/yandexgpt"
)

const (
	completionTimeout = time.Minute
	pollTimeout       = time.Minute
	// telegramTimeout must exceed pollTimeout, or long polling gets cut off.
	telegramTimeout = pollTimeout + 30*time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		var flagsErr *flags.Error
		if errors.As(err, &flagsErr) && flagsErr.Type == flags.ErrHelp {
			fmt.Println(flagsErr.Message)
			return
		}
		// Transport errors quote the request URL, which contains the bot token.
		fmt.Fprintln(os.Stderr, "error:", redact(err.Error(), os.Getenv("TG_BOT_KEY")))
		stop()
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	cfg, err := parseConfig(args)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	log := newLogger(cfg.TgBotKey)

	gpt := yandexgpt.New(cfg.CompletionEndpoint, cfg.YandexFolder, cfg.YandexKey,
		&http.Client{Timeout: completionTimeout})
	handler := corrector.New(gpt, cfg.AllowedUserIDs, cfg.MessageMaxSize, log)

	b, err := bot.New(cfg.TgBotKey,
		bot.WithDefaultHandler(handler.Handle),
		bot.WithHTTPClient(pollTimeout, newTelegramClient(cfg.Proxy)),
		bot.WithAllowedUpdates(bot.AllowedUpdates{
			models.AllowedUpdateMessage,
			models.AllowedUpdateStoppedMessageGeneration,
		}),
		bot.WithErrorsHandler(func(err error) { log.Error("telegram", "error", err) }),
	)
	if err != nil {
		// %s rather than %w: the cause must not escape redaction.
		return fmt.Errorf("create bot: %s", redact(err.Error(), cfg.TgBotKey))
	}

	log.Info("bot started", "proxy", cfg.Proxy.Enabled)
	b.Start(ctx) // blocks until ctx is done and all handlers have returned
	log.Info("bot stopped")
	return nil
}

// newTelegramClient returns the client for the Telegram API,
// going through the SOCKS5 proxy if it is enabled.
func newTelegramClient(cfg proxyConfig) *http.Client {
	client := &http.Client{Timeout: telegramTimeout}
	if !cfg.Enabled {
		return client
	}

	proxyURL := &url.URL{Scheme: "socks5", Host: cfg.Addr}
	if cfg.User != "" && cfg.Pass != "" {
		proxyURL.User = url.UserPassword(cfg.User, cfg.Pass)
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	client.Transport = transport
	return client
}

// newLogger returns a logger that never writes the secret.
func newLogger(secret string) *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if err, ok := a.Value.Any().(error); ok {
				return slog.String(a.Key, redact(err.Error(), secret))
			}
			return a
		},
	}))
}

func redact(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "***")
}
