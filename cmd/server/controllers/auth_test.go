package controllers

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"aikisoft/recipe/cmd/server/models"
)

type memoryAccountStore struct {
	mu       sync.Mutex
	accounts map[string]models.StoredAccount
	nextID   int64
}

type memoryRecipeStore struct {
	recipes []models.Recipe
}

func (s memoryRecipeStore) ListRecipes(context.Context) ([]models.Recipe, error) {
	return append([]models.Recipe(nil), s.recipes...), nil
}

func newMemoryAccountStore() *memoryAccountStore {
	return &memoryAccountStore{accounts: make(map[string]models.StoredAccount)}
}

func (s *memoryAccountStore) CreateAccount(_ context.Context, username, firstName, lastName, passwordHash string) (models.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.accounts[username]; exists {
		return models.Account{}, models.ErrUsernameTaken
	}
	s.nextID++
	user := models.Account{
		ID:        s.nextID,
		Username:  username,
		FirstName: firstName,
		LastName:  lastName,
		Role:      "user",
	}
	s.accounts[username] = models.StoredAccount{
		Account:      user,
		PasswordHash: passwordHash,
		IsActive:     true,
	}
	return user, nil
}

func (s *memoryAccountStore) AccountByUsername(_ context.Context, username string) (models.StoredAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, exists := s.accounts[username]
	if !exists {
		return models.StoredAccount{}, sql.ErrNoRows
	}
	return user, nil
}

func newTestRouter(t *testing.T) (http.Handler, *sessionManager, *memoryAccountStore) {
	t.Helper()

	store := newMemoryAccountStore()
	recipes := memoryRecipeStore{recipes: []models.Recipe{
		{ID: 1, Title: "Test Soup", Description: "A test recipe.", PrepTimeMinutes: 10, CookTimeMinutes: 20},
	}}
	sessions := newSessionManager(true)
	router, err := newRouter(store, recipes, sessions)
	if err != nil {
		t.Fatalf("create router: %v", err)
	}
	return router, sessions, store
}

