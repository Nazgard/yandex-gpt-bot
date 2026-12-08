// Package yandexgpt is a minimal client for the YandexGPT completion API.
package yandexgpt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const (
	systemPrompt = "Исправь грамматические, орфографические и пунктуационные ошибки в тексте. " +
		"Сохраняй исходный порядок слов. " +
		"Даты и факты не изменять. " +
		"Звёздочками не обрамлять. " +
		"Букву \"ё\" не менять на \"е\". " +
		"Не фантазируй."

	maxTokens       = "2000"
	maxResponseSize = 1 << 20

	statusTruncated = "ALTERNATIVE_STATUS_TRUNCATED_FINAL"
	statusFiltered  = "ALTERNATIVE_STATUS_CONTENT_FILTER"
)

var (
	// ErrTruncated means the model hit the token limit and the answer is incomplete.
	ErrTruncated = errors.New("yandexgpt: answer truncated")
	// ErrFiltered means the model refused to process the text.
	ErrFiltered = errors.New("yandexgpt: answer blocked by content filter")
)

// Client corrects texts with YandexGPT. It is safe for concurrent use.
type Client struct {
	endpoint string
	modelURI string
	apiKey   string
	http     *http.Client
}

// New returns a client for the model of the given Yandex Cloud folder.
func New(endpoint, folder, apiKey string, httpClient *http.Client) *Client {
	return &Client{
		endpoint: endpoint,
		modelURI: "gpt://" + folder + "/yandexgpt",
		apiKey:   apiKey,
		http:     httpClient,
	}
}

type request struct {
	ModelURI string    `json:"modelUri"`
	Options  options   `json:"completionOptions"`
	Messages []message `json:"messages"`
}

type options struct {
	Stream      bool   `json:"stream"`
	Temperature string `json:"temperature"`
	MaxTokens   string `json:"maxTokens"`
}

type message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type response struct {
	Result struct {
		Alternatives []struct {
			Message message `json:"message"`
			Status  string  `json:"status"`
		} `json:"alternatives"`
	} `json:"result"`
}

// Correct returns text with grammar, spelling and punctuation mistakes fixed.
func (c *Client) Correct(ctx context.Context, text string) (string, error) {
	payload, err := json.Marshal(request{
		ModelURI: c.modelURI,
		Options:  options{Temperature: "0", MaxTokens: maxTokens},
		Messages: []message{
			{Role: "system", Text: systemPrompt},
			{Role: "user", Text: text},
		},
	})
	if err != nil {
		return "", fmt.Errorf("yandexgpt: encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("yandexgpt: build request: %w", err)
	}
	req.Header.Set("Authorization", "Api-Key "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("yandexgpt: do request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return "", fmt.Errorf("yandexgpt: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("yandexgpt: unexpected status %s: %s", resp.Status, body)
	}

	var res response
	if err := json.Unmarshal(body, &res); err != nil {
		return "", fmt.Errorf("yandexgpt: decode response: %w", err)
	}
	if len(res.Result.Alternatives) == 0 {
		return "", errors.New("yandexgpt: no alternatives in response")
	}

	alt := res.Result.Alternatives[0]
	switch alt.Status {
	case statusTruncated:
		return "", ErrTruncated
	case statusFiltered:
		return "", ErrFiltered
	}
	if alt.Message.Text == "" {
		return "", errors.New("yandexgpt: empty answer")
	}
	return alt.Message.Text, nil
}
