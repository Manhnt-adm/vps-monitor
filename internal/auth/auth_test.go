package auth

import (
	"context"
	"fmt"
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
	const epoch int64 = 1

	cookieVal := SignSession(secret, epoch, now, ttl)
	if parts := strings.Split(cookieVal, "."); len(parts) != 3 {
		t.Fatalf("expected <epoch>.<exp>.<sig> format, got %q", cookieVal)
	}
	if !VerifySession(secret, epoch, cookieVal, now) {
		t.Fatal("VerifySession should accept freshly signed session")
	}
	if !VerifySession(secret, epoch, cookieVal, now.Add(23*time.Hour)) {
		t.Fatal("VerifySession should accept session before expiry")
	}
	if VerifySession(secret, epoch, cookieVal, now.Add(25*time.Hour)) {
		t.Fatal("VerifySession should reject expired session")
	}

	// Tampered signature
	tampered := cookieVal[:len(cookieVal)-1] + "0"
	if tampered == cookieVal {
		tampered = cookieVal[:len(cookieVal)-1] + "1"
	}
	if VerifySession(secret, epoch, tampered, now) {
		t.Fatal("VerifySession should reject tampered signature")
	}

	// Wrong secret
	if VerifySession([]byte("wrong-secret-0123456789abcdef0123"), epoch, cookieVal, now) {
		t.Fatal("VerifySession should reject wrong secret")
	}

	// Malformed cookie
	if VerifySession(secret, epoch, "not-a-valid-cookie", now) {
		t.Fatal("VerifySession should reject malformed cookie")
	}
	if VerifySession(secret, 0, cookieVal, now) {
		t.Fatal("VerifySession should reject epoch < 1")
	}
}

func TestSessionEpochRevocation(t *testing.T) {
	ctx := context.Background()
	st := newMemSettingsStore()
	_, secret, epoch, err := EnsureBootstrapAuth(ctx, st, "initial-pass-123")
	if err != nil {
		t.Fatalf("EnsureBootstrapAuth failed: %v", err)
	}
	if epoch != 1 {
		t.Fatalf("expected initial epoch 1, got %d", epoch)
	}

	now := time.Unix(1765704000, 0)
	cookieVal := SignSession(secret, epoch, now, 24*time.Hour)
	if !VerifySession(secret, epoch, cookieVal, now) {
		t.Fatal("cookie should verify at epoch 1")
	}

	newEpoch, err := RevokeAllSessions(ctx, st)
	if err != nil {
		t.Fatalf("RevokeAllSessions failed: %v", err)
	}
	if newEpoch != 2 {
		t.Fatalf("expected new epoch 2, got %d", newEpoch)
	}

	if VerifySession(secret, newEpoch, cookieVal, now) {
		t.Fatal("cookie signed with epoch 1 MUST be rejected once epoch increments to 2")
	}

	// Newly signed cookie with epoch 2 succeeds
	cookieVal2 := SignSession(secret, newEpoch, now, 24*time.Hour)
	if !VerifySession(secret, newEpoch, cookieVal2, now) {
		t.Fatal("cookie signed with epoch 2 should verify")
	}

	// Subsequent boot preserves incremented epoch
	_, _, loadedEpoch, err := EnsureBootstrapAuth(ctx, st, "")
	if err != nil {
		t.Fatalf("EnsureBootstrapAuth reload failed: %v", err)
	}
	if loadedEpoch != 2 {
		t.Fatalf("expected persisted epoch 2 on reload, got %d", loadedEpoch)
	}
}

func TestChangeAdminPassword(t *testing.T) {
	ctx := context.Background()
	st := newMemSettingsStore()
	_, secret, epoch, err := EnsureBootstrapAuth(ctx, st, "old-password-123")
	if err != nil {
		t.Fatalf("EnsureBootstrapAuth failed: %v", err)
	}

	now := time.Unix(1765704000, 0)
	oldCookie := SignSession(secret, epoch, now, 24*time.Hour)

	// Reject wrong current password
	if _, err := ChangeAdminPassword(ctx, st, "wrong-password", "new-password-123"); err == nil {
		t.Fatal("expected error for wrong current password")
	}

	// Reject < 10 char new password
	if _, err := ChangeAdminPassword(ctx, st, "old-password-123", "short1234"); err == nil {
		t.Fatal("expected error for new password shorter than 10 characters")
	}

	// Succeed with valid password >= 10 chars
	newEpoch, err := ChangeAdminPassword(ctx, st, "old-password-123", "new-strong-password-456")
	if err != nil {
		t.Fatalf("ChangeAdminPassword failed: %v", err)
	}
	if newEpoch != epoch+1 {
		t.Fatalf("expected epoch %d, got %d", epoch+1, newEpoch)
	}

	// Verify old cookie is revoked
	if VerifySession(secret, newEpoch, oldCookie, now) {
		t.Fatal("old session cookie should be rejected after password change")
	}

	// Verify stored hash matches new password and rejects old password
	storedHash, ok, _ := st.GetSetting(ctx, settingAdminHash)
	if !ok || !VerifyPassword(storedHash, "new-strong-password-456") {
		t.Fatal("stored hash should verify new password")
	}
	if VerifyPassword(storedHash, "old-password-123") {
		t.Fatal("stored hash should reject old password")
	}
}

