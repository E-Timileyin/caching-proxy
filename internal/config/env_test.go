package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvFileMissingFileIsNotAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.env")

	if err := LoadEnvFile(path); err != nil {
		t.Fatalf("LoadEnvFile() = %v, want nil", err)
	}
}

func TestLoadEnvFileSetsVariables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.env")

	content := "# Upstream Configuration\nUPSTREAM_URL=http://loaded.example\nPORT=9090\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	// @info - t.Setenv registers cleanup with the original value; unset so the file can set it
	t.Setenv("UPSTREAM_URL", "")
	os.Unsetenv("UPSTREAM_URL")
	t.Setenv("PORT", "")
	os.Unsetenv("PORT")

	if err := LoadEnvFile(path); err != nil {
		t.Fatalf("LoadEnvFile() = %v, want nil", err)
	}

	if got := os.Getenv("UPSTREAM_URL"); got != "http://loaded.example" {
		t.Fatalf("UPSTREAM_URL = %q, want %q", got, "http://loaded.example")
	}

	if got := os.Getenv("PORT"); got != "9090" {
		t.Fatalf("PORT = %q, want %q", got, "9090")
	}
}

func TestLoadEnvFileDoesNotOverrideRealEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.env")

	if err := os.WriteFile(path, []byte("PORT=9090\n"), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	t.Setenv("PORT", "1111")

	if err := LoadEnvFile(path); err != nil {
		t.Fatalf("LoadEnvFile() = %v, want nil", err)
	}

	if got := os.Getenv("PORT"); got != "1111" {
		t.Fatalf("PORT = %q, want %q (real environment must win)", got, "1111")
	}
}

func TestLoadEnvFileReportsMalformedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.env")

	if err := os.WriteFile(path, []byte("example.com# Logging\nLOG_LEVEL=info\n"), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	if err := LoadEnvFile(path); err == nil {
		t.Fatal("LoadEnvFile() = nil, want a parse error")
	}
}
