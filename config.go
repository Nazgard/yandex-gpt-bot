package main

import (
	"errors"
	"fmt"

	"github.com/umputun/go-flags"
)

type config struct {
	CompletionEndpoint string  `long:"CompletionEndpoint" env:"COMPLETION_ENDPOINT" default:"https://llm.api.cloud.yandex.net/foundationModels/v1/completion" description:"url for completions"`
	TgBotKey           string  `long:"TgBotKey" env:"TG_BOT_KEY" description:"private key for tg bot"`
	YandexFolder       string  `long:"YandexFolder" env:"YANDEX_FOLDER" description:"yandex cloud folder"`
	YandexKey          string  `long:"YandexKey" env:"YANDEX_KEY" description:"yandex cloud api key"`
	MessageMaxSize     int     `long:"MessageMaxSize" env:"MESSAGE_MAX_SIZE" default:"4096" description:"telegram message max size"`
	AllowedUserIDs     []int64 `long:"AllowedUserID" env:"ALLOWED_USER_IDS" env-delim:"," default:"2170045" default:"980797409" description:"telegram users allowed to use the bot"`
	Proxy              proxyConfig
}

type proxyConfig struct {
	Enabled bool   `long:"ProxyEnable" env:"ENABLED" description:"Proxy is enabled"`
	Addr    string `long:"ProxyAdd" env:"ADDR" description:"Proxy addr"`
	User    string `long:"ProxyUser" env:"USER" description:"Proxy user"`
	Pass    string `long:"ProxyPass" env:"PASS" description:"Proxy pass"`
}

func parseConfig(args []string) (config, error) {
	var cfg config
	if _, err := flags.NewParser(&cfg, flags.HelpFlag|flags.PassDoubleDash).ParseArgs(args); err != nil {
		return config{}, err
	}
	return cfg, cfg.validate()
}

func (c config) validate() error {
	var errs []error
	for _, required := range []struct{ name, value string }{
		{"TG_BOT_KEY", c.TgBotKey},
		{"YANDEX_FOLDER", c.YandexFolder},
		{"YANDEX_KEY", c.YandexKey},
	} {
		if required.value == "" {
			errs = append(errs, fmt.Errorf("%s is not set", required.name))
		}
	}
	if c.MessageMaxSize <= 0 {
		errs = append(errs, errors.New("MESSAGE_MAX_SIZE must be positive"))
	}
	if c.Proxy.Enabled && c.Proxy.Addr == "" {
		errs = append(errs, errors.New("proxy is enabled, but address is empty"))
	}
	return errors.Join(errs...)
}
