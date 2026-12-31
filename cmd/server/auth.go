package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	templatefiles "aikisoft/recipe/templates"

	"github.com/go-chi/chi/v5"
	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookieName = "aikisoft_session"
	sessionLifetime   = 12 * time.Hour
	maxFormSize       = 16 << 10
)

var (
	errUsernameTaken      = errors.New("username already exists")
	errInvalidCredentials = errors.New("invalid username or password")
	usernamePattern       = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,64}$`)
)

type account struct {
	ID        int64
	Username  string
	FirstName string
	LastName  string
	Role      string
}

type storedAccount struct {
	Account      account
	PasswordHash string
	IsActive     bool
}

type accountStore interface {
	createAccount(context.Context, string, string, string, string) (account, error)
	accountByUsername(context.Context, string) (storedAccount, error)
}

type mysqlAccountStore struct {
	db *sql.DB
}

func (s mysqlAccountStore) createAccount(ctx context.Context, username, firstName, lastName, passwordHash string) (account, error) {
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, first_name, last_name)
		 VALUES (?, ?, ?, ?)`,
		username, passwordHash, firstName, lastName,
	)
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return account{}, errUsernameTaken
		}
		return account{}, fmt.Errorf("insert account: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return account{}, fmt.Errorf("get created account ID: %w", err)
	}

	return account{
		ID:        id,
		Username:  username,
		FirstName: firstName,
		LastName:  lastName,
		Role:      "user",
	}, nil
}

