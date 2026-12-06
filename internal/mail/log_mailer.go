package mail

import (
	"context"
	"io"
	"log/slog"
	"time"
)

type LogMailer struct {
	handler *slog.JSONHandler
}

func NewLogMailer(output io.Writer) *LogMailer {
	return &LogMailer{handler: slog.NewJSONHandler(output, nil)}
}

func (m *LogMailer) Send(ctx context.Context, recipient, subject, _ string, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	record := slog.NewRecord(time.Now(), slog.LevelInfo, "email", 0)
	record.AddAttrs(slog.String("recipient", recipient), slog.String("subject", subject), slog.String("text", text))
	return m.handler.Handle(ctx, record)
}
