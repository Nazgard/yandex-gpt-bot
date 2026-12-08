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

	maxTokens = "2000"
	// Every streamed chunk repeats the whole text, so the limit is generous.
	maxResponseSize = 32 << 20
	maxErrorSize    = 4 << 10

	statusPartial = "ALTERNATIVE_STATUS_PARTIAL"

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
// If onText is not nil, the answer is streamed and onText receives everything
// generated so far.
func (c *Client) Correct(ctx context.Context, text string, onText func(string)) (string, error) {
	payload, err := json.Marshal(request{
		ModelURI: c.modelURI,
		Options:  options{Stream: onText != nil, Temperature: "0", MaxTokens: maxTokens},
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

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorSize))
		return "", fmt.Errorf("yandexgpt: unexpected status %s: %s", resp.Status, body)
	}
	return readAnswer(io.LimitReader(resp.Body, maxResponseSize), onText)
}

// readAnswer reads a sequence of JSON responses: a single one, or one per
// streamed chunk. Each carries the whole text generated so far.
func readAnswer(r io.Reader, onText func(string)) (string, error) {
	decoder := json.NewDecoder(r)
	var text, status string
	for {
		var res response
		err := decoder.Decode(&res)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("yandexgpt: decode response: %w", err)
		}
		if len(res.Result.Alternatives) == 0 {
			return "", errors.New("yandexgpt: no alternatives in response")
		}

		alt := res.Result.Alternatives[0]
		text, status = alt.Message.Text, alt.Status
		if onText != nil && status == statusPartial && text != "" {
			onText(text)
		}
	}

	switch {
	case status == statusTruncated:
		return "", ErrTruncated
	case status == statusFiltered:
		return "", ErrFiltered
	case status == statusPartial:
		return "", fmt.Errorf("yandexgpt: stream interrupted: %w", io.ErrUnexpectedEOF)
	case text == "":
		return "", errors.New("yandexgpt: empty answer")
	}
	return text, nil
}
