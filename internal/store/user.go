package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

var ErrDisabled = errors.New("user disabled")
var ErrDuplicate = errors.New("credential already registered")

type User struct {
	ID     int64
	Handle []byte
	Name   string
	Keys   webauthn.Credentials
}

func (u User) WebAuthnID() []byte                         { return u.Handle }
func (u User) WebAuthnName() string                       { return u.Name }
func (u User) WebAuthnDisplayName() string                { return u.Name }
func (u User) WebAuthnCredentials() []webauthn.Credential { return u.Keys }

func ActiveUser(ctx context.Context, q Querier, id int64) (User, error) {
	var u User
	var disabled bool
	err := q.QueryRowContext(ctx, "SELECT id, handle, name, disabled FROM users WHERE id=?", id).
		Scan(&u.ID, &u.Handle, &u.Name, &disabled)
	if err == nil && disabled {
		err = ErrDisabled
	}
	return u, err
}

func Exclusions(ctx context.Context, db *DB, id int64) (webauthn.Credentials, error) {
	rows, err := db.QueryContext(ctx, "SELECT credential_id, COALESCE(transports, '[]') FROM credentials WHERE user_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys webauthn.Credentials
	for rows.Next() {
		var key webauthn.Credential
		var transports []byte
		if err := rows.Scan(&key.ID, &transports); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(transports, &key.Transport); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

// LookupOwner binds both identifiers from a discoverable assertion to the same account.
func LookupOwner(ctx context.Context, db *DB, rawID, handle []byte) (u User, keyID int64, err error) {
	var cred webauthn.Credential
	var disabled, be, bs bool
	err = db.QueryRowContext(ctx, `SELECT u.id,u.handle,u.name,u.disabled,
		c.id,c.credential_id,c.public_key,c.sign_count,c.aaguid,c.backup_eligible,c.backup_state
		FROM credentials c JOIN users u ON u.id=c.user_id WHERE c.credential_id=? AND u.handle=?`, rawID, handle).
		Scan(&u.ID, &u.Handle, &u.Name, &disabled, &keyID, &cred.ID, &cred.PublicKey, &cred.Authenticator.SignCount, &cred.Authenticator.AAGUID, &be, &bs)
	if err != nil {
		return
	}
	if disabled {
		return u, keyID, ErrDisabled
	}
	// All registrations require UP and UV. BE is immutable, BS is refreshed at login.
	flags := protocol.FlagUserPresent | protocol.FlagUserVerified
	if be {
		flags |= protocol.FlagBackupEligible
	}
	if bs {
		flags |= protocol.FlagBackupState
	}
	cred.Flags = webauthn.NewCredentialFlags(flags)
	u.Keys = webauthn.Credentials{cred}
	return
}

func InsertCredential(ctx context.Context, tx *sql.Tx, userID int64, c *webauthn.Credential, now int64) (int64, error) {
	transports, err := json.Marshal(c.Transport)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO credentials(user_id,credential_id,public_key,sign_count,transports,backup_eligible,backup_state,aaguid,created_at)
		VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(credential_id) DO NOTHING RETURNING id`,
		userID, c.ID, c.PublicKey, c.Authenticator.SignCount, string(transports), c.Flags.BackupEligible, c.Flags.BackupState, c.Authenticator.AAGUID, now).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrDuplicate
	}
	return id, err
}
