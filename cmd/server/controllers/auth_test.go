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
	"time"

	"aikisoft/recipe/cmd/server/models"
)

type memoryAccountStore struct {
	mu       sync.Mutex
	accounts map[string]models.StoredAccount
	nextID   int64
}

type memoryRecipeStore struct {
	recipes    []models.Recipe
	lastUpdate models.RecipeUpdate
}

func (s *memoryRecipeStore) ListRecipes(context.Context) ([]models.Recipe, error) {
	return append([]models.Recipe(nil), s.recipes...), nil
}

func (s *memoryRecipeStore) RecipeByID(_ context.Context, id int64) (models.RecipeDetails, error) {
	for _, recipe := range s.recipes {
		if recipe.ID == id {
			return models.RecipeDetails{
				Recipe: recipe,
				Ingredients: []models.RecipeIngredient{
					{IngredientID: 1, UnitID: 1, Name: "Flour", Quantity: "2", UnitName: "Cup"},
				},
				Instructions: []models.RecipeInstruction{
					{StepNumber: 1, Instruction: "Mix the ingredients."},
				},
				Comments: []models.RecipeComment{
					{AuthorName: "Taylor", Body: "Delicious.", CreatedAt: time.Date(2026, time.December, 31, 12, 0, 0, 0, time.UTC)},
				},
			}, nil
		}
	}
	return models.RecipeDetails{}, models.ErrRecipeNotFound
}

func (s *memoryRecipeStore) RecipeEditor(ctx context.Context, id int64) (models.RecipeEditorData, error) {
	details, err := s.RecipeByID(ctx, id)
	if err != nil {
		return models.RecipeEditorData{}, err
	}
	options, err := s.RecipeOptions(ctx)
	if err != nil {
		return models.RecipeEditorData{}, err
	}
	options.Details = details
	return options, nil
}

func (*memoryRecipeStore) RecipeOptions(context.Context) (models.RecipeEditorData, error) {
	return models.RecipeEditorData{
		AvailableIngredients: []models.IngredientOption{
			{ID: 1, Name: "Flour"},
			{ID: 2, Name: "Sugar"},
		},
		Units: []models.UnitOption{
			{ID: 1, Name: "Cup"},
			{ID: 2, Name: "Teaspoon"},
		},
	}, nil
}

func (s *memoryRecipeStore) CreateRecipe(_ context.Context, update models.RecipeUpdate) (int64, error) {
	var newID int64 = 1
	for _, recipe := range s.recipes {
		if recipe.ID >= newID {
			newID = recipe.ID + 1
		}
	}
	s.recipes = append(s.recipes, models.Recipe{
		ID:              newID,
		Title:           update.Title,
		Description:     update.Description,
		Servings:        update.Servings,
		PrepTimeMinutes: update.PrepTimeMinutes,
		CookTimeMinutes: update.CookTimeMinutes,
	})
	s.lastUpdate = update
	return newID, nil
}

func (s *memoryRecipeStore) UpdateRecipe(_ context.Context, id int64, update models.RecipeUpdate) error {
	for index := range s.recipes {
		if s.recipes[index].ID == id {
			s.recipes[index].Title = update.Title
			s.recipes[index].Description = update.Description
			s.recipes[index].Servings = update.Servings
			s.recipes[index].PrepTimeMinutes = update.PrepTimeMinutes
			s.recipes[index].CookTimeMinutes = update.CookTimeMinutes
			s.lastUpdate = update
			return nil
		}
	}
	return models.ErrRecipeNotFound
}

func (s *memoryRecipeStore) DeleteRecipe(_ context.Context, id int64) error {
	for index, recipe := range s.recipes {
		if recipe.ID == id {
			s.recipes = append(s.recipes[:index], s.recipes[index+1:]...)
			return nil
		}
	}
	return models.ErrRecipeNotFound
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
	router, sessions, accounts, _ := newTestRouterWithRecipeStore(t)
	return router, sessions, accounts
}

