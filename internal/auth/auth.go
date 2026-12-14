package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionCookieName is the HTTP cookie name used for admin sessions.
	SessionCookieName = "vpsmon_session"

	bcryptCost          = 12
	settingAdminHash    = "admin_password_hash"
	settingSessionSec   = "session_secret"
	settingSessionEpoch = "session_epoch"
	minPasswordLen      = 10
	bootstrapPassLen    = 20
	bootstrapCharset    = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%^&*"
)

// SettingsStore persists and retrieves key-value configuration entries.
type SettingsStore interface {
	GetSetting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
}

// GenerateRandomHex returns a lowercase hex string of numBytes random bytes.
func GenerateRandomHex(numBytes int) (string, error) {
	if numBytes <= 0 {
		return "", errors.New("numBytes must be positive")
	}
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// HashToken returns the lowercase hex-encoded SHA-256 digest of raw.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// HashPassword hashes a plaintext password using bcrypt at cost 12.
func HashPassword(plain string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("bcrypt hash: %w", err)
	}
	return string(hash), nil
}

// VerifyPassword checks whether plain matches the given bcrypt hash.
func VerifyPassword(hash, plain string) bool {
	if hash == "" || plain == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// EnsureBootstrapAuth loads or initializes the session secret, session epoch, and admin password hash.
// If no admin password hash exists and envPassword is empty, it generates a 20-character
// random password, stores its bcrypt hash, and returns the plaintext once.
func EnsureBootstrapAuth(ctx context.Context, st SettingsStore, envPassword string) (generatedPassword string, sessionSecret []byte, sessionEpoch int64, err error) {
	if st == nil {
		return "", nil, 0, errors.New("settings store is nil")
	}

	secretHex, ok, err := st.GetSetting(ctx, settingSessionSec)
	if err != nil {
		return "", nil, 0, fmt.Errorf("get session secret: %w", err)
	}
	if !ok || secretHex == "" {
		secretHex, err = GenerateRandomHex(32)
		if err != nil {
			return "", nil, 0, fmt.Errorf("generate session secret: %w", err)
		}
		if err := st.SetSetting(ctx, settingSessionSec, secretHex); err != nil {
			return "", nil, 0, fmt.Errorf("save session secret: %w", err)
		}
	}

	sessionSecret, err = hex.DecodeString(secretHex)
	if err != nil || len(sessionSecret) == 0 {
		return "", nil, 0, fmt.Errorf("invalid stored session secret: %w", err)
	}

	epochStr, ok, err := st.GetSetting(ctx, settingSessionEpoch)
	if err != nil {
		return "", nil, 0, fmt.Errorf("get session epoch: %w", err)
	}
	if !ok || epochStr == "" {
		sessionEpoch = 1
		if err := st.SetSetting(ctx, settingSessionEpoch, strconv.FormatInt(sessionEpoch, 10)); err != nil {
			return "", nil, 0, fmt.Errorf("save session epoch: %w", err)
		}
	} else {
		sessionEpoch, err = strconv.ParseInt(epochStr, 10, 64)
		if err != nil || sessionEpoch < 1 {
			return "", nil, 0, fmt.Errorf("invalid stored session epoch %q", epochStr)
		}
	}

	pwHash, ok, err := st.GetSetting(ctx, settingAdminHash)
	if err != nil {
		return "", nil, 0, fmt.Errorf("get admin password hash: %w", err)
	}
	if !ok || pwHash == "" {
		password := envPassword
		if password == "" {
			password, err = generateRandomPassword(bootstrapPassLen)
			if err != nil {
				return "", nil, 0, fmt.Errorf("generate bootstrap password: %w", err)
			}
			generatedPassword = password
		}

		pwHash, err = HashPassword(password)
		if err != nil {
			return "", nil, 0, err
		}
		if err := st.SetSetting(ctx, settingAdminHash, pwHash); err != nil {
			return "", nil, 0, fmt.Errorf("save admin password hash: %w", err)
		}
	}

	return generatedPassword, sessionSecret, sessionEpoch, nil
}

func generateRandomPassword(length int) (string, error) {
	max := big.NewInt(int64(len(bootstrapCharset)))
	out := make([]byte, length)
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = bootstrapCharset[n.Int64()]
	}
	return string(out), nil
}

