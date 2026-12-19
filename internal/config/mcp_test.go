package config

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPLoadConfig(t *testing.T) {
	token := strings.Repeat("a", 64)
	digest := strings.Repeat("0", 64)
	valid := "credentials:\n  - learner_id: \"42\"\n    token_sha256: " + digest + "\n"

	for _, tt := range []struct {
		name, token, database, yaml string
		want                        error
	}{
		{"valid", token, "test.sqlite3", valid, nil},
		{"missing token", "", "test.sqlite3", valid, ErrMCPAccessToken},
		{"invalid token", strings.Repeat("Z", 64), "test.sqlite3", valid, ErrMCPAccessToken},
		{"default SQLite file", token, "", valid, nil},
		{"missing file", token, "test.sqlite3", "", errMCPFile},
		{"empty list", token, "test.sqlite3", "credentials: []\n", errMCPCredentials},
		{"invalid learner", token, "test.sqlite3", strings.Replace(valid, "42", "-1", 1), errMCPCredentials},
		{"digest format", token, "test.sqlite3", strings.Replace(valid, digest, "value", 1), errMCPCredentials},
		{"duplicate digest", token, "test.sqlite3", valid + "  - learner_id: 43\n    token_sha256: " + digest + "\n", errMCPCredentials},
		{"unknown field", token, "test.sqlite3", valid + "extra: true\n", errMCPCredentials},
		{"second YAML document", token, "test.sqlite3", valid + "---\n{}\n", errMCPCredentials},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "credentials.yml")
			if tt.yaml != "" {
				if err := os.WriteFile(file, []byte(tt.yaml), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			t.Setenv("MCP_ACCESS_TOKEN", tt.token)
			t.Setenv("SQLITE_PATH", tt.database)
			t.Setenv("MCP_CREDENTIALS_FILE", file)

			cfg, err := LoadMCP()
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}

			if tt.want == nil && (cfg.DatabasePath != SQLitePath("") || cfg.TokenDigest != sha256.Sum256([]byte(token)) ||
				len(cfg.Credentials) != 1 || cfg.Credentials[0].LearnerID != 42 || cfg.Credentials[0].TokenDigest != [32]byte{}) {
				t.Fatal("loaded configuration does not match the fixture")
			}
		})
	}
}