func newTestRouterWithRecipeStore(t *testing.T) (http.Handler, *sessionManager, *memoryAccountStore, *memoryRecipeStore) {
	t.Helper()

	store := newMemoryAccountStore()
	recipes := &memoryRecipeStore{recipes: []models.Recipe{
		{ID: 1, Title: "Test Soup", Description: "A test recipe.", Servings: 4, PrepTimeMinutes: 10, CookTimeMinutes: 20},
	}}
	sessions := newSessionManager(true)
	router, err := newRouter(store, recipes, sessions)
	if err != nil {
		t.Fatalf("create router: %v", err)
	}
	return router, sessions, store, recipes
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
	for _, action := range []string{"View", "Edit", "Delete"} {
		if !strings.Contains(recipeResponse.Body.String(), action) {
			t.Errorf("recipe list does not contain the %s action button", action)
		}
	}
	if !strings.Contains(recipeResponse.Body.String(), `href="/recipes/1"`) {
		t.Error("recipe view action does not link to the detail page")
	}
	if !strings.Contains(recipeResponse.Body.String(), `href="/recipes/1/edit"`) {
		t.Error("recipe edit action does not link to the editor")
	}
	if !strings.Contains(recipeResponse.Body.String(), `action="/recipes/1/delete"`) {
		t.Error("recipe list does not include the delete form")
	}
	if !strings.Contains(recipeResponse.Body.String(), `href="/recipes/new"`) {
		t.Error("recipe list does not link to the new recipe form")
	}

	detailRequest := httptest.NewRequest(http.MethodGet, "/recipes/1", nil)
	detailRequest.AddCookie(authCookie)
	detailResponse := httptest.NewRecorder()
	router.ServeHTTP(detailResponse, detailRequest)
	if detailResponse.Code != http.StatusOK {
		t.Fatalf("authenticated GET /recipes/1 status = %d, want %d", detailResponse.Code, http.StatusOK)
	}
	detailBody := detailResponse.Body.String()
	headings := []string{"Ingredients", "Instructions", "Comments"}
	lastHeading := -1
	for _, heading := range headings {
		index := strings.Index(detailBody, heading)
		if index < 0 {
			t.Errorf("recipe detail page does not contain %q", heading)
			continue
		}
		if index <= lastHeading {
			t.Errorf("recipe detail section %q is out of order", heading)
		}
		lastHeading = index
	}
	for _, content := range []string{
		"A test recipe.",
		"Servings:",
		"4",
		"Prep:",
		"10 min",
		"Cook:",
		"20 min",
		"2 Cup Flour",
		"Mix the ingredients.",
		"Delicious.",
	} {
		if !strings.Contains(detailBody, content) {
			t.Errorf("recipe detail page does not contain %q", content)
		}
	}
	titleIndex := strings.Index(detailBody, "Test Soup")
	descriptionIndex := strings.Index(detailBody, "A test recipe.")
	metadataIndex := strings.Index(detailBody, "Servings:")
	if titleIndex < 0 || descriptionIndex <= titleIndex || metadataIndex <= descriptionIndex {
		t.Error("recipe title, description, and metadata are not displayed in order")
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

func TestRecipeDetailsRequiresLogin(t *testing.T) {
	router, _, _ := newTestRouter(t)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/recipes/1", nil))

	if response.Code != http.StatusSeeOther {
		t.Fatalf("logged-out GET /recipes/1 status = %d, want %d", response.Code, http.StatusSeeOther)
	}
	if got := response.Header().Get("Location"); got != "/" {
		t.Errorf("logged-out GET /recipes/1 redirect = %q, want %q", got, "/")
	}
}

func TestRecipeDeleteRequiresAuthentication(t *testing.T) {
	router, _, _ := newTestRouter(t)
	response := submitForm(router, "/recipes/1/delete", nil, url.Values{})

	if response.Code != http.StatusSeeOther {
		t.Fatalf("logged-out POST /recipes/1/delete status = %d, want %d", response.Code, http.StatusSeeOther)
	}
}

func TestRecipeDeleteRequiresCSRFAndDeletesRecipe(t *testing.T) {
	router, sessions, _, recipes := newTestRouterWithRecipeStore(t)
	token, session, err := sessions.create(&models.Account{ID: 1, Username: "tester"})
	if err != nil {
		t.Fatalf("create authenticated session: %v", err)
	}
	cookie := &http.Cookie{Name: sessionCookieName, Value: token}

	forbidden := submitForm(router, "/recipes/1/delete", cookie, url.Values{"csrf_token": {"invalid"}})
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("delete with invalid CSRF token status = %d, want %d", forbidden.Code, http.StatusForbidden)
	}
	if len(recipes.recipes) != 1 {
		t.Fatal("invalid CSRF token deleted the recipe")
	}

	response := submitForm(router, "/recipes/1/delete", cookie, url.Values{"csrf_token": {session.CSRFToken}})
	if response.Code != http.StatusSeeOther {
		t.Fatalf("valid POST /recipes/1/delete status = %d, want %d", response.Code, http.StatusSeeOther)
	}
	if got := response.Header().Get("Location"); got != "/recipes" {
		t.Errorf("delete redirect = %q, want %q", got, "/recipes")
	}
	if len(recipes.recipes) != 0 {
		t.Errorf("recipe remains after deletion: %+v", recipes.recipes)
	}

	notFound := submitForm(router, "/recipes/1/delete", cookie, url.Values{"csrf_token": {session.CSRFToken}})
	if notFound.Code != http.StatusNotFound {
		t.Errorf("deleting missing recipe status = %d, want %d", notFound.Code, http.StatusNotFound)
	}
}

func TestRecipeDetailsNotFound(t *testing.T) {
	router, sessions, _ := newTestRouter(t)
	token, _, err := sessions.create(&models.Account{ID: 1, Username: "tester"})
	if err != nil {
		t.Fatalf("create authenticated session: %v", err)
	}

	for _, path := range []string{"/recipes/999", "/recipes/0", "/recipes/not-a-number"} {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, path, nil)
			request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want %d", path, response.Code, http.StatusNotFound)
			}
		})
	}
}

