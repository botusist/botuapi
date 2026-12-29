package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	sqlite "modernc.org/sqlite"

	"go.mau.fi/whatsmeow/store/sqlstore"

	"github.com/botuapi/server/internal/api"
	"github.com/botuapi/server/internal/config"
	"github.com/botuapi/server/internal/logging"
	"github.com/botuapi/server/internal/session"
	appstore "github.com/botuapi/server/internal/store"
	"github.com/botuapi/server/internal/webhook"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuracao invalida", "error", err)
		os.Exit(2)
	}
	level := slog.LevelInfo
	if strings.EqualFold(cfg.LogLevel, "debug") {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	if err := ensureStoreDirectory(cfg.StoreDSN); err != nil {
		logger.Error("falha ao criar diretorio de dados", "error", err)
		os.Exit(1)
	}
	// modernc is pure Go and registers "sqlite". whatsmeow's dbutil expects the
	// conventional dialect/driver name "sqlite3", so register a safe alias.
	sql.Register("sqlite3", &sqlite.Driver{})
	credentialDB, err := sql.Open("sqlite3", cfg.StoreDSN)
	if err != nil {
		logger.Error("falha ao abrir armazenamento", "error", err)
		os.Exit(1)
	}
	credentialDB.SetMaxOpenConns(1)
	defer credentialDB.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	container := sqlstore.NewWithDB(credentialDB, "sqlite3", logging.NewWhatsmeow(logger, "database"))
	if err := container.Upgrade(ctx); err != nil {
		cancel()
		logger.Error("falha ao migrar sqlstore whatsmeow", "error", err)
		os.Exit(1)
	}
	applicationDB := credentialDB
	if cfg.AppDriver == "mysql" {
		applicationDB, err = sql.Open("mysql", cfg.AppDSN)
		if err != nil {
			cancel()
			logger.Error("falha ao abrir MySQL da aplicacao", "error", err)
			os.Exit(1)
		}
		applicationDB.SetMaxOpenConns(25)
		applicationDB.SetMaxIdleConns(5)
		applicationDB.SetConnMaxLifetime(5 * time.Minute)
		defer applicationDB.Close()
		if err := applicationDB.PingContext(ctx); err != nil {
			cancel()
			logger.Error("falha ao conectar ao MySQL da aplicacao", "error", err)
			os.Exit(1)
		}
	}
	store := appstore.NewWithDialect(applicationDB, cfg.AppDriver)
	if err := store.Migrate(ctx); err != nil {
		cancel()
		logger.Error("falha ao migrar metadados", "error", err)
		os.Exit(1)
	}
	bootstrapHash := sha256.Sum256([]byte(cfg.APIToken))
	if err := store.EnsureBootstrapAPIToken(ctx, bootstrapHash[:]); err != nil {
		cancel()
		logger.Error("falha ao configurar token bootstrap", "error", err)
		os.Exit(1)
	}
	dispatcher := webhook.New(cfg.WebhookSecret, logger)
	dispatcher.Start(context.Background(), store)
	defer dispatcher.Stop()
	manager := session.NewManager(store, container, dispatcher, logger)
	storePath := strings.TrimPrefix(strings.SplitN(cfg.StoreDSN, "?", 2)[0], "file:")
	if storePath != "" && storePath != ":memory:" {
		manager.SetMediaDir(filepath.Join(filepath.Dir(storePath), "incoming-media"))
	}
	if err := manager.Restore(ctx); err != nil {
		cancel()
		logger.Error("falha ao restaurar sessoes", "error", err)
		os.Exit(1)
	}
	cancel()
	go manager.RestoreConnections(context.Background())

	httpServer := &http.Server{Addr: cfg.ListenAddr, Handler: api.New(manager, applicationDB, credentialDB, store, logger), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	errorsCh := make(chan error, 1)
	go func() {
		logger.Info("servidor iniciado", "listen_addr", cfg.ListenAddr)
		errorsCh <- httpServer.ListenAndServe()
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	select {
	case sig := <-signals:
		logger.Info("encerramento solicitado", "signal", sig.String())
	case err := <-errorsCh:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("servidor HTTP encerrou", "error", err)
		}
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer shutdownCancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("encerramento HTTP incompleto", "error", err)
	}
	manager.Close()
	logger.Info("servidor encerrado")
}

func ensureStoreDirectory(dsn string) error {
	path := strings.TrimPrefix(strings.SplitN(dsn, "?", 2)[0], "file:")
	if path == "" || path == ":memory:" {
		return nil
	}
	return os.MkdirAll(filepath.Dir(path), 0o750)
}
