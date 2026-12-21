package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"wlatch/internal/audit"
)

func (a *admin) renamePasskey(ctx context.Context, id int64, label string) error {
	if !utf8.ValidString(label) || strings.ContainsFunc(label, unicode.IsControl) {
		return errors.New("passkey label must be valid text without control characters")
	}
	label = strings.TrimSpace(label)
	if label == "" || utf8.RuneCountInString(label) > 64 {
		return errors.New("passkey label must be 1 to 64 characters")
	}
	var userID int64
	err := a.db.QueryRowContext(ctx, "UPDATE credentials SET label=? WHERE id=? RETURNING user_id", label, id).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("passkey not found")
	}
	if err != nil {
		return err
	}
	audit.Log(ctx).Info("credential.renamed", "credential_id", id, "user_id", userID)
	return nil
}