func TestRecipeEditLoadsAndSaves(t *testing.T) {
	router, sessions, _, recipes := newTestRouterWithRecipeStore(t)
	token, session, err := sessions.create(&models.Account{ID: 1, Username: "tester"})
	if err != nil {
		t.Fatalf("create authenticated session: %v", err)
	}
	cookie := &http.Cookie{Name: sessionCookieName, Value: token}

	getRequest := httptest.NewRequest(http.MethodGet, "/recipes/1/edit", nil)
	getRequest.AddCookie(cookie)
	getResponse := httptest.NewRecorder()
	router.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("GET /recipes/1/edit status = %d, want %d", getResponse.Code, http.StatusOK)
	}
	for _, content := range []string{
		"Test Soup",
		"A test recipe.",
		`name="servings" type="number" value="4"`,
		`value="1" selected>Flour`,
		"Mix the ingredients.",
		"Add ingredient",
		"Add instruction",
	} {
		if !strings.Contains(getResponse.Body.String(), content) {
			t.Errorf("recipe editor does not contain %q", content)
		}
	}

	postResponse := submitForm(router, "/recipes/1/edit", cookie, url.Values{
		"csrf_token":          {session.CSRFToken},
		"title":               {"Updated Soup"},
		"description":         {"Updated recipe description."},
		"servings":            {"6"},
		"prep_time_minutes":   {"15"},
		"cook_time_minutes":   {"35"},
		"ingredient_id":       {"2"},
		"ingredient_quantity": {"1.250"},
		"unit_id":             {"2"},
		"preparation_note":    {"finely ground"},
		"instruction":         {"Mix the ingredients.", "Bake until ready."},
		"duration_minutes":    {"5", "30"},
	})
	if postResponse.Code != http.StatusSeeOther {
		t.Fatalf("POST /recipes/1/edit status = %d, want %d: %s", postResponse.Code, http.StatusSeeOther, postResponse.Body.String())
	}
	if got := postResponse.Header().Get("Location"); got != "/recipes/1" {
		t.Errorf("successful recipe edit redirect = %q, want %q", got, "/recipes/1")
	}
	if recipe := recipes.recipes[0]; recipe.Title != "Updated Soup" ||
		recipe.Description != "Updated recipe description." ||
		recipe.Servings != 6 ||
		recipe.PrepTimeMinutes != 15 ||
		recipe.CookTimeMinutes != 35 {
		t.Errorf("recipe fields were not updated: %+v", recipe)
	}
	if len(recipes.lastUpdate.Ingredients) != 1 ||
		recipes.lastUpdate.Ingredients[0].IngredientID != 2 ||
		recipes.lastUpdate.Ingredients[0].UnitID != 2 ||
		recipes.lastUpdate.Ingredients[0].Quantity != "1.250" ||
		recipes.lastUpdate.Ingredients[0].PreparationNote != "finely ground" {
		t.Errorf("ingredient update was not parsed correctly: %+v", recipes.lastUpdate.Ingredients)
	}
	if len(recipes.lastUpdate.Instructions) != 2 ||
		recipes.lastUpdate.Instructions[1].Instruction != "Bake until ready." ||
		recipes.lastUpdate.Instructions[1].DurationMinutes != 30 {
		t.Errorf("instruction update was not parsed correctly: %+v", recipes.lastUpdate.Instructions)
	}
}