func (s mysqlAccountStore) accountByUsername(ctx context.Context, username string) (storedAccount, error) {
	var stored storedAccount
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, first_name, last_name, role, password_hash, is_active
		 FROM users WHERE username = ? LIMIT 1`,
		username,
	).Scan(
		&stored.Account.ID,
		&stored.Account.Username,
		&stored.Account.FirstName,
		&stored.Account.LastName,
		&stored.Account.Role,
		&stored.PasswordHash,
		&stored.IsActive,
	)
	if err != nil {
		return storedAccount{}, fmt.Errorf("find account by username: %w", err)
	}
	return stored, nil
}

type authSession struct {
	CSRFToken string
	Account   *account
	ExpiresAt time.Time
}

type sessionManager struct {
	mu           sync.Mutex
	sessions     map[string]authSession
	secureCookie bool
}

func newSessionManager(secureCookie bool) *sessionManager {
	return &sessionManager{
		sessions:     make(map[string]authSession),
		secureCookie: secureCookie,
	}
}

func (m *sessionManager) create(user *account) (string, authSession, error) {
	token, err := randomToken()
	if err != nil {
		return "", authSession{}, fmt.Errorf("generate session token: %w", err)
	}
	session, err := newAuthSession(user)
	if err != nil {
		return "", authSession{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.removeExpiredLocked(time.Now())
	m.sessions[token] = session
	return token, session, nil
}

func (m *sessionManager) rotate(oldToken string, user *account) (string, authSession, error) {
	token, err := randomToken()
	if err != nil {
		return "", authSession{}, fmt.Errorf("generate session token: %w", err)
	}
	session, err := newAuthSession(user)
	if err != nil {
		return "", authSession{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, oldToken)
	m.removeExpiredLocked(time.Now())
	m.sessions[token] = session
	return token, session, nil
}

func (m *sessionManager) get(token string) (authSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	session, ok := m.sessions[token]
	if !ok {
		return authSession{}, false
	}
	if !session.ExpiresAt.After(time.Now()) {
		delete(m.sessions, token)
		return authSession{}, false
	}
	return session, true
}

func (m *sessionManager) delete(token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, token)
}

func (m *sessionManager) removeExpiredLocked(now time.Time) {
	for token, session := range m.sessions {
		if !session.ExpiresAt.After(now) {
			delete(m.sessions, token)
		}
	}
}

func (m *sessionManager) setCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   m.secureCookie || r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
}

func (m *sessionManager) clearCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.secureCookie || r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
}

func newAuthSession(user *account) (authSession, error) {
	csrfToken, err := randomToken()
	if err != nil {
		return authSession{}, fmt.Errorf("generate CSRF token: %w", err)
	}
	return authSession{
		CSRFToken: csrfToken,
		Account:   user,
		ExpiresAt: time.Now().Add(sessionLifetime),
	}, nil
}

func randomToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

type pageData struct {
	Errors    []string
	CSRFToken string
	LoggedIn  bool
	FirstName string
	Username  string
}

type authHandler struct {
	store     accountStore
	sessions  *sessionManager
	page      *template.Template
	dummyHash []byte
}

func newRouter(store accountStore, sessions *sessionManager) (chi.Router, error) {
	page, err := template.ParseFS(templatefiles.FS, "home_improved.gohtml", "tailwind_improved.gohtml")
	if err != nil {
		return nil, fmt.Errorf("parse HTML templates: %w", err)
	}

	dummyPassword, err := randomToken()
	if err != nil {
		return nil, fmt.Errorf("generate dummy password: %w", err)
	}
	dummyHash, err := bcrypt.GenerateFromPassword([]byte(dummyPassword), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("create dummy password hash: %w", err)
	}

	handler := &authHandler{
		store:     store,
		sessions:  sessions,
		page:      page,
		dummyHash: dummyHash,
	}
	router := chi.NewRouter()
	router.Get("/", handler.home)
	router.Post("/login", handler.login)
	router.Post("/register", handler.register)
	router.Post("/logout", handler.logout)
	return router, nil
}

func (h *authHandler) home(w http.ResponseWriter, r *http.Request) {
	_, session, err := h.sessionForRequest(w, r)
	if err != nil {
		slog.Error("create visitor session", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	h.renderHome(w, session, http.StatusOK, nil)
}

func (h *authHandler) login(w http.ResponseWriter, r *http.Request) {
	token, session, ok := h.preparePost(w, r)
	if !ok {
		return
	}

	username, validUsername := normalizeUsername(r.PostForm.Get("username"))
	password := r.PostForm.Get("password")
	if !validUsername || password == "" || len(password) > 72 {
		h.compareDummyPassword(password)
		h.renderHome(w, session, http.StatusUnauthorized, []string{errInvalidCredentials.Error()})
		return
	}

	stored, err := h.store.accountByUsername(r.Context(), username)
	if errors.Is(err, sql.ErrNoRows) {
		h.compareDummyPassword(password)
		h.renderHome(w, session, http.StatusUnauthorized, []string{errInvalidCredentials.Error()})
		return
	}
	if err != nil {
		slog.Error("look up account for login", "error", err)
		h.renderHome(w, session, http.StatusInternalServerError, []string{"Unable to sign in right now."})
		return
	}
	if !stored.IsActive {
		h.compareDummyPassword(password)
		h.renderHome(w, session, http.StatusUnauthorized, []string{errInvalidCredentials.Error()})
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(stored.PasswordHash), []byte(password)) != nil {
		h.renderHome(w, session, http.StatusUnauthorized, []string{errInvalidCredentials.Error()})
		return
	}

	token, session, err = h.sessions.rotate(token, &stored.Account)
	if err != nil {
		slog.Error("create authenticated session", "error", err)
		h.renderHome(w, session, http.StatusInternalServerError, []string{"Unable to sign in right now."})
		return
	}
	h.sessions.setCookie(w, r, token, session.ExpiresAt)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *authHandler) register(w http.ResponseWriter, r *http.Request) {
	token, session, ok := h.preparePost(w, r)
	if !ok {
		return
	}

	username, validUsername := normalizeUsername(r.PostForm.Get("username"))
	firstName := strings.TrimSpace(r.PostForm.Get("first_name"))
	lastName := strings.TrimSpace(r.PostForm.Get("last_name"))
	password := r.PostForm.Get("password")
	switch {
	case !validUsername:
		h.renderHome(w, session, http.StatusBadRequest, []string{"Username must be 3–64 characters using letters, numbers, dots, underscores, or hyphens."})
		return
	case !validName(firstName) || !validName(lastName):
		h.renderHome(w, session, http.StatusBadRequest, []string{"First and last name are required and must be 100 characters or fewer."})
		return
	case !utf8.ValidString(password) || utf8.RuneCountInString(password) < 12 || len(password) > 72:
		h.renderHome(w, session, http.StatusBadRequest, []string{"Password must be at least 12 characters and no more than 72 bytes."})
		return
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		slog.Error("hash new account password", "error", err)
		h.renderHome(w, session, http.StatusInternalServerError, []string{"Unable to create your account right now."})
		return
	}
	user, err := h.store.createAccount(r.Context(), username, firstName, lastName, string(passwordHash))
	if errors.Is(err, errUsernameTaken) {
		h.renderHome(w, session, http.StatusConflict, []string{"That username is already in use."})
		return
	}
	if err != nil {
		slog.Error("create account", "error", err)
		h.renderHome(w, session, http.StatusInternalServerError, []string{"Unable to create your account right now."})
		return
	}

	token, session, err = h.sessions.rotate(token, &user)
	if err != nil {
		slog.Error("create authenticated session", "error", err)
		h.renderHome(w, session, http.StatusInternalServerError, []string{"Your account was created, but automatic sign-in failed. Please sign in."})
		return
	}
	h.sessions.setCookie(w, r, token, session.ExpiresAt)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *authHandler) logout(w http.ResponseWriter, r *http.Request) {
	token, _, ok := h.preparePost(w, r)
	if !ok {
		return
	}
	h.sessions.delete(token)
	h.sessions.clearCookie(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *authHandler) preparePost(w http.ResponseWriter, r *http.Request) (string, authSession, bool) {
	token, session, err := h.sessionForRequest(w, r)
	if err != nil {
		slog.Error("load visitor session", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return "", authSession{}, false
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxFormSize)
	if err := r.ParseForm(); err != nil {
		h.renderHome(w, session, http.StatusBadRequest, []string{"Invalid form submission."})
		return "", authSession{}, false
	}
	submittedToken := r.PostForm.Get("csrf_token")
	if subtle.ConstantTimeCompare([]byte(session.CSRFToken), []byte(submittedToken)) != 1 {
		h.renderHome(w, session, http.StatusForbidden, []string{"Your session expired. Please try again."})
		return "", authSession{}, false
	}
	return token, session, true
}

func (h *authHandler) sessionForRequest(w http.ResponseWriter, r *http.Request) (string, authSession, error) {
	cookie, err := r.Cookie(sessionCookieName)
	if err == nil {
		if session, ok := h.sessions.get(cookie.Value); ok {
			return cookie.Value, session, nil
		}
	}

	token, session, err := h.sessions.create(nil)
	if err != nil {
		return "", authSession{}, err
	}
	h.sessions.setCookie(w, r, token, session.ExpiresAt)
	return token, session, nil
}

func (h *authHandler) renderHome(w http.ResponseWriter, session authSession, status int, errors []string) {
	data := pageData{
		Errors:    errors,
		CSRFToken: session.CSRFToken,
	}
	if session.Account != nil {
		data.LoggedIn = true
		data.FirstName = session.Account.FirstName
		data.Username = session.Account.Username
	}

	var body bytes.Buffer
	if err := h.page.ExecuteTemplate(&body, "home_improved.gohtml", data); err != nil {
		slog.Error("render home page", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if _, err := w.Write(body.Bytes()); err != nil {
		slog.Error("write home page response", "error", err)
	}
}

func (h *authHandler) compareDummyPassword(password string) {
	if len(password) > 72 {
		password = password[:72]
	}
	// Match the bcrypt work for unknown usernames without revealing the lookup result.
	_ = bcrypt.CompareHashAndPassword(h.dummyHash, []byte(password))
}

func normalizeUsername(username string) (string, bool) {
	username = strings.ToLower(strings.TrimSpace(username))
	if !usernamePattern.MatchString(username) {
		return "", false
	}
	return username, true
}

func validName(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= 100
}

func newPageTemplate() (*template.Template, error) {
	page, err := template.ParseFS(templatefiles.FS, "home_improved.gohtml", "tailwind_improved.gohtml")
	if err != nil {
		return nil, fmt.Errorf("parse HTML templates: %w", err)
	}
	return page, nil
}
