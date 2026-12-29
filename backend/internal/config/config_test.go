package config

import "testing"

func setRequiredConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("DATABASE_URL", "postgresql://prism:pw@localhost:5432/prism")
	t.Setenv("ENCRYPTION_MASTER_KEY", "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
}

func TestLoad_RegisterRateLimitDefault(t *testing.T) {
	setRequiredConfigEnv(t)
	t.Setenv("REGISTER_RATE_LIMIT", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RegisterRateLimit != 5 {
		t.Fatalf("RegisterRateLimit = %d, want 5", cfg.RegisterRateLimit)
	}
}

func TestLoad_RegisterRateLimitOverride(t *testing.T) {
	setRequiredConfigEnv(t)
	t.Setenv("REGISTER_RATE_LIMIT", "12")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RegisterRateLimit != 12 {
		t.Fatalf("RegisterRateLimit = %d, want 12", cfg.RegisterRateLimit)
	}
}

func TestLoad_RegisterRateLimitInvalidFallsBack(t *testing.T) {
	for _, raw := range []string{"0", "-1", "abc"} {
		t.Run(raw, func(t *testing.T) {
			setRequiredConfigEnv(t)
			t.Setenv("REGISTER_RATE_LIMIT", raw)

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.RegisterRateLimit != 5 {
				t.Fatalf("RegisterRateLimit(%q) = %d, want default 5", raw, cfg.RegisterRateLimit)
			}
		})
	}
}
