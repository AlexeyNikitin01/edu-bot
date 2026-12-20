package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewCfg(t *testing.T) {
	tests := []struct {
		name        string
		override    bool
		wantHost    string
		wantPort    string
		wantRedis   string
		wantRedisPW string
	}{
		{"настройки из файла", false, "localhost", "1212", "localhost:6379", "example"},
		{"переопределения контейнера", true, "db", "5432", "redis:6379", "override"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yml")

			const sample = "psql:\n  host: localhost\n  port: '1212'\ncache:\n  addr: localhost:6379\n  pass: example\n"
			if err := os.WriteFile(path, []byte(sample), 0600); err != nil {
				t.Fatal(err)
			}

			t.Setenv("CONFIG_PATH", path)

			for key, value := range map[string]string{
				"POSTGRES_HOST": tt.wantHost, "POSTGRES_PORT": tt.wantPort,
				"REDIS_ADDR": tt.wantRedis, "REDIS_PASSWORD": tt.wantRedisPW,
			} {
				t.Setenv(key, value)

				if !tt.override {
					if err := os.Unsetenv(key); err != nil {
						t.Fatal(err)
					}
				}
			}

			cfg, err := NewCfg()
			if err != nil {
				t.Fatal(err)
			}

			if cfg.PSQL.Host != tt.wantHost || cfg.PSQL.Port != tt.wantPort ||
				cfg.CACHE.Addr != tt.wantRedis || cfg.CACHE.Password != tt.wantRedisPW {
				t.Fatal("использованы неверные параметры подключения")
			}
		})
	}
}

func TestSQLiteConfigWithoutCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte("sqlite:\n  path: test.sqlite3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_PATH", path)
	t.Setenv("SQLITE_PATH", "")
	t.Setenv("REDIS_ADDR", "")

	cfg, err := NewCfg()
	if err != nil || cfg.CACHE != nil || cfg.SQLite.Path != "test.sqlite3" {
		t.Fatalf("SQLite-only config: %+v, %v", cfg, err)
	}

	t.Setenv("REDIS_ADDR", "127.0.0.1:6379")
	cfg, err = NewCfg()
	if err != nil || cfg.CACHE == nil || cfg.CACHE.Addr != "127.0.0.1:6379" {
		t.Fatalf("explicit Redis config: %+v, %v", cfg, err)
	}
}
