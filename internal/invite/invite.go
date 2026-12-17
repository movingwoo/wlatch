package invite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/go-webauthn/webauthn/webauthn"

	"wlatch/internal/audit"
	"wlatch/internal/store"
)

type Invalid string

func (e Invalid) Error() string { return string(e) }

type Grant struct {
	ID   int64
	User store.User
}

func Create(ctx context.Context, db *store.DB, name string, target int64, ttl time.Duration, first bool) (string, error) {
	name = strings.TrimSpace(name)
	if (name == "") == (target == 0) || target < 0 || strings.ContainsFunc(name, unicode.IsControl) || ttl < time.Second {
		return "", errors.New("supply a name or a positive user ID and a TTL of at least 1s")
	}
	token := store.Token()
	var id int64
	var revoked []int64
	err := store.Write(ctx, db, func(tx *sql.Tx) error {
		now := time.Now()
		if first {
			var exists bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users)").Scan(&exists); err != nil {
				return err
			}
			if exists {
				return errors.New("init requires an empty user database")
			}
			var err error
			if revoked, err = revoke(ctx, tx, 0, now); err != nil {
				return err
			}
		}
		if target != 0 {
			if _, err := store.ActiveUser(ctx, tx, target); err != nil {
				return err
			}
		}
		return tx.QueryRowContext(ctx, `INSERT INTO invites(token_hash,name,target_user,created_at,expires_at)
			VALUES(?,NULLIF(?,''),NULLIF(?,0),?,?) RETURNING id`, store.Hash(token), name, target, now.UnixMilli(), now.Add(ttl).UnixMilli()).Scan(&id)
	})
	if err != nil {
		return "", err
	}
	logRevoked(ctx, revoked)
	audit.Log(ctx).Info("invite.created", "invite_id", id)
	return token, nil
}

// Lookup returns a pending user handle. A new user becomes durable only at finish.
func Lookup(ctx context.Context, db *store.DB, token string) (Grant, error) {
	var g Grant
	var target, used, revoked sql.NullInt64
	var expires int64
	err := db.QueryRowContext(ctx, `SELECT id,COALESCE(name,''),target_user,used_at,revoked_at,expires_at FROM invites WHERE token_hash=?`, store.Hash(token)).
		Scan(&g.ID, &g.User.Name, &target, &used, &revoked, &expires)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return g, Invalid("unknown")
	case err != nil:
		return g, err
	case used.Valid:
		return g, Invalid("used")
	case revoked.Valid:
		return g, Invalid("revoked")
	case expires <= time.Now().UnixMilli():
		return g, Invalid("expired")
	}
	if !target.Valid {
		g.User.Handle = store.RandomBytes()
		return g, nil
	}
	g.User, err = store.ActiveUser(ctx, db, target.Int64)
	if err != nil {
		return g, err
	}
	g.User.Keys, err = store.Exclusions(ctx, db, target.Int64)
	return g, err
}

func Complete(ctx context.Context, db *store.DB, g Grant, cred *webauthn.Credential) error {
	userID := g.User.ID
	var keyID int64
	err := store.Write(ctx, db, func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		res, err := tx.ExecContext(ctx, `UPDATE invites SET used_at=? WHERE id=? AND used_at IS NULL AND revoked_at IS NULL AND expires_at>?`, now, g.ID, now)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			var used, revoked sql.NullInt64
			err = tx.QueryRowContext(ctx, "SELECT used_at,revoked_at FROM invites WHERE id=?", g.ID).Scan(&used, &revoked)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				return Invalid("expired")
			case err != nil:
				return err
			case used.Valid:
				return Invalid("concurrent_use")
			case revoked.Valid:
				return Invalid("revoked")
			default:
				return Invalid("expired")
			}
		}
		if userID == 0 {
			err = tx.QueryRowContext(ctx, "INSERT INTO users(handle,name,created_at) VALUES(?,?,?) RETURNING id", g.User.Handle, g.User.Name, now).Scan(&userID)
		} else {
			_, err = store.ActiveUser(ctx, tx, userID)
		}
		if err != nil {
			return err
		}
		keyID, err = store.InsertCredential(ctx, tx, userID, cred, now)
		return err
	})
	if err == nil {
		log := audit.Log(ctx)
		log.Info("invite.used", "invite_id", g.ID)
		log.Info("credential.registered", "user_id", userID, "credential_id", keyID, "be", cred.Flags.BackupEligible, "bs", cred.Flags.BackupState)
	}
	return err
}

func revoke(ctx context.Context, tx *sql.Tx, id int64, now time.Time) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `UPDATE invites SET revoked_at=? WHERE used_at IS NULL AND revoked_at IS NULL AND (?=0 OR id=?) RETURNING id`, now.UnixMilli(), id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var got int64
		if err := rows.Scan(&got); err != nil {
			return nil, err
		}
		ids = append(ids, got)
	}
	return ids, rows.Err()
}

func logRevoked(ctx context.Context, ids []int64) {
	for _, id := range ids {
		audit.Log(ctx).Info("invite.revoked", "invite_id", id)
	}
}

// A zero ID selects all unused invitations.
func Revoke(ctx context.Context, db *store.DB, id int64) error {
	var ids []int64
	err := store.Write(ctx, db, func(tx *sql.Tx) error {
		var err error
		ids, err = revoke(ctx, tx, id, time.Now())
		if err == nil && id != 0 && len(ids) == 0 {
			return errors.New("unused invite not found")
		}
		return err
	})
	if err == nil {
		logRevoked(ctx, ids)
	}
	return err
}
