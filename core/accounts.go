package main

import (
	"errors"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"glide/internal/auth"
	"glide/internal/httpx"
)

const sessionLength = 12 * time.Hour

type accounts struct {
	db     *pgxpool.Pool
	signer *auth.Signer
	limit  *limiter
	// Compared when the email is unknown, so timing does not reveal which emails exist.
	dummyHash []byte
}

type vehicle struct {
	Model string `json:"model"`
	Plate string `json:"plate"`
}

type user struct {
	ID      string   `json:"id"`
	Email   string   `json:"email"`
	Name    string   `json:"name"`
	Role    string   `json:"role"`
	Vehicle *vehicle `json:"vehicle,omitempty"`
}

func newAccounts(db *pgxpool.Pool, signer *auth.Signer) (*accounts, error) {
	dummy, err := bcrypt.GenerateFromPassword([]byte("unused-password"), bcrypt.DefaultCost)
	return &accounts{db: db, signer: signer, limit: newLimiter(5, 15*time.Minute), dummyHash: dummy}, err
}

func (a *accounts) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/register", a.register)
	mux.HandleFunc("POST /auth/login", a.login)
	mux.HandleFunc("POST /auth/logout", a.logout)
	mux.HandleFunc("GET /me", a.signer.Require("", a.me))
}

func (a *accounts) register(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string   `json:"email"`
		Password string   `json:"password"`
		Name     string   `json:"name"`
		Role     string   `json:"role"`
		Vehicle  *vehicle `json:"vehicle"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	u := user{Email: normalizeEmail(input.Email), Name: strings.TrimSpace(input.Name), Role: input.Role}
	address, err := mail.ParseAddress(u.Email)
	switch {
	case err != nil || address.Address != u.Email || len(u.Email) > 254:
		httpx.Error(w, http.StatusBadRequest, "invalid_email")
		return
	// bcrypt only reads the first 72 bytes.
	case utf8.RuneCountInString(input.Password) < 10 || len(input.Password) > 72:
		httpx.Error(w, http.StatusBadRequest, "invalid_password")
		return
	case u.Name == "" || utf8.RuneCountInString(u.Name) > 60:
		httpx.Error(w, http.StatusBadRequest, "invalid_name")
		return
	case u.Role != auth.Rider && u.Role != auth.Driver:
		httpx.Error(w, http.StatusBadRequest, "invalid_role")
		return
	}
	if u.Role == auth.Driver {
		if input.Vehicle == nil {
			httpx.Error(w, http.StatusBadRequest, "invalid_vehicle")
			return
		}
		v := vehicle{strings.TrimSpace(input.Vehicle.Model), strings.ToUpper(strings.Join(strings.Fields(input.Vehicle.Plate), ""))}
		if v.Model == "" || len(v.Model) > 60 || len(v.Plate) < 4 || len(v.Plate) > 12 {
			httpx.Error(w, http.StatusBadRequest, "invalid_vehicle")
			return
		}
		u.Vehicle = &v
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		fail(w, "hash password", err)
		return
	}
	err = pgx.BeginFunc(r.Context(), a.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO users (email, password_hash, name, role) VALUES ($1,$2,$3,$4) RETURNING id`,
			u.Email, string(hash), u.Name, u.Role).Scan(&u.ID); err != nil {
			return err
		}
		if u.Vehicle == nil {
			return nil
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO drivers (user_id, vehicle, plate) VALUES ($1,$2,$3)`, u.ID, u.Vehicle.Model, u.Vehicle.Plate)
		return err
	})
	// The unique constraints decide, so two identical requests at once cannot both succeed.
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) && pgError.Code == "23505" {
		code := "email_taken"
		if pgError.TableName == "drivers" {
			code = "plate_taken"
		}
		httpx.Error(w, http.StatusConflict, code)
		return
	}
	if err != nil {
		fail(w, "register", err)
		return
	}
	a.signIn(w, http.StatusCreated, u)
}

func (a *accounts) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	email := normalizeEmail(input.Email)
	if !a.limit.allow(email, time.Now()) {
		httpx.Error(w, http.StatusTooManyRequests, "too_many_attempts")
		return
	}
	var id string
	hash := a.dummyHash
	var stored string
	err := a.db.QueryRow(r.Context(), `SELECT id, password_hash FROM users WHERE email=$1`, email).Scan(&id, &stored)
	if err == nil {
		hash = []byte(stored)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		fail(w, "login", err)
		return
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(input.Password)) != nil || id == "" {
		httpx.Error(w, http.StatusUnauthorized, "wrong_email_or_password")
		return
	}
	a.limit.reset(email)
	u, err := a.find(r, id)
	if err != nil {
		fail(w, "login", err)
		return
	}
	a.signIn(w, http.StatusOK, u)
}

func (a *accounts) logout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: auth.Cookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(http.StatusNoContent)
}

// me reads the id from the session, never from the request, so nobody can ask for another user.
func (a *accounts) me(w http.ResponseWriter, r *http.Request) {
	u, err := a.find(r, auth.From(r.Context()).UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusUnauthorized, "not_signed_in")
		return
	}
	if err != nil {
		fail(w, "me", err)
		return
	}
	httpx.JSON(w, http.StatusOK, u)
}

func (a *accounts) find(r *http.Request, id string) (user, error) {
	var u user
	var model, plate *string
	err := a.db.QueryRow(r.Context(), `SELECT u.id, u.email, u.name, u.role, d.vehicle, d.plate
		FROM users u LEFT JOIN drivers d ON d.user_id = u.id WHERE u.id=$1`, id).Scan(&u.ID, &u.Email, &u.Name, &u.Role, &model, &plate)
	if model != nil && plate != nil {
		u.Vehicle = &vehicle{*model, *plate}
	}
	return u, err
}

func (a *accounts) signIn(w http.ResponseWriter, status int, u user) {
	token, err := a.signer.Sign(auth.Session{UserID: u.ID, Role: u.Role, Expires: time.Now().Add(sessionLength).Unix()})
	if err != nil {
		fail(w, "sign session", err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: auth.Cookie, Value: token, Path: "/", MaxAge: int(sessionLength.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteStrictMode})
	httpx.JSON(w, status, u)
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func fail(w http.ResponseWriter, action string, err error) {
	log.Printf("%s: %v", action, err)
	httpx.Error(w, http.StatusInternalServerError, "server_error")
}
