package main

import (
	"os"
	"slices"
	"testing"
)

func TestParseConfig(t *testing.T) {
	required := []string{"--TgBotKey=t", "--YandexFolder=f", "--YandexKey=k"}

	// t.Setenv restores the variable afterwards; Unsetenv hides the host value.
	for _, name := range []string{"TG_BOT_KEY", "YANDEX_FOLDER", "YANDEX_KEY", "MESSAGE_MAX_SIZE", "ALLOWED_USER_IDS", "ENABLED", "ADDR"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}

	t.Run("defaults", func(t *testing.T) {
		cfg, err := parseConfig(required)
		if err != nil {
			t.Fatal(err)
		}
		if want := []int64{2170045, 980797409}; !slices.Equal(cfg.AllowedUserIDs, want) {
			t.Errorf("AllowedUserIDs = %v, want %v", cfg.AllowedUserIDs, want)
		}
	})

	t.Run("allowed users from env replace defaults", func(t *testing.T) {
		t.Setenv("ALLOWED_USER_IDS", "5,6")
		cfg, err := parseConfig(required)
		if err != nil {
			t.Fatal(err)
		}
		if want := []int64{5, 6}; !slices.Equal(cfg.AllowedUserIDs, want) {
			t.Errorf("AllowedUserIDs = %v, want %v", cfg.AllowedUserIDs, want)
		}
	})

	t.Run("missing keys", func(t *testing.T) {
		if _, err := parseConfig(nil); err == nil {
			t.Error("want error")
		}
	})

	t.Run("proxy without address", func(t *testing.T) {
		if _, err := parseConfig(append(required, "--ProxyEnable")); err == nil {
			t.Error("want error")
		}
	})
}
