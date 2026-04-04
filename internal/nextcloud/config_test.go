package nextcloud

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── DefaultConfigPath ──

func TestDefaultConfigPath_ReturnsDefaultWhenEnvNotSet(t *testing.T) {
	// Arrange
	t.Setenv("NEXTCLOUD_MCP_CONFIG", "")

	// Act
	path := DefaultConfigPath()

	// Assert
	if path == "" {
		t.Error("expected non-empty path")
	}
	// Should be inside a .config directory
	if !strings.Contains(path, "nextcloud-mcp") {
		t.Errorf("expected path to contain 'nextcloud-mcp', got %q", path)
	}
	if !strings.HasSuffix(path, "config.json") {
		t.Errorf("expected path to end with 'config.json', got %q", path)
	}
}

func TestDefaultConfigPath_ReturnsEnvVarWhenSet(t *testing.T) {
	// Arrange
	expected := "/custom/path/to/config.json"
	t.Setenv("NEXTCLOUD_MCP_CONFIG", expected)

	// Act
	path := DefaultConfigPath()

	// Assert
	if path != expected {
		t.Errorf("expected %q, got %q", expected, path)
	}
}

// ── LoadConfig ──

func TestLoadConfig_ReturnsEmptyConfigForNonExistentFile(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	nonExistentPath := filepath.Join(dir, "does-not-exist.json")

	// Act
	cfg, err := LoadConfig(nonExistentPath)

	// Assert
	if err != nil {
		t.Fatalf("expected no error for non-existent file, got: %v", err)
	}
	if cfg == nil {
		t.Fatal("expected non-nil config")
	}
	if cfg.DefaultInstance != "" {
		t.Errorf("expected empty DefaultInstance, got %q", cfg.DefaultInstance)
	}
	if cfg.Instances == nil {
		t.Error("expected Instances map to be initialized (non-nil)")
	}
	if len(cfg.Instances) != 0 {
		t.Errorf("expected 0 instances, got %d", len(cfg.Instances))
	}
}

func TestLoadConfig_LoadsValidJsonFile(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	data := `{
		"default_instance": "home",
		"instances": {
			"home": {
				"host": "https://cloud.example.com",
				"username": "alice",
				"password": "secret",
				"insecure": false
			}
		}
	}`
	if err := os.WriteFile(configPath, []byte(data), 0600); err != nil {
		t.Fatalf("failed to write test config: %v", err)
	}

	// Act
	cfg, err := LoadConfig(configPath)

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DefaultInstance != "home" {
		t.Errorf("expected DefaultInstance 'home', got %q", cfg.DefaultInstance)
	}
	if len(cfg.Instances) != 1 {
		t.Fatalf("expected 1 instance, got %d", len(cfg.Instances))
	}
	inst, ok := cfg.Instances["home"]
	if !ok {
		t.Fatal("expected 'home' instance to exist")
	}
	if inst.Host != "https://cloud.example.com" {
		t.Errorf("expected host 'https://cloud.example.com', got %q", inst.Host)
	}
	if inst.Username != "alice" {
		t.Errorf("expected username 'alice', got %q", inst.Username)
	}
	if inst.Password != "secret" {
		t.Errorf("expected password 'secret', got %q", inst.Password)
	}
}

func TestLoadConfig_ReturnsErrorForInvalidJson(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, []byte(`{not valid json`), 0600); err != nil {
		t.Fatalf("failed to write test config: %v", err)
	}

	// Act
	cfg, err := LoadConfig(configPath)

	// Assert
	if err == nil {
		t.Error("expected error for invalid JSON, got nil")
	}
	if cfg != nil {
		t.Error("expected nil config on error")
	}
}

// ── SaveConfig ──

