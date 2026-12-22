package media

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// VaultLocked reports whether userID is currently locked out of vault-PIN
// verified operations (un-vault, PIN verify) and, if so, the remaining time.
func (s *Service) VaultLocked(ctx context.Context, userID string) (bool, time.Duration) {
	return s.pinLock.Locked(userID)
}

// VaultUnlockAllowed reports whether userID may move media out of the vault.
// If no vault PIN is configured the operation is allowed; otherwise the PIN
// must match. Failed attempts share the lockout counter with the PIN verify
// endpoint.
func (s *Service) VaultUnlockAllowed(ctx context.Context, userID, pin string) (bool, error) {
	if s.globalDB == nil {
		return false, errors.New("global db not configured")
	}
	hasPin, ok, err := s.pinLock.Verify(userID, pin)
	if err != nil {
		return false, fmt.Errorf("verify vault pin: %w", err)
	}
	if !hasPin {
		return true, nil
	}
	if !ok {
		s.pinLock.RecordFailure(userID)
		return false, nil
	}
	s.pinLock.Reset(userID)
	return true, nil
}

// vaultHashCacheTTL bounds how stale an IsVaultHash answer can be. Mutations
// that add/remove/rename vault items invalidate the cache explicitly, so this
// TTL is only a backstop for multi-instance deployments.
const vaultHashCacheTTL = 30 * time.Second

type vaultHashCacheEntry struct {
	isVault   bool
	expiresAt time.Time
}

func (s *Service) invalidateVaultCache(userID string) {
	if userID == "" {
		return
	}
	prefix := userID + "\x00"
	s.vaultMu.Lock()
	for k := range s.vaultCache {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			delete(s.vaultCache, k)
		}
	}
	s.vaultMu.Unlock()
}

// IsVaultHash reports whether the given content hash belongs to a vault item
// for this user. An unknown hash (not our media, e.g. a profile image) is not
// vault business and returns (false, nil). The unique index on (user_id, hash)
// keeps the lookup indexed; results are cached briefly because locked-vault
// file/thumbnail requests would otherwise hit the DB on every request.
func (s *Service) IsVaultHash(ctx context.Context, userID, hash string) (bool, error) {
	key := userID + "\x00" + hash
	now := time.Now()
	s.vaultMu.Lock()
	if entry, ok := s.vaultCache[key]; ok && now.Before(entry.expiresAt) {
		s.vaultMu.Unlock()
		return entry.isVault, nil
	}
	s.vaultMu.Unlock()

	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	var isVault bool
	err = tdb.QueryRow(ctx,
		"SELECT is_vault FROM media WHERE user_id = $1 AND hash = $2",
		userID, hash,
	).Scan(&isVault)
	if err == sql.ErrNoRows {
		isVault = false
	} else if err != nil {
		return false, fmt.Errorf("query is_vault: %w", err)
	}

	s.vaultMu.Lock()
	if s.vaultCache == nil {
		s.vaultCache = make(map[string]vaultHashCacheEntry)
	}
	const maxVaultCacheEntries = 8192
	if len(s.vaultCache) >= maxVaultCacheEntries {
		// Simple bounded fallback: drop expired entries, else clear all.
		for k, e := range s.vaultCache {
			if !now.Before(e.expiresAt) {
				delete(s.vaultCache, k)
			}
		}
		if len(s.vaultCache) >= maxVaultCacheEntries {
			s.vaultCache = make(map[string]vaultHashCacheEntry)
		}
	}
	s.vaultCache[key] = vaultHashCacheEntry{isVault: isVault, expiresAt: now.Add(vaultHashCacheTTL)}
	s.vaultMu.Unlock()
	return isVault, nil
}
