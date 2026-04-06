package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookieName = "oledger_session"
	// Used to sign session cookies; override in production.
	sessionSecret = "oledger-dev-secret-change-me-please-32b"
	sessionTTL    = 7 * 24 * time.Hour
)

var ErrAuth = errors.New("invalid credentials")

// HashPassword returns a bcrypt hash suitable for storage in the database.
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// VerifyPassword checks a plaintext password against a bcrypt hash.
func VerifyPassword(hashedPassword, password string) error {
	if err := bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(password)); err != nil {
		return ErrAuth
	}
	return nil
}

func SignSession(now time.Time) string {
	exp := now.Add(sessionTTL).Unix()
	msg := strconv.FormatInt(exp, 10)
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(msg))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return msg + "." + sig
}

func ValidSession(token string, now time.Time) bool {
	if token == "" {
		return false
	}
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || now.Unix() > exp {
		return false
	}
	mac := hmac.New(sha256.New, []byte(sessionSecret))
	mac.Write([]byte(parts[0]))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(parts[1]), []byte(sig))
}

func SessionCookieName() string { return sessionCookieName }

// ClearSessionCookie removes the session cookie (logout, stale session, or fresh setup).
func ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
