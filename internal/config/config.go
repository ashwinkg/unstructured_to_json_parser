package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime configuration loaded from environment variables.
type Config struct {
	Addr            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	MaxBodyBytes    int64
	MaxInputBytes   int64
	RateLimitPerMin int
	LogLevel        string

	// LLM settings (never exposed to browser)
	DefaultProvider  string
	GeminiAPIKey     string
	GeminiBaseURL    string
	GeminiModel      string
	OpenAIAPIKey     string
	OpenAIBaseURL    string
	OpenAIModel      string
	OllamaBaseURL    string
	OllamaModel      string
	LLMTimeout       time.Duration
	LLMMaxRetries    int
	ExtractMaxRepair int

	// Storage
	DBPath string
}

// Load reads configuration from environment variables with safe defaults.
func Load() Config {
	geminiKey := firstNonEmpty(os.Getenv("GEMINI_API_KEY"), os.Getenv("ANTIGRAVITY_API_KEY"))
	geminiBase := firstNonEmpty(os.Getenv("GEMINI_BASE_URL"), os.Getenv("ANTIGRAVITY_API_BASE_URL"), "https://generativelanguage.googleapis.com/v1beta")

	return Config{
		Addr:             envString("JSONFORGE_ADDR", ":8080"),
		ReadTimeout:      envDuration("JSONFORGE_READ_TIMEOUT", 30*time.Second),
		WriteTimeout:     envDuration("JSONFORGE_WRITE_TIMEOUT", 120*time.Second),
		IdleTimeout:      envDuration("JSONFORGE_IDLE_TIMEOUT", 60*time.Second),
		MaxBodyBytes:     envInt64("JSONFORGE_MAX_BODY_BYTES", 5*1024*1024),   // 5 MB for toolkit/uploads
		MaxInputBytes:    envInt64("JSONFORGE_MAX_INPUT_BYTES", 100*1024),     // 100 KB default for LLM input
		RateLimitPerMin:  envInt("JSONFORGE_RATE_LIMIT_PER_MIN", 120),
		LogLevel:         envString("JSONFORGE_LOG_LEVEL", "info"),
		DefaultProvider:  strings.ToLower(envString("JSONFORGE_LLM_PROVIDER", "gemini")),
		GeminiAPIKey:     geminiKey,
		GeminiBaseURL:    strings.TrimRight(geminiBase, "/"),
		GeminiModel:      envString("GEMINI_MODEL", "gemini-2.5-flash"),
		OpenAIAPIKey:     os.Getenv("OPENAI_API_KEY"),
		OpenAIBaseURL:    strings.TrimRight(envString("OPENAI_BASE_URL", "https://api.openai.com/v1"), "/"),
		OpenAIModel:      envString("OPENAI_MODEL", "gpt-4o-mini"),
		OllamaBaseURL:    strings.TrimRight(envString("OLLAMA_BASE_URL", "http://localhost:11434"), "/"),
		OllamaModel:      envString("OLLAMA_MODEL", "llama3.1"),
		LLMTimeout:       envDuration("JSONFORGE_LLM_TIMEOUT", 60*time.Second),
		LLMMaxRetries:    envInt("JSONFORGE_LLM_MAX_RETRIES", 3),
		ExtractMaxRepair: envInt("JSONFORGE_EXTRACT_MAX_REPAIR", 2),
		DBPath:           envString("JSONFORGE_DB_PATH", "jsonforge.db"),
	}
}

func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func envInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}
