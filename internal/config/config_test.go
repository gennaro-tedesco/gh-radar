// Package config tests validation and atomic persistence.
// FEATURE: Configuration
package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	want := Default()
	want.RefreshInterval = "60s"
	want.GroupByRepository = true
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("config permissions are too broad: %o", info.Mode().Perm())
	}
}

func TestLoadMissingUsesDefaults(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got != Default() {
		t.Fatalf("got %#v", got)
	}
}

func TestPathUsesXDGConfigHome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/custom/config")
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if path != "/custom/config/gh-radar/config.json" {
		t.Fatalf("path = %q", path)
	}
}

func TestInvalidConfigIsNotSilentlyReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected invalid config error")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{broken" {
		t.Fatal("invalid config was overwritten")
	}
}

func TestCompileExclude(t *testing.T) {
	got, err := CompileExclude("loanlink-api, ^[a-z],$asd,")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].String() != "loanlink-api" || got[1].String() != "^[a-z]" || got[2].String() != "$asd" {
		t.Fatalf("got %v", got)
	}
	if got, err := CompileExclude(""); err != nil || len(got) != 0 {
		t.Fatalf("empty pattern: %v %v", got, err)
	}
	value := Default()
	value.ExcludePattern = "ok,[bad"
	if err := value.Validate(); err == nil {
		t.Fatal("expected invalid regex error")
	}
}

func TestRefreshMinimum(t *testing.T) {
	value := Default()
	value.RefreshInterval = "14s"
	if err := value.Validate(); err == nil {
		t.Fatal("expected minimum refresh validation error")
	}
}