func TestEnsureBootstrapAuth(t *testing.T) {
	ctx := context.Background()

	// Case 1: envPassword provided
	st1 := newMemSettingsStore()
	gen1, sec1, epoch1, err := EnsureBootstrapAuth(ctx, st1, "my-env-password-123")
	if err != nil {
		t.Fatalf("EnsureBootstrapAuth failed: %v", err)
	}
	if gen1 != "" {
		t.Fatalf("expected empty generatedPassword when envPassword is set, got %q", gen1)
	}
	if len(sec1) != 32 {
		t.Fatalf("expected 32-byte session secret, got %d", len(sec1))
	}
	if epoch1 != 1 {
		t.Fatalf("expected initial sessionEpoch 1, got %d", epoch1)
	}
	hash1, ok, _ := st1.GetSetting(ctx, "admin_password_hash")
	if !ok || !VerifyPassword(hash1, "my-env-password-123") {
		t.Fatal("stored hash does not verify envPassword")
	}

	// Case 2: envPassword empty -> generates 20-char password, reuses on subsequent boot
	st2 := newMemSettingsStore()
	gen2, sec2, epoch2, err := EnsureBootstrapAuth(ctx, st2, "")
	if err != nil {
		t.Fatalf("EnsureBootstrapAuth failed: %v", err)
	}
	if len(gen2) != 20 {
		t.Fatalf("expected 20-char generated password, got %d (%q)", len(gen2), gen2)
	}
	if len(sec2) != 32 {
		t.Fatalf("expected 32-byte session secret, got %d", len(sec2))
	}
	if epoch2 != 1 {
		t.Fatalf("expected initial sessionEpoch 1, got %d", epoch2)
	}
	hash2, ok, _ := st2.GetSetting(ctx, "admin_password_hash")
	if !ok || !VerifyPassword(hash2, gen2) {
		t.Fatal("stored hash does not verify generated password")
	}

	// Subsequent boot should reuse existing hash, secret, and epoch without regenerating
	gen3, sec3, epoch3, err := EnsureBootstrapAuth(ctx, st2, "different-env-ignored")
	if err != nil {
		t.Fatalf("EnsureBootstrapAuth second boot failed: %v", err)
	}
	if gen3 != "" {
		t.Fatalf("expected empty generatedPassword on subsequent boot, got %q", gen3)
	}
	if string(sec3) != string(sec2) {
		t.Fatal("session secret changed across boots")
	}
	if epoch3 != epoch2 {
		t.Fatalf("session epoch changed across boots: got %d want %d", epoch3, epoch2)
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

func TestLoginLimiter_BoundedMemory(t *testing.T) {
	limiter := NewTokenFailureLimiter(5, 15*time.Minute)
	t0 := time.Unix(1765704000, 0)

	for i := 0; i < 5000; i++ {
		ip := fmt.Sprintf("10.%d.%d.%d", (i>>16)&0xff, (i>>8)&0xff, i&0xff)
		limiter.RecordFailure(ip, t0.Add(time.Duration(i)*time.Millisecond))
		if len(limiter.attempts) > maxLimiterEntries {
			t.Fatalf("limiter map exceeded maxEntries (%d): got %d at i=%d", maxLimiterEntries, len(limiter.attempts), i)
		}
	}

	if len(limiter.attempts) != maxLimiterEntries {
		t.Fatalf("expected map length %d after 5000 unique IPs, got %d", maxLimiterEntries, len(limiter.attempts))
	}

	// Oldest entry (i=0) should have been evicted; newest entry (i=4999) should remain.
	if _, exists := limiter.attempts["10.0.0.0"]; exists {
		t.Fatal("expected oldest entry 10.0.0.0 to be evicted")
	}
	newestIP := fmt.Sprintf("10.%d.%d.%d", (4999>>16)&0xff, (4999>>8)&0xff, 4999&0xff)
	if _, exists := limiter.attempts[newestIP]; !exists {
		t.Fatalf("expected newest entry %s to remain", newestIP)
	}
}

func TestExtractClientIP_ProxyModes(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req.RemoteAddr = "198.51.100.42:54321"
	req.Header.Set("CF-Connecting-IP", "203.0.113.99")
	req.Header.Set("X-Forwarded-For", "203.0.113.88, 10.0.0.1")

	// ProxyModeNone: MUST ignore all proxy headers
	if got := ExtractClientIP(req, ProxyModeNone); got != "198.51.100.42" {
		t.Fatalf("ProxyModeNone: expected 198.51.100.42, got %q", got)
	}

	// ProxyModeCloudflare with CF-Connecting-IP: honor CF-Connecting-IP
	if got := ExtractClientIP(req, ProxyModeCloudflare); got != "203.0.113.99" {
		t.Fatalf("ProxyModeCloudflare with CF-Connecting-IP: expected 203.0.113.99, got %q", got)
	}

	// ProxyModeCloudflare without CF-Connecting-IP: MUST ignore spoofed X-Forwarded-For and fall back to RemoteAddr
	reqNoCF := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	reqNoCF.RemoteAddr = "198.51.100.42:54321"
	reqNoCF.Header.Set("X-Forwarded-For", "203.0.113.77, 10.0.0.2")
	if got := ExtractClientIP(reqNoCF, ProxyModeCloudflare); got != "198.51.100.42" {
		t.Fatalf("ProxyModeCloudflare without CF-Connecting-IP: expected 198.51.100.42 (ignoring XFF), got %q", got)
	}

	// ProxyModeXFF with CF-Connecting-IP: prefers CF-Connecting-IP
	if got := ExtractClientIP(req, ProxyModeXFF); got != "203.0.113.99" {
		t.Fatalf("ProxyModeXFF with CF-Connecting-IP: expected 203.0.113.99, got %q", got)
	}

	// ProxyModeXFF without CF-Connecting-IP: falls back to X-Forwarded-For
	if got := ExtractClientIP(reqNoCF, ProxyModeXFF); got != "203.0.113.77" {
		t.Fatalf("ProxyModeXFF with X-Forwarded-For: expected 203.0.113.77, got %q", got)
	}
}