func TestNewRecipeFormCreatesRecipe(t *testing.T) {
	router, sessions, _, recipes := newTestRouterWithRecipeStore(t)
	token, session, err := sessions.create(&models.Account{ID: 1, Username: "tester"})
	if err != nil {
		t.Fatalf("create authenticated session: %v", err)
	}
	cookie := &http.Cookie{Name: sessionCookieName, Value: token}

	getRequest := httptest.NewRequest(http.MethodGet, "/recipes/new", nil)
	getRequest.AddCookie(cookie)
	getResponse := httptest.NewRecorder()
	router.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("GET /recipes/new status = %d, want %d", getResponse.Code, http.StatusOK)
	}
	for _, content := range []string{
		"New recipe",
		`action="/recipes/new"`,
		"Select ingredient",
		"Flour",
		"Add ingredient",
		"Add instruction",
	} {
		if !strings.Contains(getResponse.Body.String(), content) {
			t.Errorf("new recipe form does not contain %q", content)
		}
	}

	postResponse := submitForm(router, "/recipes/new", cookie, url.Values{
		"csrf_token":          {session.CSRFToken},
		"title":               {"New Bread"},
		"description":         {"A simple loaf."},
		"servings":            {"8"},
		"prep_time_minutes":   {"20"},
		"cook_time_minutes":   {"40"},
		"ingredient_id":       {"1"},
		"ingredient_quantity": {"3.5"},
		"unit_id":             {"1"},
		"preparation_note":    {"sifted"},
		"instruction":         {"Combine ingredients.", "Bake until golden."},
		"duration_minutes":    {"5", "40"},
	})
	if postResponse.Code != http.StatusSeeOther {
		t.Fatalf("POST /recipes/new status = %d, want %d: %s", postResponse.Code, http.StatusSeeOther, postResponse.Body.String())
	}
	if got := postResponse.Header().Get("Location"); got != "/recipes/2" {
		t.Errorf("new recipe redirect = %q, want %q", got, "/recipes/2")
	}
	if len(recipes.recipes) != 2 || recipes.recipes[1].Title != "New Bread" {
		t.Fatalf("new recipe was not created: %+v", recipes.recipes)
	}
	if len(recipes.lastUpdate.Ingredients) != 1 || len(recipes.lastUpdate.Instructions) != 2 {
		t.Errorf("new recipe components were not saved: %+v", recipes.lastUpdate)
	}
}

func TestRecipeEditRequiresAuthentication(t *testing.T) {
	router, _, _ := newTestRouter(t)
	for _, test := range []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/recipes/1/edit"},
		{method: http.MethodGet, path: "/recipes/new"},
		{method: http.MethodPost, path: "/recipes/new"},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
			if response.Code != http.StatusSeeOther {
				t.Fatalf("logged-out %s %s status = %d, want %d", test.method, test.path, response.Code, http.StatusSeeOther)
			}
		})
	}
}

func TestRecipeEditRejectsUnknownIngredient(t *testing.T) {
	router, sessions, _, recipes := newTestRouterWithRecipeStore(t)
	token, session, err := sessions.create(&models.Account{ID: 1, Username: "tester"})
	if err != nil {
		t.Fatalf("create authenticated session: %v", err)
	}
	response := submitForm(router, "/recipes/1/edit", &http.Cookie{Name: sessionCookieName, Value: token}, url.Values{
		"csrf_token":          {session.CSRFToken},
		"title":               {"Soup"},
		"ingredient_id":       {"999"},
		"ingredient_quantity": {""},
		"unit_id":             {""},
		"preparation_note":    {""},
		"instruction":         {""},
		"duration_minutes":    {""},
	})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid ingredient update status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	if !strings.Contains(response.Body.String(), "not an available ingredient") {
		t.Error("invalid ingredient selection was not explained")
	}
	if recipes.lastUpdate.Title != "" {
		t.Error("invalid form submission updated the recipe")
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
