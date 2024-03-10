package main

type Config struct {
	CompletionEndpoint string `long:"CompletionEndpoint" default:"https://llm.api.cloud.yandex.net/foundationModels/v1/completion" env:"COMPLETION_ENDPOINT" description:"url for completions"`
	TgBotKey           string `long:"TgBotKey" env:"TG_BOT_KEY" description:"private key for tg bot"`
	YandexFolder       string `long:"YandexFolder" env:"YANDEX_FOLDER" description:"yandex cloud folder"`
	YandexKey          string `long:"YandexKey" env:"YANDEX_KEY" description:"yandex cloud api key"`
	MessageMaxSize     int    `long:"MessageMaxSize" env:"MESSAGE_MAX_SIZE" default:"4096" description:"telegram message max size"`
}

type gptReq struct {
	ModelUri          string            `json:"modelUri"`
	CompletionOptions CompletionOptions `json:"completionOptions"`
	Messages          []Message         `json:"messages"`
}

type CompletionOptions struct {
	Stream      bool   `json:"stream"`
	Temperature string `json:"temperature"`
	MaxTokens   string `json:"maxTokens"`
}

type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type gptRes struct {
	Result Result `json:"result"`
}

type Alternative struct {
	Message Message `json:"message"`
	Status  string  `json:"status"`
}

type Usage struct {
	InputTextTokens  string `json:"inputTextTokens"`
	CompletionTokens string `json:"completionTokens"`
	TotalTokens      string `json:"totalTokens"`
}

type Result struct {
	Alternatives []Alternative `json:"alternatives"`
	Usage        Usage         `json:"usage"`
	ModelVersion string        `json:"modelVersion"`
}
