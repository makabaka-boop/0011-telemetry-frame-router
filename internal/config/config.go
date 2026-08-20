package config

import (
	"os"
	"strconv"
)

type Config struct {
	HTTPAddr  string
	TCPAddr   string
	DBURL     string
	StaticDir string
	LogLevel  string
}

func Load() Config {
	return Config{
		HTTPAddr:  getenv("HTTP_ADDR", ":8080"),
		TCPAddr:   getenv("TCP_ADDR", ":9000"),
		DBURL:     getenv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/telemetry?sslmode=disable"),
		StaticDir: getenv("STATIC_DIR", "web"),
		LogLevel:  getenv("LOG_LEVEL", "info"),
	}
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// IntEnv parses an integer environment variable with a default.
func IntEnv(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
