package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestHomePage(t *testing.T) {
	router, _, _ := newTestRouter(t)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want %q", got, "text/html; charset=utf-8")
	}
	body := response.Body.String()
	for _, content := range []string{"Recipes worth sharing", "Sign in", "Create account"} {
		if !strings.Contains(body, content) {
			t.Errorf("GET / response does not contain %q", content)
		}
	}
	if strings.Contains(body, "Log out") {
		t.Error("logged-out home page contains a logout button")
	}
}

func TestInitLoadsConfiguration(t *testing.T) {
	root := t.TempDir()
	resourceDir := filepath.Join(root, "resource")
	dataRoot := filepath.Join(root, "data")
	for _, dir := range []string{resourceDir, dataRoot} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create directory: %v", err)
		}
	}

	config := strings.Join([]string{
		fmt.Sprintf("data.rootdir=%s", dataRoot),
		"data.db.host=localhost",
		"data.db.port=3306",
		"data.db.user=test-user",
		"data.db.password=test-password",
	}, "\n")
	if err := os.WriteFile(filepath.Join(resourceDir, "config.properties"), []byte(config), 0o600); err != nil {
		t.Fatalf("write private config: %v", err)
	}

	publicConfig := "data.recipe.version=1.2.3\n"
	if err := os.WriteFile(filepath.Join(dataRoot, "public_config.properties"), []byte(publicConfig), 0o600); err != nil {
		t.Fatalf("write public config: %v", err)
	}

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatalf("change working directory: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(originalDir); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})

	viper.Reset()
	t.Cleanup(viper.Reset)

	Init()

	if DataRoot != dataRoot {
		t.Errorf("DataRoot = %q, want %q", DataRoot, dataRoot)
	}
	if dbHost != "localhost" {
		t.Errorf("dbHost = %q, want %q", dbHost, "localhost")
	}
	if dbPort != "3306" {
		t.Errorf("dbPort = %q, want %q", dbPort, "3306")
	}
	if dbUser != "test-user" {
		t.Errorf("dbUser = %q, want %q", dbUser, "test-user")
	}
	if rVersion != "1.2.3" {
		t.Errorf("rVersion = %q, want %q", rVersion, "1.2.3")
	}
	if GL == nil || GL_File == nil {
		t.Error("Init did not initialize both loggers")
	}
	if _, err := os.Stat(filepath.Join(dataRoot, "Recipe.log")); err != nil {
		t.Errorf("Init did not create the log file: %v", err)
	}
}
