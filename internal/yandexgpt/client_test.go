package yandexgpt

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestCorrect(t *testing.T) {
	answer := func(status string) string {
		return `{"result":{"alternatives":[{"message":{"role":"assistant","text":"Привет!"},"status":"` + status + `"}]}}`
	}

	tests := []struct {
		name    string
		code    int
		body    string
		want    string
		wantErr bool
		errIs   error
	}{
		{name: "ok", code: http.StatusOK, body: answer("ALTERNATIVE_STATUS_FINAL"), want: "Привет!"},
		{name: "truncated", code: http.StatusOK, body: answer(statusTruncated), wantErr: true, errIs: ErrTruncated},
		{name: "filtered", code: http.StatusOK, body: answer(statusFiltered), wantErr: true, errIs: ErrFiltered},
		{name: "api error", code: http.StatusUnauthorized, body: `{"error":"bad key"}`, wantErr: true},
		{name: "no alternatives", code: http.StatusOK, body: `{"result":{}}`, wantErr: true},
		{name: "not json", code: http.StatusOK, body: `<html>`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("Authorization"); got != "Api-Key key" {
					t.Errorf("Authorization = %q", got)
				}
				var req request
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Errorf("decode request: %v", err)
				}
				if req.ModelURI != "gpt://folder/yandexgpt" || len(req.Messages) != 2 || req.Messages[1].Text != "превет" {
					t.Errorf("unexpected request: %+v", req)
				}
				w.WriteHeader(tt.code)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer srv.Close()

			got, err := New(srv.URL, "folder", "key", srv.Client()).Correct(t.Context(), "превет", nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.errIs != nil && !errors.Is(err, tt.errIs) {
				t.Errorf("error = %v, want %v", err, tt.errIs)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCorrectStream(t *testing.T) {
	chunk := func(text, status string) string {
		return `{"result":{"alternatives":[{"message":{"role":"assistant","text":"` + text + `"},"status":"` + status + `"}]}}` + "\n"
	}
	serve := func(body string) *Client {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req request
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.Options.Stream {
				t.Errorf("stream is not requested: %+v, %v", req.Options, err)
			}
			_, _ = io.WriteString(w, body)
		}))
		t.Cleanup(srv.Close)
		return New(srv.URL, "folder", "key", srv.Client())
	}

	var seen []string
	client := serve(chunk("При", statusPartial) + chunk("Привет", statusPartial) + chunk("Привет!", "ALTERNATIVE_STATUS_FINAL"))
	got, err := client.Correct(t.Context(), "превет", func(text string) { seen = append(seen, text) })
	if err != nil || got != "Привет!" {
		t.Fatalf("Correct() = %q, %v", got, err)
	}
	if want := []string{"При", "Привет"}; !slices.Equal(seen, want) {
		t.Errorf("progress = %q, want %q", seen, want)
	}

	_, err = serve(chunk("При", statusPartial)).Correct(t.Context(), "превет", func(string) {})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("interrupted stream: error = %v", err)
	}
}
