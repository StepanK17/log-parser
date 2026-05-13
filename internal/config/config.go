package config

import "os"

type Config struct {
	DatabaseURL string
	Port        string
	LogLevel    string
	DataDir     string
}

func Load() Config {
	return Config{
		DatabaseURL: getenv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/log_parser?sslmode=disable"),
		Port:        getenv("PORT", "8080"),
		LogLevel:    getenv("LOG_LEVEL", "info"),
		DataDir:     getenv("DATA_DIR", "data"),
	}
}

func getenv(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}
