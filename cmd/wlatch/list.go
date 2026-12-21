package main

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"
)

// Keep token hashes, public keys and session identifiers out of administrative output.
func (a *admin) list(ctx context.Context, kind string, userID int64) error {
	var query string
	var args []any
	switch kind {
	case "users":
		query = `SELECT id AS ID,name AS NAME,disabled AS DISABLED,datetime(created_at/1000,'unixepoch') AS CREATED_UTC FROM users ORDER BY id`
	case "invites":
		query = `SELECT id AS ID,COALESCE(name,'') AS NAME,COALESCE(target_user,'') AS USER_ID,datetime(expires_at/1000,'unixepoch') AS EXPIRES_UTC
			FROM invites WHERE used_at IS NULL AND revoked_at IS NULL AND expires_at>? ORDER BY id`
		args = []any{time.Now().UnixMilli()}
	case "passkeys":
		query = `SELECT id AS ID,user_id AS USER_ID,COALESCE(label,'-') AS LABEL,backup_eligible AS BE,backup_state AS BS,sign_count AS SIGN_COUNT,
			COALESCE(datetime(last_used_at/1000,'unixepoch'),'-') AS LAST_USED_UTC FROM credentials WHERE (?=0 OR user_id=?) ORDER BY id`
		args = []any{userID, userID}
	default:
		return fmt.Errorf("unknown list %q", kind)
	}
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	if _, err = fmt.Fprintln(w, strings.Join(cols, "\t")); err != nil {
		return err
	}
	values := make([]string, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if _, err = fmt.Fprintln(w, strings.Join(values, "\t")); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return w.Flush()
}