// SignSession creates an HMAC-SHA256 signed session token (<epoch>.<expUnixNano>.<sigHex>)
// valid for currentEpoch until issuedAt+ttl.
func SignSession(secret []byte, epoch int64, issuedAt time.Time, ttl time.Duration) string {
	exp := issuedAt.Add(ttl).UnixNano()
	payload := strconv.FormatInt(epoch, 10) + "." + strconv.FormatInt(exp, 10)
	sig := computeHMAC(secret, payload)
	return payload + "." + hex.EncodeToString(sig)
}

// VerifySession validates the HMAC-SHA256 signature, session epoch, and expiration timestamp of cookieVal.
func VerifySession(secret []byte, currentEpoch int64, cookieVal string, now time.Time) bool {
	if len(secret) == 0 || currentEpoch < 1 || cookieVal == "" {
		return false
	}
	parts := strings.SplitN(cookieVal, ".", 4)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return false
	}

	sigBytes, err := hex.DecodeString(parts[2])
	if err != nil || len(sigBytes) == 0 {
		return false
	}

	payload := parts[0] + "." + parts[1]
	expected := computeHMAC(secret, payload)
	if !hmac.Equal(sigBytes, expected) {
		return false
	}

	epoch, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || epoch != currentEpoch {
		return false
	}

	expNano, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return false
	}
	return now.UnixNano() < expNano
}

// RevokeAllSessions increments the persisted session_epoch in st, invalidating all prior session cookies.
func RevokeAllSessions(ctx context.Context, st SettingsStore) (int64, error) {
	if st == nil {
		return 0, errors.New("settings store is nil")
	}

	var current int64 = 1
	epochStr, ok, err := st.GetSetting(ctx, settingSessionEpoch)
	if err != nil {
		return 0, fmt.Errorf("get session epoch: %w", err)
	}
	if ok && epochStr != "" {
		parsed, err := strconv.ParseInt(epochStr, 10, 64)
		if err != nil || parsed < 1 {
			return 0, fmt.Errorf("invalid stored session epoch %q", epochStr)
		}
		current = parsed
	}

	next := current + 1
	if err := st.SetSetting(ctx, settingSessionEpoch, strconv.FormatInt(next, 10)); err != nil {
		return 0, fmt.Errorf("save session epoch: %w", err)
	}
	return next, nil
}

// ChangeAdminPassword verifies currentPlain against the stored bcrypt hash, updates the hash to newPlain
// (requiring at least 10 characters), and increments session_epoch to revoke all existing sessions.
func ChangeAdminPassword(ctx context.Context, st SettingsStore, currentPlain, newPlain string) (int64, error) {
	if st == nil {
		return 0, errors.New("settings store is nil")
	}
	if len(newPlain) < minPasswordLen {
		return 0, fmt.Errorf("new password must be at least %d characters", minPasswordLen)
	}

	pwHash, ok, err := st.GetSetting(ctx, settingAdminHash)
	if err != nil {
		return 0, fmt.Errorf("get admin password hash: %w", err)
	}
	if !ok || pwHash == "" {
		return 0, errors.New("admin password is not initialized")
	}
	if !VerifyPassword(pwHash, currentPlain) {
		return 0, errors.New("current password is incorrect")
	}

	newHash, err := HashPassword(newPlain)
	if err != nil {
		return 0, err
	}
	if err := st.SetSetting(ctx, settingAdminHash, newHash); err != nil {
		return 0, fmt.Errorf("save admin password hash: %w", err)
	}

	return RevokeAllSessions(ctx, st)
}

func computeHMAC(secret []byte, payload string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	return mac.Sum(nil)
}