func TestSaveConfig_RoundtripPreservesAllFields(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	configPath := filepath.Join(dir, "sub", "config.json")
	original := &Config{
		DefaultInstance: "work",
		Instances: map[string]InstanceConfig{
			"work": {
				Host:     "https://nc.work.example.com",
				Username: "bob",
				Password: "p@ssword!",
				Insecure: false,
			},
			"dev": {
				Host:     "http://localhost:8080",
				Username: "admin",
				Password: "admin",
				Insecure: true,
			},
		},
	}

	// Act
	err := SaveConfig(configPath, original)
	if err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	loaded, err := LoadConfig(configPath)

	// Assert
	if err != nil {
		t.Fatalf("LoadConfig after save failed: %v", err)
	}
	if loaded.DefaultInstance != original.DefaultInstance {
		t.Errorf("expected DefaultInstance %q, got %q", original.DefaultInstance, loaded.DefaultInstance)
	}
	if len(loaded.Instances) != 2 {
		t.Fatalf("expected 2 instances, got %d", len(loaded.Instances))
	}
	work := loaded.Instances["work"]
	if work.Host != "https://nc.work.example.com" {
		t.Errorf("expected work host, got %q", work.Host)
	}
	if work.Password != "p@ssword!" {
		t.Errorf("expected work password, got %q", work.Password)
	}
	dev := loaded.Instances["dev"]
	if !dev.Insecure {
		t.Error("expected dev instance to have Insecure=true")
	}
}

func TestSaveConfig_CreatesIntermediateDirectories(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	// deeply nested path that does not yet exist
	configPath := filepath.Join(dir, "a", "b", "c", "config.json")
	cfg := &Config{Instances: make(map[string]InstanceConfig)}

	// Act
	err := SaveConfig(configPath, cfg)

	// Assert
	if err != nil {
		t.Fatalf("expected no error when creating intermediate dirs, got: %v", err)
	}
	if _, statErr := os.Stat(configPath); statErr != nil {
		t.Errorf("expected file to exist at %s: %v", configPath, statErr)
	}
}

func TestSaveConfig_WritesValidJson(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	cfg := &Config{
		DefaultInstance: "test",
		Instances: map[string]InstanceConfig{
			"test": {Host: "https://nc.test.com", Username: "u", Password: "p"},
		},
	}

	// Act
	if err := SaveConfig(configPath, cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to read saved file: %v", err)
	}

	// Assert — file must parse as valid JSON
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Errorf("saved file is not valid JSON: %v", err)
	}
}

// ── Config.AddInstance ──

func TestAddInstance_AddsInstanceToMap(t *testing.T) {
	// Arrange
	cfg := &Config{Instances: make(map[string]InstanceConfig)}
	inst := InstanceConfig{Host: "https://cloud.example.com", Username: "alice", Password: "pw"}

	// Act
	cfg.AddInstance("personal", inst)

	// Assert
	if _, ok := cfg.Instances["personal"]; !ok {
		t.Error("expected 'personal' instance to exist after AddInstance")
	}
	if cfg.Instances["personal"].Host != "https://cloud.example.com" {
		t.Errorf("expected host to be preserved, got %q", cfg.Instances["personal"].Host)
	}
}

func TestAddInstance_FirstInstanceBecomesDefault(t *testing.T) {
	// Arrange
	cfg := &Config{Instances: make(map[string]InstanceConfig)}
	inst := InstanceConfig{Host: "https://first.example.com", Username: "u", Password: "p"}

	// Act
	cfg.AddInstance("first", inst)

	// Assert
	if cfg.DefaultInstance != "first" {
		t.Errorf("expected DefaultInstance to be 'first', got %q", cfg.DefaultInstance)
	}
}

func TestAddInstance_SubsequentInstanceDoesNotOverrideDefault(t *testing.T) {
	// Arrange
	cfg := &Config{Instances: make(map[string]InstanceConfig)}
	cfg.AddInstance("first", InstanceConfig{Host: "https://first.example.com", Username: "u", Password: "p"})

	// Act
	cfg.AddInstance("second", InstanceConfig{Host: "https://second.example.com", Username: "v", Password: "q"})

	// Assert
	if cfg.DefaultInstance != "first" {
		t.Errorf("expected DefaultInstance to remain 'first', got %q", cfg.DefaultInstance)
	}
}

