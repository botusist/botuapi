package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type Config struct {
	ListenAddr    string
	APIToken      string
	StoreDSN      string
	AppDriver     string
	AppDSN        string
	LogLevel      string
	PublicBaseURL string
	WebhookSecret string
}

func Load() (Config, error) {
	cfg := Config{
		ListenAddr:    env("BOTUAPI_LISTEN_ADDR", ":8899"),
		APIToken:      strings.TrimSpace(os.Getenv("BOTUAPI_API_TOKEN")),
		StoreDSN:      env("BOTUAPI_STORE_DSN", "file:data/whatsmeow.db?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"),
		AppDriver:     strings.ToLower(env("BOTUAPI_APP_DRIVER", "sqlite")),
		AppDSN:        strings.TrimSpace(os.Getenv("BOTUAPI_APP_DSN")),
		LogLevel:      env("BOTUAPI_LOG_LEVEL", "info"),
		PublicBaseURL: env("BOTUAPI_PUBLIC_BASE_URL", "http://127.0.0.1:8899"),
		WebhookSecret: strings.TrimSpace(os.Getenv("BOTUAPI_WEBHOOK_SECRET")),
	}
	if len(cfg.APIToken) < 32 {
		return Config{}, errors.New("BOTUAPI_API_TOKEN deve ter pelo menos 32 caracteres")
	}
	if len(cfg.WebhookSecret) < 32 {
		return Config{}, errors.New("BOTUAPI_WEBHOOK_SECRET deve ter pelo menos 32 caracteres")
	}
	if cfg.AppDriver != "sqlite" && cfg.AppDriver != "mysql" {
		return Config{}, fmt.Errorf("BOTUAPI_APP_DRIVER deve ser sqlite ou mysql")
	}
	if cfg.AppDriver == "mysql" && cfg.AppDSN == "" {
		return Config{}, errors.New("BOTUAPI_APP_DSN e obrigatorio quando BOTUAPI_APP_DRIVER=mysql")
	}
	if !strings.HasPrefix(cfg.ListenAddr, ":") && !strings.Contains(cfg.ListenAddr, ":") {
		return Config{}, fmt.Errorf("BOTUAPI_LISTEN_ADDR invalido: %q", cfg.ListenAddr)
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
