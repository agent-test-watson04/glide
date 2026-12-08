// Package auth signs and checks session tokens. core issues them; dispatch only verifies.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"glide/internal/httpx"
)

const (
	Cookie = "glide_session"
	Rider  = "rider"
	Driver = "driver"
)

var ErrInvalid = errors.New("invalid session")

// Session is who is calling.
type Session struct {
	UserID  string `json:"sub"`
	Role    string `json:"role"`
	Expires int64  `json:"exp"`
}

// Signer creates and verifies tokens with a shared secret.
type Signer struct{ secret []byte }

func NewSigner(secret string) (*Signer, error) {
	if len(secret) < 32 {
		return nil, errors.New("TOKEN_SECRET must be at least 32 characters")
	}
	return &Signer{[]byte(secret)}, nil
}

func (s *Signer) mac(payload string) []byte {
	h := hmac.New(sha256.New, s.secret)
	h.Write([]byte(payload))
	return h.Sum(nil)
}

// Sign returns "payload.signature".
func (s *Signer) Sign(session Session) (string, error) {
	body, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + base64.RawURLEncoding.EncodeToString(s.mac(payload)), nil
}

// Verify checks the signature and expiry.
func (s *Signer) Verify(token string, now time.Time) (Session, error) {
	var session Session
	payload, signature, found := strings.Cut(token, ".")
	if !found {
		return session, ErrInvalid
	}
	given, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil || !hmac.Equal(given, s.mac(payload)) {
		return session, ErrInvalid
	}
	body, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(body, &session) != nil {
		return Session{}, ErrInvalid
	}
	if session.UserID == "" || now.Unix() >= session.Expires {
		return Session{}, ErrInvalid
	}
	return session, nil
}

type key struct{}

// Require rejects callers without a valid session, or without the role when role is not empty.
func (s *Signer) Require(role string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(Cookie)
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, "not_signed_in")
			return
		}
		session, err := s.Verify(cookie.Value, time.Now())
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, "not_signed_in")
			return
		}
		if role != "" && session.Role != role {
			httpx.Error(w, http.StatusForbidden, "wrong_role")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), key{}, session)))
	}
}

// From returns the session stored by Require.
func From(ctx context.Context) Session {
	session, _ := ctx.Value(key{}).(Session)
	return session
}
