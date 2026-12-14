package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type memSettingsStore struct {
	data map[string]string
}

func newMemSettingsStore() *memSettingsStore {
	return &memSettingsStore{data: make(map[string]string)}
}

func (m *memSettingsStore) GetSetting(_ context.Context, key string) (string, bool, error) {
	v, ok := m.data[key]
	return v, ok, nil
}

func (m *memSettingsStore) SetSetting(_ context.Context, key, value string) error {
	m.data[key] = value
	return nil
}

func TestPasswordAndTokenHelpers(t *testing.T) {
	hash, err := HashPassword("super-secret-password")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil {
		t.Fatalf("bcrypt.Cost failed: %v", err)
	}
	if cost != 12 {
		t.Fatalf("expected bcrypt cost 12, got %d", cost)
	}
	if !VerifyPassword(hash, "super-secret-password") {
		t.Fatal("VerifyPassword should return true for matching password")
	}
	if VerifyPassword(hash, "wrong-password") {
		t.Fatal("VerifyPassword should return false for wrong password")
	}

	hexA, err := GenerateRandomHex(32)
	if err != nil {
		t.Fatalf("GenerateRandomHex failed: %v", err)
	}
	if len(hexA) != 64 {
		t.Fatalf("expected 64 hex chars, got %d", len(hexA))
	}
	hexB, err := GenerateRandomHex(32)
	if err != nil {
		t.Fatalf("GenerateRandomHex failed: %v", err)
	}
	if hexA == hexB {
		t.Fatal("GenerateRandomHex produced identical values")
	}

	sum1 := HashToken("abc123")
	sum2 := HashToken("abc123")
	if sum1 != sum2 {
		t.Fatal("HashToken must be deterministic")
	}
	if len(sum1) != 64 || sum1 != strings.ToLower(sum1) {
		t.Fatalf("expected 64-char lowercase hex SHA-256, got %q", sum1)
	}
	if HashToken("abc124") == sum1 {
		t.Fatal("HashToken collision on distinct inputs")
	}
}

func TestSessionSignAndVerify(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	now := time.Unix(1765704000, 0)
	ttl := 24 * time.Hour

	cookieVal := SignSession(secret, now, ttl)
	if !VerifySession(secret, cookieVal, now) {
		t.Fatal("VerifySession should accept freshly signed session")
	}
	if !VerifySession(secret, cookieVal, now.Add(23*time.Hour)) {
		t.Fatal("VerifySession should accept session before expiry")
	}
	if VerifySession(secret, cookieVal, now.Add(25*time.Hour)) {
		t.Fatal("VerifySession should reject expired session")
	}

	// Tampered signature
	tampered := cookieVal[:len(cookieVal)-1] + "0"
	if tampered == cookieVal {
		tampered = cookieVal[:len(cookieVal)-1] + "1"
	}
	if VerifySession(secret, tampered, now) {
		t.Fatal("VerifySession should reject tampered signature")
	}

	// Wrong secret
	if VerifySession([]byte("wrong-secret-0123456789abcdef0123"), cookieVal, now) {
		t.Fatal("VerifySession should reject wrong secret")
	}

	// Malformed cookie
	if VerifySession(secret, "not-a-valid-cookie", now) {
		t.Fatal("VerifySession should reject malformed cookie")
	}
}

func TestEnsureBootstrapAuth(t *testing.T) {
	ctx := context.Background()

	// Case 1: envPassword provided
	st1 := newMemSettingsStore()
	gen1, sec1, err := EnsureBootstrapAuth(ctx, st1, "my-env-password-123")
	if err != nil {
		t.Fatalf("EnsureBootstrapAuth failed: %v", err)
	}
	if gen1 != "" {
		t.Fatalf("expected empty generatedPassword when envPassword is set, got %q", gen1)
	}
	if len(sec1) != 32 {
		t.Fatalf("expected 32-byte session secret, got %d", len(sec1))
	}
	hash1, ok, _ := st1.GetSetting(ctx, "admin_password_hash")
	if !ok || !VerifyPassword(hash1, "my-env-password-123") {
		t.Fatal("stored hash does not verify envPassword")
	}

	// Case 2: envPassword empty -> generates 20-char password, reuses on subsequent boot
	st2 := newMemSettingsStore()
	gen2, sec2, err := EnsureBootstrapAuth(ctx, st2, "")
	if err != nil {
		t.Fatalf("EnsureBootstrapAuth failed: %v", err)
	}
	if len(gen2) != 20 {
		t.Fatalf("expected 20-char generated password, got %d (%q)", len(gen2), gen2)
	}
	if len(sec2) != 32 {
		t.Fatalf("expected 32-byte session secret, got %d", len(sec2))
	}
	hash2, ok, _ := st2.GetSetting(ctx, "admin_password_hash")
	if !ok || !VerifyPassword(hash2, gen2) {
		t.Fatal("stored hash does not verify generated password")
	}

	// Subsequent boot should reuse existing hash and secret without regenerating
	gen3, sec3, err := EnsureBootstrapAuth(ctx, st2, "different-env-ignored")
	if err != nil {
		t.Fatalf("EnsureBootstrapAuth second boot failed: %v", err)
	}
	if gen3 != "" {
		t.Fatalf("expected empty generatedPassword on subsequent boot, got %q", gen3)
	}
	if string(sec3) != string(sec2) {
		t.Fatal("session secret changed across boots")
	}
	hash3, _, _ := st2.GetSetting(ctx, "admin_password_hash")
	if hash3 != hash2 {
		t.Fatal("admin_password_hash should not be overwritten on subsequent boot")
	}
}

