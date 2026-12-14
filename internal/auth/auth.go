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

	bcryptCost        = 12
	settingAdminHash  = "admin_password_hash"
	settingSessionSec = "session_secret"
	bootstrapPassLen  = 20
	bootstrapCharset  = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%^&*"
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

// EnsureBootstrapAuth loads or initializes the session secret and admin password hash.
// If no admin password hash exists and envPassword is empty, it generates a 20-character
// random password, stores its bcrypt hash, and returns the plaintext once.
func EnsureBootstrapAuth(ctx context.Context, st SettingsStore, envPassword string) (generatedPassword string, sessionSecret []byte, err error) {
	if st == nil {
		return "", nil, errors.New("settings store is nil")
	}

	secretHex, ok, err := st.GetSetting(ctx, settingSessionSec)
	if err != nil {
		return "", nil, fmt.Errorf("get session secret: %w", err)
	}
	if !ok || secretHex == "" {
		secretHex, err = GenerateRandomHex(32)
		if err != nil {
			return "", nil, fmt.Errorf("generate session secret: %w", err)
		}
		if err := st.SetSetting(ctx, settingSessionSec, secretHex); err != nil {
			return "", nil, fmt.Errorf("save session secret: %w", err)
		}
	}

	sessionSecret, err = hex.DecodeString(secretHex)
	if err != nil || len(sessionSecret) == 0 {
		return "", nil, fmt.Errorf("invalid stored session secret: %w", err)
	}

	pwHash, ok, err := st.GetSetting(ctx, settingAdminHash)
	if err != nil {
		return "", nil, fmt.Errorf("get admin password hash: %w", err)
	}
	if !ok || pwHash == "" {
		password := envPassword
		if password == "" {
			password, err = generateRandomPassword(bootstrapPassLen)
			if err != nil {
				return "", nil, fmt.Errorf("generate bootstrap password: %w", err)
			}
			generatedPassword = password
		}

		pwHash, err = HashPassword(password)
		if err != nil {
			return "", nil, err
		}
		if err := st.SetSetting(ctx, settingAdminHash, pwHash); err != nil {
			return "", nil, fmt.Errorf("save admin password hash: %w", err)
		}
	}

	return generatedPassword, sessionSecret, nil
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

// SignSession creates an HMAC-SHA256 signed session token valid until issuedAt+ttl.
func SignSession(secret []byte, issuedAt time.Time, ttl time.Duration) string {
	exp := issuedAt.Add(ttl).UnixNano()
	payload := strconv.FormatInt(exp, 10)
	sig := computeHMAC(secret, payload)
	return payload + "." + hex.EncodeToString(sig)
}

// VerifySession validates the HMAC-SHA256 signature and expiration timestamp of cookieVal.
func VerifySession(secret []byte, cookieVal string, now time.Time) bool {
	if len(secret) == 0 || cookieVal == "" {
		return false
	}
	parts := strings.SplitN(cookieVal, ".", 3)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}

	sigBytes, err := hex.DecodeString(parts[1])
	if err != nil || len(sigBytes) == 0 {
		return false
	}

	expected := computeHMAC(secret, parts[0])
	if !hmac.Equal(sigBytes, expected) {
		return false
	}

	expNano, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return false
	}
	return now.UnixNano() < expNano
}

func computeHMAC(secret []byte, payload string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	return mac.Sum(nil)
}
