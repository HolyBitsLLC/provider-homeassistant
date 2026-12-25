package ha

import (
	"strings"
	"testing"
	"time"
)

func TestParseCredentials(t *testing.T) {
	t.Run("valid with defaults", func(t *testing.T) {
		cfg, err := ParseCredentials([]byte(`{"url":"https://ha.example.com/","token":"abc123"}`))
		if err != nil {
			t.Fatalf("ParseCredentials() error: %v", err)
		}
		if cfg.URL != "https://ha.example.com" {
			t.Errorf("URL = %q, want normalized without trailing slash", cfg.URL)
		}
		if cfg.Token != "abc123" {
			t.Errorf("Token = %q, want abc123", cfg.Token)
		}
		if cfg.Insecure {
			t.Errorf("Insecure = true, want false")
		}
		if cfg.Timeout != DefaultTimeout {
			t.Errorf("Timeout = %v, want %v", cfg.Timeout, DefaultTimeout)
		}
	})

	t.Run("valid with options", func(t *testing.T) {
		cfg, err := ParseCredentials([]byte(`{"url":"http://homeassistant.local:8123","token":"tok","insecure":true,"timeout":"12s"}`))
		if err != nil {
			t.Fatalf("ParseCredentials() error: %v", err)
		}
		if cfg.URL != "http://homeassistant.local:8123" {
			t.Errorf("URL = %q", cfg.URL)
		}
		if !cfg.Insecure {
			t.Errorf("Insecure = false, want true")
		}
		if cfg.Timeout != 12*time.Second {
			t.Errorf("Timeout = %v, want 12s", cfg.Timeout)
		}
	})

	bad := []struct {
		name string
		in   string
		want string
	}{
		{"missing url", `{"token":"secret-token"}`, "url is required"},
		{"bad scheme", `{"url":"ftp://ha.example.com","token":"secret-token"}`, "http or https"},
		{"missing host", `{"url":"https://","token":"secret-token"}`, "include a host"},
		{"missing token", `{"url":"https://ha.example.com"}`, "token is required"},
		{"bad json", `{not json`, "cannot parse"},
		{"bad timeout", `{"url":"https://ha.example.com","token":"secret-token","timeout":"soon"}`, "invalid timeout"},
		{"negative timeout", `{"url":"https://ha.example.com","token":"secret-token","timeout":"-1s"}`, "positive"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCredentials([]byte(tc.in))
			if err == nil {
				t.Fatalf("ParseCredentials() error = nil, want error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.want)
			}
			if strings.Contains(err.Error(), "secret-token") {
				t.Errorf("error leaked token: %q", err.Error())
			}
		})
	}
}