func TestRegistrationLoginAndLogout(t *testing.T) {
	router, sessions, store := newTestRouter(t)

	getResponse := httptest.NewRecorder()
	router.ServeHTTP(getResponse, httptest.NewRequest(http.MethodGet, "/", nil))
	guestCookie := responseCookie(t, getResponse)
	guestSession, ok := sessions.get(guestCookie.Value)
	if !ok {
		t.Fatal("GET / did not create a visitor session")
	}

	password := "correct horse battery staple"
	registerResponse := submitForm(router, "/register", guestCookie, url.Values{
		"csrf_token": {guestSession.CSRFToken},
		"username":   {"Test_User"},
		"first_name": {"Taylor"},
		"last_name":  {"Recipe"},
		"password":   {password},
	})
	if registerResponse.Code != http.StatusSeeOther {
		t.Fatalf("POST /register status = %d, want %d", registerResponse.Code, http.StatusSeeOther)
	}

	authCookie := responseCookie(t, registerResponse)
	authSession, ok := sessions.get(authCookie.Value)
	if !ok || authSession.Account == nil {
		t.Fatal("registration did not create an authenticated session")
	}
	created, err := store.AccountByUsername(context.Background(), "test_user")
	if err != nil {
		t.Fatalf("find registered account: %v", err)
	}
	if created.Account.Role != "user" {
		t.Errorf("new account role = %q, want user", created.Account.Role)
	}
	if created.PasswordHash == password {
		t.Error("password was stored without hashing")
	}

	homeResponse := httptest.NewRecorder()
	homeRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	homeRequest.AddCookie(authCookie)
	router.ServeHTTP(homeResponse, homeRequest)
	if !strings.Contains(homeResponse.Body.String(), "Log out") {
		t.Error("authenticated home page does not show logout")
	}
	if strings.Contains(homeResponse.Body.String(), "Create an account") {
		t.Error("authenticated home page still shows account creation")
	}
	if !strings.Contains(homeResponse.Body.String(), `href="/recipes"`) {
		t.Error("authenticated home page does not show the recipes menu link")
	}

	recipeRequest := httptest.NewRequest(http.MethodGet, "/recipes", nil)
	recipeRequest.AddCookie(authCookie)
	recipeResponse := httptest.NewRecorder()
	router.ServeHTTP(recipeResponse, recipeRequest)
	if recipeResponse.Code != http.StatusOK {
		t.Fatalf("authenticated GET /recipes status = %d, want %d", recipeResponse.Code, http.StatusOK)
	}
	if !strings.Contains(recipeResponse.Body.String(), "Test Soup") {
		t.Error("recipe list does not display the stored recipe")
	}

	logoutResponse := submitForm(router, "/logout", authCookie, url.Values{
		"csrf_token": {authSession.CSRFToken},
	})
	if logoutResponse.Code != http.StatusSeeOther {
		t.Fatalf("POST /logout status = %d, want %d", logoutResponse.Code, http.StatusSeeOther)
	}
	if _, ok := sessions.get(authCookie.Value); ok {
		t.Error("logout did not revoke the session")
	}

	newGuestResponse := httptest.NewRecorder()
	router.ServeHTTP(newGuestResponse, httptest.NewRequest(http.MethodGet, "/", nil))
	newGuestCookie := responseCookie(t, newGuestResponse)
	newGuestSession, ok := sessions.get(newGuestCookie.Value)
	if !ok {
		t.Fatal("GET / after logout did not create a visitor session")
	}

	loginResponse := submitForm(router, "/login", newGuestCookie, url.Values{
		"csrf_token": {newGuestSession.CSRFToken},
		"username":   {"test_user"},
		"password":   {password},
	})
	if loginResponse.Code != http.StatusSeeOther {
		t.Fatalf("POST /login status = %d, want %d", loginResponse.Code, http.StatusSeeOther)
	}
	if _, ok := sessions.get(responseCookie(t, loginResponse).Value); !ok {
		t.Error("login did not create a new authenticated session")
	}
}

func TestRegistrationRejectsInvalidCSRFToken(t *testing.T) {
	router, _, store := newTestRouter(t)

	getResponse := httptest.NewRecorder()
	router.ServeHTTP(getResponse, httptest.NewRequest(http.MethodGet, "/", nil))
	cookie := responseCookie(t, getResponse)
	response := submitForm(router, "/register", cookie, url.Values{
		"csrf_token": {"incorrect"},
		"username":   {"test_user"},
		"first_name": {"Taylor"},
		"last_name":  {"Recipe"},
		"password":   {"correct horse battery staple"},
	})

	if response.Code != http.StatusForbidden {
		t.Fatalf("POST /register with invalid CSRF status = %d, want %d", response.Code, http.StatusForbidden)
	}
	if len(store.accounts) != 0 {
		t.Error("invalid CSRF request created an account")
	}
}

func TestRecipeListRequiresLogin(t *testing.T) {
	router, _, _ := newTestRouter(t)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/recipes", nil))

	if response.Code != http.StatusSeeOther {
		t.Fatalf("logged-out GET /recipes status = %d, want %d", response.Code, http.StatusSeeOther)
	}
	if got := response.Header().Get("Location"); got != "/" {
		t.Errorf("logged-out GET /recipes redirect = %q, want %q", got, "/")
	}
}

func responseCookie(t *testing.T, response *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == sessionCookieName {
			if !cookie.HttpOnly || !cookie.Secure {
				t.Error("session cookie is missing HttpOnly or Secure")
			}
			if cookie.SameSite != http.SameSiteLaxMode {
				t.Errorf("session cookie SameSite = %v, want Lax", cookie.SameSite)
			}
			return cookie
		}
	}
	t.Fatal("response did not set a session cookie")
	return nil
}

func submitForm(router http.Handler, path string, cookie *http.Cookie, values url.Values) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

var _ models.AccountStore = (*memoryAccountStore)(nil)
