// Package config loads and validates application settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Extractor names accepted in EXTRACTOR.
const (
	ExtractorAnthropic = "anthropic"
	ExtractorFake      = "fake"
)

// Log formats accepted in LOG_FORMAT.
const (
	LogFormatText = "text"
	LogFormatJSON = "json"
)

// Config holds every setting the service needs. It is built once at startup by Load
// and passed explicitly to the parts of the program that need it.
type Config struct {
	DatabaseURL     string
	HTTPAddr        string
	LogFormat       string
	ShutdownTimeout time.Duration

	Extractor          string
	AnthropicAPIKey    string
	AnthropicModel     string
	InputPricePerMTok  float64 // USD per million input tokens
	OutputPricePerMTok float64 // USD per million output tokens
	DailyBudgetUSD     float64

	MaxDocumentBytes  int64
	WorkerConcurrency int
}

// Load reads the configuration through getenv (normally os.Getenv) and validates it.
// An empty variable counts as unset. All problems are reported together in one error,
// so a misconfigured start shows everything that needs fixing at once.
func Load(getenv func(string) string) (Config, error) {
	l := &loader{getenv: getenv}

	cfg := Config{
		DatabaseURL:     l.str("DATABASE_URL", ""),
		HTTPAddr:        l.str("HTTP_ADDR", ":8080"),
		LogFormat:       l.str("LOG_FORMAT", LogFormatText),
		ShutdownTimeout: l.duration("SHUTDOWN_TIMEOUT", 10*time.Second),

		Extractor:          l.str("EXTRACTOR", ExtractorFake),
		AnthropicAPIKey:    l.str("ANTHROPIC_API_KEY", ""),
		AnthropicModel:     l.str("ANTHROPIC_MODEL", ""),
		InputPricePerMTok:  l.float("LLM_INPUT_PRICE_PER_MTOK", 0),
		OutputPricePerMTok: l.float("LLM_OUTPUT_PRICE_PER_MTOK", 0),
		DailyBudgetUSD:     l.float("LLM_DAILY_BUDGET_USD", 0),

		MaxDocumentBytes:  int64(l.int("MAX_DOCUMENT_BYTES", 1<<20)),
		WorkerConcurrency: l.int("WORKER_CONCURRENCY", 2),
	}

	errs := l.errs
	errs = append(errs, cfg.validate()...)
	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid config:\n%w", errors.Join(errs...))
	}
	return cfg, nil
}

// validate checks rules between fields. Parse errors were already collected by the loader.
// Messages never include the API key value.
func (c Config) validate() []error {
	var errs []error

	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if c.LogFormat != LogFormatText && c.LogFormat != LogFormatJSON {
		errs = append(errs, fmt.Errorf("LOG_FORMAT must be %q or %q, got %q", LogFormatText, LogFormatJSON, c.LogFormat))
	}
	if c.ShutdownTimeout <= 0 {
		errs = append(errs, errors.New("SHUTDOWN_TIMEOUT must be positive"))
	}
	if c.MaxDocumentBytes <= 0 {
		errs = append(errs, errors.New("MAX_DOCUMENT_BYTES must be positive"))
	}
	if c.WorkerConcurrency < 1 {
		errs = append(errs, errors.New("WORKER_CONCURRENCY must be at least 1"))
	}
	if c.InputPricePerMTok < 0 || c.OutputPricePerMTok < 0 || c.DailyBudgetUSD < 0 {
		errs = append(errs, errors.New("LLM prices and LLM_DAILY_BUDGET_USD must not be negative"))
	}

	switch c.Extractor {
	case ExtractorFake:
		// The fake extractor needs no key, model or prices.
	case ExtractorAnthropic:
		if c.AnthropicAPIKey == "" {
			errs = append(errs, errors.New("ANTHROPIC_API_KEY is required when EXTRACTOR=anthropic"))
		}
		if c.AnthropicModel == "" {
			errs = append(errs, errors.New("ANTHROPIC_MODEL is required when EXTRACTOR=anthropic"))
		}
		if c.InputPricePerMTok <= 0 || c.OutputPricePerMTok <= 0 {
			errs = append(errs, errors.New("LLM_INPUT_PRICE_PER_MTOK and LLM_OUTPUT_PRICE_PER_MTOK must be positive when EXTRACTOR=anthropic"))
		}
		if c.DailyBudgetUSD <= 0 {
			errs = append(errs, errors.New("LLM_DAILY_BUDGET_USD must be positive when EXTRACTOR=anthropic"))
		}
	default:
		errs = append(errs, fmt.Errorf("EXTRACTOR must be %q or %q, got %q", ExtractorAnthropic, ExtractorFake, c.Extractor))
	}

	return errs
}

// loader reads typed values from the environment and remembers every parse error,
// so Load can keep going and report all of them at the end.
type loader struct {
	getenv func(string) string
	errs   []error
}

func (l *loader) str(key, def string) string {
	if v := l.getenv(key); v != "" {
		return v
	}
	return def
}

func (l *loader) int(key string, def int) int {
	v := l.getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not an integer", key, v))
		return def
	}
	return n
}

func (l *loader) float(key string, def float64) float64 {
	v := l.getenv(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not a number", key, v))
		return def
	}
	return f
}

func (l *loader) duration(key string, def time.Duration) time.Duration {
	v := l.getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not a duration (examples: 10s, 1m)", key, v))
		return def
	}
	return d
}
