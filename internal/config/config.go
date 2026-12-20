package config

import (
	"os"
	"time"

	"github.com/pkg/errors"
	"gopkg.in/yaml.v3"
)

var Cfg *Config = nil

type Config struct {
	PSQL      *PG       `yaml:"psql"`
	SQLite    SQLite    `yaml:"sqlite"`
	CACHE     *Redis    `yaml:"cache"`
	Token     string    `yaml:"token"`
	Telemetry Telemetry `yaml:"telemetry"`
}

type SQLite struct {
	Path string `yaml:"path"`
}

func SQLitePath(configured string) string {
	if path := os.Getenv("SQLITE_PATH"); path != "" {
		return path
	}
	if configured != "" {
		return configured
	}
	return "data/edu.sqlite3"
}

type Telemetry struct {
	MetricsAddr string `yaml:"metrics_addr"`
	TracesURL   string `yaml:"traces_url"`
}

type Redis struct {
	Addr            string        `yaml:"addr" json:"addr" env:"REDIS_ADDR" env-default:"localhost:6379"`
	Password        string        `yaml:"pass" json:"pass" env:"REDIS_PASSWORD" env-default:""`
	DB              int           `yaml:"db" json:"db" env:"REDIS_DB" env-default:"0"`
	User            string        `yaml:"user" json:"user" env:"REDIS_USER" env-default:""`
	MaxRetries      int           `yaml:"max_retries" json:"max_retries" env:"REDIS_MAX_RETRIES" env-default:"3"`
	DialTimeout     time.Duration `yaml:"dial_timeout" json:"dial_timeout" env:"REDIS_DIAL_TIMEOUT" env-default:"5s"`
	ReadTimeout     time.Duration `yaml:"read_timeout" json:"read_timeout" env:"REDIS_READ_TIMEOUT" env-default:"3s"`
	WriteTimeout    time.Duration `yaml:"write_timeout" json:"write_timeout" env:"REDIS_WRITE_TIMEOUT" env-default:"3s"`
	PoolSize        int           `yaml:"pool_size" json:"pool_size" env:"REDIS_POOL_SIZE" env-default:"10"`
	MinIdleConns    int           `yaml:"min_idle_conns" json:"min_idle_conns" env:"REDIS_MIN_IDLE_CONNS" env-default:"5"`
	MaxIdleConns    int           `yaml:"max_idle_conns" json:"max_idle_conns" env:"REDIS_MAX_IDLE_CONNS" env-default:"10"`
	ConnMaxLifetime time.Duration `yaml:"conn_max_lifetime" json:"conn_max_lifetime" env:"REDIS_CONN_MAX_LIFETIME" env-default:"30m"`
	ConnMaxIdleTime time.Duration `yaml:"conn_max_idle_time" json:"conn_max_idle_time" env:"REDIS_CONN_MAX_IDLE_TIME" env-default:"5m"`

	TTL *RedisTTL `yaml:"ttl" json:"ttl"`
}

type RedisTTL struct {
	Day time.Duration `yaml:"day" json:"day"`
}

const DefaultCacheTTL = 7 * 24 * time.Hour

// GetTTL возвращает срок хранения состояния.
func (r *Redis) GetTTL() time.Duration {
	if r.TTL != nil && r.TTL.Day > 0 {
		return r.TTL.Day
	}

	return DefaultCacheTTL
}

type PG struct {
	Host     string `yaml:"host"`
	Port     string `yaml:"port"`
	User     string `yaml:"user"`
	DBName   string `yaml:"dbname"`
	Password string `yaml:"pass"`
	SSLmode  string `yaml:"sslmode"`
	DebugPG  bool   `yaml:"debug_pg"`
}

const defaultConfigPath = "./etc/config.yml"

func NewCfg() (*Config, error) {
	path := os.Getenv("CONFIG_PATH")
	if path == "" {
		path = defaultConfigPath
	}

	yamlFile, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.Wrap(err, "read file config")
	}

	var config Config

	err = yaml.Unmarshal(yamlFile, &config)
	if err != nil {
		return nil, errors.Wrap(err, "unmarshal")
	}

	config.SQLite.Path = SQLitePath(config.SQLite.Path)

	if config.PSQL != nil {
		if value, ok := os.LookupEnv("POSTGRES_HOST"); ok {
			config.PSQL.Host = value
		}
		if value, ok := os.LookupEnv("POSTGRES_PORT"); ok {
			config.PSQL.Port = value
		}
	}

	if value, ok := os.LookupEnv("REDIS_ADDR"); ok {
		if config.CACHE == nil && value != "" {
			config.CACHE = &Redis{}
		}
		if config.CACHE != nil {
			config.CACHE.Addr = value
		}
	}

	if config.CACHE != nil {
		if value, ok := os.LookupEnv("REDIS_PASSWORD"); ok {
			config.CACHE.Password = value
		}
	}

	if value, ok := os.LookupEnv("TELEMETRY_METRICS_ADDR"); ok {
		config.Telemetry.MetricsAddr = value
	}

	if value, ok := os.LookupEnv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"); ok {
		config.Telemetry.TracesURL = value
	}

	return &config, nil
}

func GetConfig() *Config {
	if Cfg == nil {
		c, err := NewCfg()
		if err != nil {
			panic(err)
		}

		Cfg = c
	}

	return Cfg
}
