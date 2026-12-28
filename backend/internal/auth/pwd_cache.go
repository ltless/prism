package auth

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// cachedPwdChangedAt returns the user's password_changed_at, serving from a
// short-lived in-memory cache to avoid a DB round trip per request.
func (s *Service) cachedPwdChangedAt(userID string) (time.Time, error) {
	now := time.Now()
	s.pwdMu.Lock()
	if entry, ok := s.pwdCache[userID]; ok && now.Before(entry.expiresAt) {
		s.pwdMu.Unlock()
		return entry.changedAt, nil
	}
	s.pwdMu.Unlock()

	var changedAt time.Time
	err := s.db.QueryRow(
		"SELECT password_changed_at FROM users WHERE id = $1", userID,
	).Scan(&changedAt)
	if err == sql.ErrNoRows {
		return time.Time{}, fmt.Errorf("user not found")
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("query pwd_changed_at: %w", err)
	}

	s.pwdMu.Lock()
	if s.pwdCache == nil {
		s.pwdCache = make(map[string]pwdChangedCacheEntry)
	}
	ttl := s.pwdCacheTTL
	if ttl <= 0 {
		ttl = defaultPwdChangedCacheTTL
	}
	s.pwdCache[userID] = pwdChangedCacheEntry{changedAt: changedAt, expiresAt: now.Add(ttl)}
	s.pwdMu.Unlock()
	return changedAt, nil
}

func (s *Service) storePwdChangedAt(userID string, changedAt time.Time) {
	s.pwdMu.Lock()
	defer s.pwdMu.Unlock()
	if s.pwdCache == nil {
		s.pwdCache = make(map[string]pwdChangedCacheEntry)
	}
	ttl := s.pwdCacheTTL
	if ttl <= 0 {
		ttl = defaultPwdChangedCacheTTL
	}
	s.pwdCache[userID] = pwdChangedCacheEntry{changedAt: changedAt, expiresAt: time.Now().Add(ttl)}
}

// SetClaimsValidator wires the JWT revocation check into the manager:
// a token is rejected when it was issued before the user's last password
// change. PwdChangedAt == 0 means a token from before this feature existed —
// accept it; it expires naturally and any new password change revokes it.
func (s *Service) SetClaimsValidator() {
	s.jwt.SetClaimsValidator(func(claims *Claims) error {
		if claims.PwdChangedAt == 0 {
			return nil
		}
		changedAt, err := s.cachedPwdChangedAt(claims.UserID)
		if err != nil {
			return err
		}
		if claims.PwdChangedAt < changedAt.Unix() {
			return fmt.Errorf("password changed after token issue")
		}
		return nil
	})
}

func isUniqueConstraintErr(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505" // unique_violation
	}
	return false
}
