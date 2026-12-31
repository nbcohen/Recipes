package controllers

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"aikisoft/recipe/cmd/server/models"
	"aikisoft/recipe/cmd/server/views"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookieName = "aikisoft_session"
	sessionLifetime   = 12 * time.Hour
	maxFormSize       = 16 << 10
)

var (
	errInvalidCredentials = errors.New("invalid username or password")
	usernamePattern       = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,64}$`)
)

type authSession struct {
	CSRFToken string
	Account   *models.Account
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

func (m *sessionManager) create(user *models.Account) (string, authSession, error) {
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

func (m *sessionManager) rotate(oldToken string, user *models.Account) (string, authSession, error) {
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

func newAuthSession(user *models.Account) (authSession, error) {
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

type authHandler struct {
	accounts  models.AccountStore
	recipes   models.RecipeStore
	sessions  *sessionManager
	renderer  *views.Renderer
	dummyHash []byte
}

// NewRouter creates the HTTP routes for account and recipe pages.
func NewRouter(accounts models.AccountStore, recipes models.RecipeStore, secureCookie bool) (chi.Router, error) {
	return newRouter(accounts, recipes, newSessionManager(secureCookie))
}

func newRouter(accounts models.AccountStore, recipes models.RecipeStore, sessions *sessionManager) (chi.Router, error) {
	renderer, err := views.NewRenderer()
	if err != nil {
		return nil, err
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
		accounts:  accounts,
		recipes:   recipes,
		sessions:  sessions,
		renderer:  renderer,
		dummyHash: dummyHash,
	}
	router := chi.NewRouter()
	router.Get("/", handler.home)
	router.Get("/recipes", handler.recipeList)
	router.Get("/recipes/new", handler.recipeCreateForm)
	router.Post("/recipes/new", handler.recipeCreate)
	router.Post("/recipes/{recipeID}/delete", handler.recipeDelete)
	router.Get("/recipes/{recipeID}", handler.recipeView)
	router.Get("/recipes/{recipeID}/edit", handler.recipeEdit)
	router.Post("/recipes/{recipeID}/edit", handler.recipeEditSave)
	router.Post("/login", handler.login)
	router.Post("/register", handler.register)
	router.Post("/logout", handler.logout)
	return router, nil
}

func (h *authHandler) recipeList(w http.ResponseWriter, r *http.Request) {
	_, session, err := h.sessionForRequest(w, r)
	if err != nil {
		slog.Error("load visitor session", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if session.Account == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	recipes, err := h.recipes.ListRecipes(r.Context())
	if err != nil {
		slog.Error("load recipe list", "error", err)
		h.renderRecipes(w, session, nil, http.StatusInternalServerError, []string{"Unable to load recipes right now."})
		return
	}
	h.renderRecipes(w, session, recipes, http.StatusOK, nil)
}

func (h *authHandler) recipeView(w http.ResponseWriter, r *http.Request) {
	_, session, err := h.sessionForRequest(w, r)
	if err != nil {
		slog.Error("load visitor session", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if session.Account == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	recipeID, err := strconv.ParseInt(chi.URLParam(r, "recipeID"), 10, 64)
	if err != nil || recipeID <= 0 {
		http.NotFound(w, r)
		return
	}
	details, err := h.recipes.RecipeByID(r.Context(), recipeID)
	if errors.Is(err, models.ErrRecipeNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("load recipe details", "recipe_id", recipeID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	h.renderRecipeDetails(w, session, details, http.StatusOK)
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

	stored, err := h.accounts.AccountByUsername(r.Context(), username)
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
	user, err := h.accounts.CreateAccount(r.Context(), username, firstName, lastName, string(passwordHash))
	if errors.Is(err, models.ErrUsernameTaken) {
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
	data := pageDataForSession(session, errors)
	var body bytes.Buffer
	if err := h.renderer.RenderHome(&body, data); err != nil {
		slog.Error("render home page", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	writeHTMLResponse(w, body.Bytes(), status)
}

func (h *authHandler) renderRecipes(w http.ResponseWriter, session authSession, recipes []models.Recipe, status int, errors []string) {
	data := views.RecipesPageData{
		PageData: pageDataForSession(session, errors),
		Recipes:  recipes,
	}

	var body bytes.Buffer
	if err := h.renderer.RenderRecipes(&body, data); err != nil {
		slog.Error("render recipe list", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	writeHTMLResponse(w, body.Bytes(), status)
}

func (h *authHandler) renderRecipeDetails(w http.ResponseWriter, session authSession, details models.RecipeDetails, status int) {
	data := views.RecipeDetailsPageData{
		PageData: pageDataForSession(session, nil),
		Details:  details,
	}

	var body bytes.Buffer
	if err := h.renderer.RenderRecipeDetails(&body, data); err != nil {
		slog.Error("render recipe details", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	writeHTMLResponse(w, body.Bytes(), status)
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

func pageDataForSession(session authSession, errors []string) views.PageData {
	data := views.PageData{
		Errors:    errors,
		CSRFToken: session.CSRFToken,
	}
	if session.Account != nil {
		data.LoggedIn = true
		data.FirstName = session.Account.FirstName
		data.Username = session.Account.Username
	}
	return data
}

func writeHTMLResponse(w http.ResponseWriter, body []byte, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		slog.Error("write HTML response", "error", err)
	}
}
