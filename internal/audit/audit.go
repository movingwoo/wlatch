// Package audit attaches the request's client information to structured events.
package audit

import (
	"context"
	"io"
	"log/slog"
)

type clientKey struct{}
type recoveryKey struct{}

// WithRecoveryLog keeps committed changes needed after a restore at INFO even
// when the operator filters routine diagnostics at WARN or ERROR.
func WithRecoveryLog(ctx context.Context, out io.Writer) context.Context {
	log := slog.New(slog.NewJSONHandler(out, nil)).With("ip", "", "user_agent", "passkey-gate CLI")
	return context.WithValue(ctx, recoveryKey{}, log)
}

func RecoveryLog(ctx context.Context) *slog.Logger {
	if log, ok := ctx.Value(recoveryKey{}).(*slog.Logger); ok {
		return log
	}
	return Log(ctx)
}

func WithClient(ctx context.Context, ip, userAgent string) context.Context {
	return context.WithValue(ctx, clientKey{}, slog.Default().With("ip", ip, "user_agent", userAgent))
}

func Log(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(clientKey{}).(*slog.Logger); ok {
		return l
	}
	return slog.Default().With("ip", "", "user_agent", "passkey-gate CLI")
}