// ── Config.RemoveInstance ──

func TestRemoveInstance_RemovesExistingInstance(t *testing.T) {
	// Arrange
	cfg := &Config{Instances: make(map[string]InstanceConfig)}
	cfg.AddInstance("keep", InstanceConfig{Host: "https://keep.example.com", Username: "u", Password: "p"})
	cfg.AddInstance("drop", InstanceConfig{Host: "https://drop.example.com", Username: "v", Password: "q"})

	// Act
	err := cfg.RemoveInstance("drop")

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := cfg.Instances["drop"]; ok {
		t.Error("expected 'drop' instance to be removed")
	}
	if _, ok := cfg.Instances["keep"]; !ok {
		t.Error("expected 'keep' instance to remain")
	}
}

func TestRemoveInstance_ReturnsErrorForNonExistentInstance(t *testing.T) {
	// Arrange
	cfg := &Config{Instances: make(map[string]InstanceConfig)}

	// Act
	err := cfg.RemoveInstance("ghost")

	// Assert
	if err == nil {
		t.Error("expected error when removing non-existent instance")
	}
}

func TestRemoveInstance_ClearsDefaultWhenDefaultIsRemoved(t *testing.T) {
	// Arrange
	cfg := &Config{Instances: make(map[string]InstanceConfig)}
	cfg.AddInstance("only", InstanceConfig{Host: "https://example.com", Username: "u", Password: "p"})
	// "only" is now the default

	// Act
	err := cfg.RemoveInstance("only")

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.Instances) != 0 {
		t.Errorf("expected 0 instances, got %d", len(cfg.Instances))
	}
	// DefaultInstance must be cleared or reassigned to an existing instance
	if cfg.DefaultInstance == "only" {
		t.Error("expected DefaultInstance to be cleared after removing the default instance")
	}
}

func TestRemoveInstance_ReassignsDefaultToRemainingInstance(t *testing.T) {
	// Arrange
	cfg := &Config{
		DefaultInstance: "a",
		Instances:       make(map[string]InstanceConfig),
	}
	cfg.Instances["a"] = InstanceConfig{Host: "https://a.example.com", Username: "ua", Password: "pa"}
	cfg.Instances["b"] = InstanceConfig{Host: "https://b.example.com", Username: "ub", Password: "pb"}

	// Act
	err := cfg.RemoveInstance("a")

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The default must now point to "b" (the only remaining instance)
	if cfg.DefaultInstance != "b" {
		t.Errorf("expected DefaultInstance to be reassigned to 'b', got %q", cfg.DefaultInstance)
	}
}

// ── Config.SetDefault ──

func TestSetDefault_SetsDefaultToExistingInstance(t *testing.T) {
	// Arrange
	cfg := &Config{Instances: make(map[string]InstanceConfig)}
	cfg.AddInstance("first", InstanceConfig{Host: "https://first.example.com", Username: "u", Password: "p"})
	cfg.AddInstance("second", InstanceConfig{Host: "https://second.example.com", Username: "v", Password: "q"})
	// "first" is default after AddInstance calls

	// Act
	err := cfg.SetDefault("second")

	// Assert
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DefaultInstance != "second" {
		t.Errorf("expected DefaultInstance 'second', got %q", cfg.DefaultInstance)
	}
}

func TestSetDefault_ReturnsErrorForNonExistentInstance(t *testing.T) {
	// Arrange
	cfg := &Config{Instances: make(map[string]InstanceConfig)}
	cfg.AddInstance("existing", InstanceConfig{Host: "https://example.com", Username: "u", Password: "p"})

	// Act
	err := cfg.SetDefault("nonexistent")

	// Assert
	if err == nil {
		t.Error("expected error when setting default to non-existent instance")
	}
	// Default must not have changed
	if cfg.DefaultInstance != "existing" {
		t.Errorf("expected DefaultInstance to remain 'existing', got %q", cfg.DefaultInstance)
	}
}
