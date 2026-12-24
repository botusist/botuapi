package logging

import (
	"log/slog"
	"strings"

	waLog "go.mau.fi/whatsmeow/util/log"
)

type WhatsmeowLogger struct {
	logger *slog.Logger
	module string
}

func NewWhatsmeow(logger *slog.Logger, module string) waLog.Logger {
	return &WhatsmeowLogger{logger: logger, module: module}
}

func (l *WhatsmeowLogger) Sub(module string) waLog.Logger {
	return &WhatsmeowLogger{logger: l.logger, module: l.module + "/" + module}
}

func (l *WhatsmeowLogger) Debugf(message string, args ...any) {
	lower := strings.ToLower(message)
	if strings.Contains(lower, "qr code") || strings.Contains(lower, "adv secret") {
		l.logger.Debug("evento sensivel do whatsmeow", "module", l.module, "redacted", true)
		return
	}
	l.log(slog.LevelDebug, message, args...)
}
func (l *WhatsmeowLogger) Infof(message string, args ...any) { l.log(slog.LevelInfo, message, args...) }
func (l *WhatsmeowLogger) Warnf(message string, args ...any) { l.log(slog.LevelWarn, message, args...) }
func (l *WhatsmeowLogger) Errorf(message string, args ...any) {
	l.log(slog.LevelError, message, args...)
}

func (l *WhatsmeowLogger) log(level slog.Level, message string, args ...any) {
	// Messages are kept in a single field so formatting placeholders cannot
	// accidentally become structured attributes. whatsmeow does not log keys.
	l.logger.Log(nil, level, message, "module", l.module, "args", args)
}
