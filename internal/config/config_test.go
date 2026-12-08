package config

import (
	"strings"
	"testing"
	"time"
)

// envFrom turns a map into a getenv function, so tests never touch the real environment.
func envFrom(m map[string]string) func(string) string {
	return func(key string) string { return m[key] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{"DATABASE_URL": "postgres://localhost/bidbox"}))
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}

	want := Config{
		DatabaseURL:       "postgres://localhost/bidbox",
		HTTPAddr:          ":8080",
		LogFormat:         LogFormatText,
		ShutdownTimeout:   10 * time.Second,
		Extractor:         ExtractorFake,
		MaxDocumentBytes:  1 << 20,
		WorkerConcurrency: 2,
	}
	if cfg != want {
		t.Errorf("Load defaults:\n got  %+v\n want %+v", cfg, want)
	}
}

func TestLoadAnthropic(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{
		"DATABASE_URL":              "postgres://localhost/bidbox",
		"HTTP_ADDR":                 "127.0.0.1:9000",
		"LOG_FORMAT":                "json",
		"SHUTDOWN_TIMEOUT":          "30s",
		"EXTRACTOR":                 "anthropic",
		"ANTHROPIC_API_KEY":         "test-key",
		"ANTHROPIC_MODEL":           "test-model",
		"LLM_INPUT_PRICE_PER_MTOK":  "3",
		"LLM_OUTPUT_PRICE_PER_MTOK": "15.5",
		"LLM_DAILY_BUDGET_USD":      "2.50",
		"MAX_DOCUMENT_BYTES":        "50000",
		"WORKER_CONCURRENCY":        "4",
	}))
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}

	want := Config{
		DatabaseURL:        "postgres://localhost/bidbox",
		HTTPAddr:           "127.0.0.1:9000",
		LogFormat:          LogFormatJSON,
		ShutdownTimeout:    30 * time.Second,
		Extractor:          ExtractorAnthropic,
		AnthropicAPIKey:    "test-key",
		AnthropicModel:     "test-model",
		InputPricePerMTok:  3,
		OutputPricePerMTok: 15.5,
		DailyBudgetUSD:     2.5,
		MaxDocumentBytes:   50000,
		WorkerConcurrency:  4,
	}
	if cfg != want {
		t.Errorf("Load:\n got  %+v\n want %+v", cfg, want)
	}
}

func TestLoadErrors(t *testing.T) {
	// base returns a valid environment with the given overrides applied.
	base := func(overrides map[string]string) map[string]string {
		env := map[string]string{"DATABASE_URL": "postgres://localhost/bidbox"}
		for k, v := range overrides {
			env[k] = v
		}
		return env
	}

	tests := []struct {
		name     string
		env      map[string]string
		wantErrs []string // substrings that must all appear in the error
	}{
		{
			name:     "missing database url",
			env:      map[string]string{},
			wantErrs: []string{"DATABASE_URL is required"},
		},
		{
			name:     "unknown log format",
			env:      base(map[string]string{"LOG_FORMAT": "xml"}),
			wantErrs: []string{"LOG_FORMAT"},
		},
		{
			name:     "unknown extractor",
			env:      base(map[string]string{"EXTRACTOR": "openai"}),
			wantErrs: []string{"EXTRACTOR"},
		},
		{
			name:     "worker concurrency not a number",
			env:      base(map[string]string{"WORKER_CONCURRENCY": "many"}),
			wantErrs: []string{"WORKER_CONCURRENCY", "not an integer"},
		},
		{
			name:     "worker concurrency zero",
			env:      base(map[string]string{"WORKER_CONCURRENCY": "0"}),
			wantErrs: []string{"WORKER_CONCURRENCY must be at least 1"},
		},
		{
			name:     "negative max document bytes",
			env:      base(map[string]string{"MAX_DOCUMENT_BYTES": "-1"}),
			wantErrs: []string{"MAX_DOCUMENT_BYTES must be positive"},
		},
		{
			name:     "shutdown timeout without unit",
			env:      base(map[string]string{"SHUTDOWN_TIMEOUT": "10"}),
			wantErrs: []string{"SHUTDOWN_TIMEOUT", "not a duration"},
		},
		{
			name:     "negative price",
			env:      base(map[string]string{"LLM_INPUT_PRICE_PER_MTOK": "-1"}),
			wantErrs: []string{"must not be negative"},
		},
		{
			name:     "price not a number",
			env:      base(map[string]string{"LLM_OUTPUT_PRICE_PER_MTOK": "cheap"}),
			wantErrs: []string{"LLM_OUTPUT_PRICE_PER_MTOK", "not a number"},
		},
		{
			name: "anthropic without key, model, prices or budget reports all of them",
			env:  base(map[string]string{"EXTRACTOR": "anthropic"}),
			wantErrs: []string{
				"ANTHROPIC_API_KEY is required",
				"ANTHROPIC_MODEL is required",
				"LLM_INPUT_PRICE_PER_MTOK and LLM_OUTPUT_PRICE_PER_MTOK must be positive",
				"LLM_DAILY_BUDGET_USD must be positive",
			},
		},
		{
			name: "several unrelated problems reported together",
			env: map[string]string{
				"LOG_FORMAT":         "xml",
				"WORKER_CONCURRENCY": "0",
			},
			wantErrs: []string{"DATABASE_URL", "LOG_FORMAT", "WORKER_CONCURRENCY"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(envFrom(tt.env))
			if err == nil {
				t.Fatal("Load: expected an error, got nil")
			}
			for _, want := range tt.wantErrs {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestLoadErrorDoesNotLeakAPIKey(t *testing.T) {
	const secret = "sk-very-secret-value"
	_, err := Load(envFrom(map[string]string{
		"DATABASE_URL":      "postgres://localhost/bidbox",
		"EXTRACTOR":         "anthropic",
		"ANTHROPIC_API_KEY": secret,
		// model, prices and budget missing on purpose
	}))
	if err == nil {
		t.Fatal("Load: expected an error, got nil")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error message contains the API key: %q", err)
	}
}
