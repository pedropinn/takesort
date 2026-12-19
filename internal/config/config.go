package config

import (
	"fmt"
	"github.com/pinn/takesort/internal/appdata"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	defaultWatchDir = "/media/temp"
	defaultMediaDir = "/media"

	defaultDebounceInterval = 2 * time.Second
	defaultDebounceChecks   = 5
	defaultLogLevel         = "info"
	defaultHTTPAddr         = ":8080"
)

var validLogLevels = map[string]bool{
	"debug": true,
	"info":  true,
	"warn":  true,
	"error": true,
}

// Config holds application settings loaded from environment variables.
type Config struct {
	StateDir     string
	WatchDir     string
	MediaDir     string
	ConflictsDir string
	ErrorsDir    string

	DebounceInterval time.Duration
	DebounceChecks   int
	LogLevel         string

	// Web mode only.
	HTTPAddr          string
	PreviewCacheBytes int64         // 0 selects the web default
	DoneRetention     time.Duration // 0 selects the web default; negative keeps forever
}

// Load reads configuration from environment variables and applies defaults.
func Load() (*Config, error) {
	cfg := &Config{
		WatchDir:         defaultWatchDir,
		MediaDir:         defaultMediaDir,
		DebounceInterval: defaultDebounceInterval,
		DebounceChecks:   defaultDebounceChecks,
		LogLevel:         defaultLogLevel,
		HTTPAddr:         defaultHTTPAddr,
	}

	if v := os.Getenv("TAKESORT_WATCH_DIR"); v != "" {
		cfg.WatchDir = v
	}

	if v := os.Getenv("TAKESORT_MEDIA_DIR"); v != "" {
		cfg.MediaDir = v
	}

	cfg.StateDir = appdata.State(cfg.WatchDir)
	if v := os.Getenv("TAKESORT_STATE_DIR"); v != "" {
		cfg.StateDir = v
	}
	cfg.ConflictsDir = filepath.Join(cfg.WatchDir, "conflicts")
	cfg.ErrorsDir = filepath.Join(cfg.WatchDir, "conflicts", "errors")

	if v := os.Getenv("TAKESORT_DEBOUNCE_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, fmt.Errorf("invalid TAKESORT_DEBOUNCE_INTERVAL %q: %w", v, err)
		}
		if d <= 0 {
			return nil, fmt.Errorf("invalid TAKESORT_DEBOUNCE_INTERVAL %q: must be positive", v)
		}
		cfg.DebounceInterval = d
	}

	if v := os.Getenv("TAKESORT_DEBOUNCE_CHECKS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("invalid TAKESORT_DEBOUNCE_CHECKS %q: %w", v, err)
		}
		if n < 1 {
			return nil, fmt.Errorf("invalid TAKESORT_DEBOUNCE_CHECKS %q: must be >= 1", v)
		}
		cfg.DebounceChecks = n
	}

	if v := os.Getenv("TAKESORT_LOG_LEVEL"); v != "" {
		if !validLogLevels[v] {
			return nil, fmt.Errorf("invalid TAKESORT_LOG_LEVEL %q: must be one of debug, info, warn, error", v)
		}
		cfg.LogLevel = v
	}

	if v := os.Getenv("TAKESORT_HTTP_ADDR"); v != "" {
		cfg.HTTPAddr = v
	}

	if v := os.Getenv("TAKESORT_PREVIEW_CACHE_BYTES"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("invalid TAKESORT_PREVIEW_CACHE_BYTES %q: must be a positive byte count", v)
		}
		cfg.PreviewCacheBytes = n
	}

	if v := os.Getenv("TAKESORT_DONE_RETENTION"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, fmt.Errorf("invalid TAKESORT_DONE_RETENTION %q: %w", v, err)
		}
		if d == 0 {
			d = -1 // "0s" means never forget, matching an explicit opt-out
		}
		cfg.DoneRetention = d
	}

	return cfg, nil
}
