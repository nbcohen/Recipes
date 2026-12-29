package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("app:\n  name: recipes\n"), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	config, err := loadConfig(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	if got := config.GetString("app.name"); got != "recipes" {
		t.Errorf("config app.name = %q, want %q", got, "recipes")
	}
}

func TestLoadConfigMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.yaml")
	if _, err := loadConfig(path); err == nil {
		t.Fatal("load config succeeded for a missing file")
	}
}

func TestLoadConfigMalformedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("app: ["), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	if _, err := loadConfig(path); err == nil {
		t.Fatal("load config succeeded for malformed YAML")
	}
}