func TestLoginLimiter_LockoutAndReset(t *testing.T) {
	limiter := NewLoginLimiter(5, 15*time.Minute)
	ip := "203.0.113.10"
	t0 := time.Unix(1765704000, 0)

	for i := 0; i < 5; i++ {
		allowed, retryAfter := limiter.Allow(ip, t0.Add(time.Duration(i)*time.Second))
		if !allowed || retryAfter != 0 {
			t.Fatalf("attempt %d should be allowed, got allowed=%v retryAfter=%v", i+1, allowed, retryAfter)
		}
		limiter.RecordFailure(ip, t0.Add(time.Duration(i)*time.Second))
	}

	// 6th attempt within 15m must be locked
	allowed, retryAfter := limiter.Allow(ip, t0.Add(1*time.Minute))
	if allowed {
		t.Fatal("6th attempt should be blocked")
	}
	if retryAfter <= 0 {
		t.Fatalf("expected positive retryAfter, got %v", retryAfter)
	}

	// Different IP is unaffected
	if ok, _ := limiter.Allow("198.51.100.2", t0.Add(1*time.Minute)); !ok {
		t.Fatal("distinct IP should not be blocked")
	}

	// After 15m window passes, allowed again
	allowed, retryAfter = limiter.Allow(ip, t0.Add(15*time.Minute+time.Second))
	if !allowed || retryAfter != 0 {
		t.Fatalf("expected allowed after window expires, got allowed=%v retryAfter=%v", allowed, retryAfter)
	}

	// Reset clears failures immediately
	for i := 0; i < 5; i++ {
		limiter.RecordFailure(ip, t0.Add(20*time.Minute))
	}
	if ok, _ := limiter.Allow(ip, t0.Add(21*time.Minute)); ok {
		t.Fatal("expected blocked before Reset")
	}
	limiter.Reset(ip)
	if ok, retry := limiter.Allow(ip, t0.Add(21*time.Minute)); !ok || retry != 0 {
		t.Fatalf("expected allowed after Reset, got ok=%v retry=%v", ok, retry)
	}
}

func TestExtractClientIP_TrustProxy(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req.RemoteAddr = "198.51.100.42:54321"
	req.Header.Set("CF-Connecting-IP", "203.0.113.99")
	req.Header.Set("X-Forwarded-For", "203.0.113.88, 10.0.0.1")

	// Review Focus #1: when trustProxy=false, MUST ignore spoofed headers
	gotUntrusted := ExtractClientIP(req, false)
	if gotUntrusted != "198.51.100.42" {
		t.Fatalf("trustProxy=false: expected 198.51.100.42, got %q", gotUntrusted)
	}

	// When trustProxy=true, honor CF-Connecting-IP
	gotTrustedCF := ExtractClientIP(req, true)
	if gotTrustedCF != "203.0.113.99" {
		t.Fatalf("trustProxy=true with CF-Connecting-IP: expected 203.0.113.99, got %q", gotTrustedCF)
	}

	// When trustProxy=true without CF-Connecting-IP, fall back to X-Forwarded-For
	req2 := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req2.RemoteAddr = "127.0.0.1:12345"
	req2.Header.Set("X-Forwarded-For", "203.0.113.77, 10.0.0.2")
	gotTrustedXFF := ExtractClientIP(req2, true)
	if gotTrustedXFF != "203.0.113.77" {
		t.Fatalf("trustProxy=true with X-Forwarded-For: expected 203.0.113.77, got %q", gotTrustedXFF)
	}
}
