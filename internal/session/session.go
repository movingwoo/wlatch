package session

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"wlatch/internal/audit"
	"wlatch/internal/store"
)

var ErrChanged = errors.New("account or credential changed")
var ErrCounter = errors.New("device-bound sign count anomaly")

const tokenPrefix = "wl2."

type Assertion struct {
	UserID, KeyID               int64
	Counter                     uint32
	BackupEligible, BackupState bool
	Host, IP, UserAgent         string
}

// Issue receives only verified assertion data. The counter compared here is the
// signed value on the wire, before the WebAuthn library clamps it to the maximum.
func Issue(ctx context.Context, db *store.DB, a Assertion, lifetime time.Duration) (string, time.Time, error) {
	token := tokenPrefix + store.Token()
	var expires time.Time
	err := store.Write(ctx, db, func(tx *sql.Tx) error {
		now := time.Now()
		var stored uint32
		var be bool
		err := tx.QueryRowContext(ctx, `SELECT c.sign_count,c.backup_eligible FROM credentials c JOIN users u ON u.id=c.user_id
			WHERE c.id=? AND u.id=? AND u.disabled=0`, a.KeyID, a.UserID).Scan(&stored, &be)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrChanged
		}
		if err != nil {
			return err
		}
		if be != a.BackupEligible {
			return ErrChanged
		}
		if a.Counter <= stored && (stored != 0 || a.Counter != 0) {
			audit.Log(ctx).Warn("signcount.anomaly", "user_id", a.UserID, "credential_id", a.KeyID, "stored", stored, "received", a.Counter)
			if !be {
				return ErrCounter
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE credentials SET last_used_at=?,sign_count=?,backup_state=? WHERE id=?",
			now.UnixMilli(), max(stored, a.Counter), a.BackupState, a.KeyID); err != nil {
			return err
		}
		expires = now.Add(lifetime)
		_, err = tx.ExecContext(ctx, `INSERT INTO sessions(id_hash,user_id,host,created_at,last_seen_at,expires_at,ip,user_agent)
			VALUES(?,?,?,?,?,?,?,?)`, store.Hash(token), a.UserID, a.Host, now.UnixMilli(), now.UnixMilli(), expires.UnixMilli(), a.IP, a.UserAgent)
		return err
	})
	if err != nil {
		return "", time.Time{}, err
	}
	audit.Log(ctx).Info("login.success", "user_id", a.UserID, "credential_id", a.KeyID)
	return token, expires, nil
}

// Verify returns user ID zero for an invalid session. Every decision reads SQLite.
func Verify(ctx context.Context, db *store.DB, token, host string, idle time.Duration) (int64, error) {
	return verifyAt(ctx, db, token, host, idle, time.Now())
}

func verifyAt(ctx context.Context, db *store.DB, token, host string, idle time.Duration, now time.Time) (int64, error) {
	if err := db.CheckFile(); err != nil {
		return 0, err
	}
	hash := store.Hash(token)
	var userID, seen int64
	var issuer string
	err := db.QueryRowContext(ctx, `SELECT s.user_id,s.host,s.last_seen_at FROM sessions s JOIN users u ON u.id=s.user_id
		WHERE s.id_hash=? AND u.disabled=0 AND s.expires_at>? AND s.last_seen_at>?`,
		hash, now.UnixMilli(), now.Add(-idle).UnixMilli()).Scan(&userID, &issuer, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if !strings.HasPrefix(token, tokenPrefix) {
		return 0, nil
	}
	if host == "" || issuer != host {
		audit.Log(ctx).Warn("session.host_mismatch", "user_id", userID, "issued_host", issuer, "request_host", host)
		return 0, nil
	}
	if seen <= now.Add(-min(5*time.Minute, idle/2)).UnixMilli() {
		_, err = db.ExecContext(ctx, `UPDATE sessions SET last_seen_at=? WHERE id_hash=? AND last_seen_at=?`, now.UnixMilli(), hash, seen)
		if err != nil {
			return 0, err
		}
	}
	return userID, nil
}

// The former __Host-session name can also belong to the protected application.
// Only tokens known to this database are withheld from the backend.
func KnownLegacyToken(ctx context.Context, db *store.DB, value string) (bool, error) {
	if len(value) != 43 { // base64url encoding of the original 32 random bytes
		return false, nil
	}
	var known bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sessions WHERE id_hash=?)", store.Hash(value)).Scan(&known)
	return known, err
}

func Logout(ctx context.Context, db *store.DB, token, host string) error {
	res, err := db.ExecContext(ctx, "DELETE FROM sessions WHERE id_hash=? AND host=?", store.Hash(token), host)
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			audit.Log(ctx).Info("session.revoked", "scope", "logout")
		}
	}
	return err
}

// A zero userID selects all sessions. The CLI requires an explicit scope.
func Revoke(ctx context.Context, db *store.DB, userID int64) error {
	_, err := db.ExecContext(ctx, "DELETE FROM sessions WHERE ?=0 OR user_id=?", userID, userID)
	if err == nil {
		logRevoke(ctx, userID)
	}
	return err
}

func logRevoke(ctx context.Context, userID int64) {
	if userID == 0 {
		audit.Log(ctx).Info("session.revoked", "scope", "all")
		return
	}
	audit.Log(ctx).Info("session.revoked", "scope", "user", "user_id", userID)
}

func SetDisabled(ctx context.Context, db *store.DB, userID int64, disabled bool) error {
	err := store.Write(ctx, db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE users SET disabled=? WHERE id=?", disabled, userID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return sql.ErrNoRows
		}
		if disabled {
			_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", userID)
		}
		return err
	})
	if err == nil {
		if disabled {
			audit.RecoveryLog(ctx).Info("user.disabled", "user_id", userID)
			logRevoke(ctx, userID)
		} else {
			audit.Log(ctx).Info("user.enabled", "user_id", userID)
		}
	}
	return err
}

func DeleteKey(ctx context.Context, db *store.DB, keyID int64) error {
	var userID int64
	var be, bs bool
	err := store.Write(ctx, db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "DELETE FROM credentials WHERE id=? RETURNING user_id,backup_eligible,backup_state", keyID).Scan(&userID, &be, &bs)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", userID)
		return err
	})
	if err == nil {
		audit.RecoveryLog(ctx).Info("credential.deleted", "user_id", userID, "credential_id", keyID, "be", be, "bs", bs)
		logRevoke(ctx, userID)
	}
	return err
}
