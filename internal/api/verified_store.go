package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The writes that rest on a password check, for both stores. Verifying a
// password takes tens of milliseconds, and a change or reset of it can complete
// meanwhile. Each of these therefore takes the hash the check was made against
// and answers ErrPasswordChanged when the account no longer carries it.

// lockVerifiedPassword answers ErrPasswordChanged unless the account still
// carries the hash its password was checked against, and keeps it that way until
// tx ends.
//
// The lock has to be FOR SHARE. The foreign key check behind the insert that
// follows takes only FOR KEY SHARE, which a password UPDATE does not wait for,
// so the insert could commit after the revocation had looked for rows to delete.
func lockVerifiedPassword(ctx context.Context, tx pgx.Tx, userID int64, verifiedHash string) error {
	var one int
	// $1 id, $2 the verified hash — two placeholders, two args.
	err := tx.QueryRow(ctx,
		`SELECT 1 FROM users WHERE id = $1 AND password_hash = $2 FOR SHARE`, userID, verifiedHash).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPasswordChanged
	}
	return mapErr(err)
}

// CreateVerifiedSession implements Store.
func (s *PgStore) CreateVerifiedSession(ctx context.Context, sess Session, verifiedHash string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	if err := lockVerifiedPassword(ctx, tx, sess.UserID, verifiedHash); err != nil {
		return err
	}
	// The insert is CreateSession's: seven placeholders, seven args.
	if _, err := tx.Exec(ctx, `
		INSERT INTO sessions (id, user_id, created_at, expires_at, last_seen_at, ip, user_agent)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		sess.ID, sess.UserID, sess.CreatedAt, sess.ExpiresAt, sess.LastSeenAt, ipPtr(sess.IP), sess.UserAgent); err != nil {
		return mapErr(err)
	}
	return mapErr(tx.Commit(ctx))
}

// CreateVerifiedAPIKey implements Store.
func (s *PgStore) CreateVerifiedAPIKey(ctx context.Context, k APIKey, verifiedHash string) (APIKey, error) {
	scopes, _ := json.Marshal(k.Scopes)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return APIKey{}, mapErr(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	if err := lockVerifiedPassword(ctx, tx, k.UserID, verifiedHash); err != nil {
		return APIKey{}, err
	}
	// $1 user_id, $2 name, $3 prefix, $4 key_hash, $5 scopes, $6 expires_at — six
	// placeholders, six args.
	if err := tx.QueryRow(ctx, `
		INSERT INTO api_keys (user_id, name, prefix, key_hash, scopes, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at`,
		k.UserID, k.Name, k.Prefix, k.KeyHash, scopes, k.ExpiresAt).
		Scan(&k.ID, &k.CreatedAt); err != nil {
		return APIKey{}, mapErr(err)
	}
	if err := mapErr(tx.Commit(ctx)); err != nil {
		return APIKey{}, err
	}
	return k, nil
}

// ChangeVerifiedPassword implements Store. The writes share one transaction so
// there is no state in which the password has moved but what the old one could
// still reach has not.
func (s *PgStore) ChangeVerifiedPassword(ctx context.Context, id int64, verifiedHash, hash, keepSessionID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit

	// The comparison sits in the UPDATE, so it is made again on the current row
	// when a concurrent password write held the lock first.
	// $1 id, $2 hash, $3 the verified hash — three placeholders, three args.
	ct, err := tx.Exec(ctx, `
		UPDATE users SET password_hash = $2, updated_at = now()
		WHERE id = $1 AND password_hash = $3`, id, hash, verifiedHash)
	if err != nil {
		return mapErr(err)
	}
	if ct.RowsAffected() == 0 {
		return ErrPasswordChanged
	}
	// $1 user_id, $2 the session to keep. An empty keepSessionID matches no row,
	// so every session goes.
	if _, err := tx.Exec(ctx,
		`DELETE FROM sessions WHERE user_id = $1 AND id <> $2`, id, keepSessionID); err != nil {
		return mapErr(err)
	}
	// API keys go too: a key outlives every session by design and its owner
	// cannot see it, so one minted from a borrowed session would keep full access
	// after the owner was told their other sessions are gone.
	if _, err := tx.Exec(ctx, `DELETE FROM api_keys WHERE user_id = $1`, id); err != nil {
		return mapErr(err)
	}
	// $1 user_id. now() as in ConsumePasswordReset: wall-clock invalidation.
	if _, err := tx.Exec(ctx,
		`UPDATE password_resets SET used_at = now() WHERE user_id = $1 AND used_at IS NULL`, id); err != nil {
		return mapErr(err)
	}
	return mapErr(tx.Commit(ctx))
}

// ChangeVerifiedEmail implements Store.
func (s *PgStore) ChangeVerifiedEmail(ctx context.Context, id int64, verifiedHash, email string) (User, error) {
	// $1 id, $2 the verified hash, $3 email — three placeholders, three args.
	u, err := scanUser(s.pool.QueryRow(ctx, `
		UPDATE users SET email = $3, updated_at = now()
		WHERE id = $1 AND password_hash = $2
		RETURNING `+userCols, id, verifiedHash, email))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrPasswordChanged
	}
	return u, mapErr(err)
}

// The MemStore half. The comparison and the write share the mutex, this store's
// equivalent of the row lock.

// verifiedUserLocked returns the account while it still carries verifiedHash.
func (m *MemStore) verifiedUserLocked(id int64, verifiedHash string) (*Credentials, error) {
	c, ok := m.users[id]
	if !ok || c.PasswordHash != verifiedHash {
		return nil, ErrPasswordChanged
	}
	return c, nil
}

// CreateVerifiedSession implements Store.
func (m *MemStore) CreateVerifiedSession(_ context.Context, s Session, verifiedHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.verifiedUserLocked(s.UserID, verifiedHash); err != nil {
		return err
	}
	m.sessions[s.ID] = s
	return nil
}

// CreateVerifiedAPIKey implements Store.
func (m *MemStore) CreateVerifiedAPIKey(_ context.Context, k APIKey, verifiedHash string) (APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.verifiedUserLocked(k.UserID, verifiedHash); err != nil {
		return APIKey{}, err
	}
	k.ID = m.nextID()
	k.CreatedAt = m.now()
	m.apiKeys[k.ID] = k
	return k, nil
}

// ChangeVerifiedPassword implements Store.
func (m *MemStore) ChangeVerifiedPassword(_ context.Context, id int64, verifiedHash, hash, keepSessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, err := m.verifiedUserLocked(id, verifiedHash)
	if err != nil {
		return err
	}
	c.PasswordHash = hash
	c.UpdatedAt = m.now()
	for sid, sess := range m.sessions {
		if sess.UserID == id && sid != keepSessionID {
			delete(m.sessions, sid)
		}
	}
	for kid, k := range m.apiKeys {
		if k.UserID == id {
			delete(m.apiKeys, kid)
		}
	}
	m.invalidateResetsLocked(id)
	return nil
}

// ChangeVerifiedEmail implements Store.
func (m *MemStore) ChangeVerifiedEmail(_ context.Context, id int64, verifiedHash, email string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, err := m.verifiedUserLocked(id, verifiedHash)
	if err != nil {
		return User{}, err
	}
	for oid, other := range m.users {
		if oid != id && strings.EqualFold(other.Email, email) {
			return User{}, ErrConflict
		}
	}
	c.Email = email
	c.UpdatedAt = m.now()
	return c.User, nil
}
