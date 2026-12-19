package config_test

import (
	"testing"
	"time"

	"github.com/pinn/takesort/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoad_DefaultValues(t *testing.T) {
	t.Setenv("TAKESORT_DEBOUNCE_INTERVAL", "")
	t.Setenv("TAKESORT_DEBOUNCE_CHECKS", "")
	t.Setenv("TAKESORT_LOG_LEVEL", "")
	t.Setenv("TAKESORT_STATE_DIR", "")
	t.Setenv("TAKESORT_WATCH_DIR", "")
	t.Setenv("TAKESORT_MEDIA_DIR", "")

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, "/media/temp", cfg.WatchDir)
	assert.Equal(t, "/media", cfg.MediaDir)
	assert.Equal(t, "/media/temp/app/state", cfg.StateDir)
	assert.Equal(t, "/media/temp/conflicts", cfg.ConflictsDir)
	assert.Equal(t, "/media/temp/conflicts/errors", cfg.ErrorsDir)
	assert.Equal(t, 2*time.Second, cfg.DebounceInterval)
	assert.Equal(t, 5, cfg.DebounceChecks)
	assert.Equal(t, "info", cfg.LogLevel)
}

func TestLoad_CustomPaths(t *testing.T) {
	t.Setenv("TAKESORT_WATCH_DIR", "/media/temp")
	t.Setenv("TAKESORT_MEDIA_DIR", "/media")

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, "/media/temp", cfg.WatchDir)
	assert.Equal(t, "/media", cfg.MediaDir)
	assert.Equal(t, "/media/temp/conflicts", cfg.ConflictsDir)
	assert.Equal(t, "/media/temp/conflicts/errors", cfg.ErrorsDir)
}

func TestLoad_CustomEnvValues(t *testing.T) {
	t.Setenv("TAKESORT_DEBOUNCE_INTERVAL", "5s")
	t.Setenv("TAKESORT_LOG_LEVEL", "debug")

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, 5*time.Second, cfg.DebounceInterval)
	assert.Equal(t, "debug", cfg.LogLevel)
}

func TestLoad_InvalidDebounceInterval(t *testing.T) {
	t.Setenv("TAKESORT_DEBOUNCE_INTERVAL", "abc")

	_, err := config.Load()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "TAKESORT_DEBOUNCE_INTERVAL")
}

func TestLoad_CustomDebounceChecks(t *testing.T) {
	t.Setenv("TAKESORT_DEBOUNCE_CHECKS", "8")

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, 8, cfg.DebounceChecks)
}

func TestLoad_InvalidDebounceChecks_Zero(t *testing.T) {
	t.Setenv("TAKESORT_DEBOUNCE_CHECKS", "0")

	_, err := config.Load()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "TAKESORT_DEBOUNCE_CHECKS")
}

func TestLoad_InvalidDebounceChecks_Negative(t *testing.T) {
	t.Setenv("TAKESORT_DEBOUNCE_CHECKS", "-1")

	_, err := config.Load()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "TAKESORT_DEBOUNCE_CHECKS")
}

func TestLoad_InvalidDebounceChecks_NonNumeric(t *testing.T) {
	t.Setenv("TAKESORT_DEBOUNCE_CHECKS", "abc")

	_, err := config.Load()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "TAKESORT_DEBOUNCE_CHECKS")
}

func TestStateFollowsCustomInbox(t *testing.T) {
	t.Setenv("TAKESORT_WATCH_DIR", "/custom/input")
	t.Setenv("TAKESORT_STATE_DIR", "")
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "/custom/input/app/state", cfg.StateDir)
	t.Setenv("TAKESORT_STATE_DIR", "/legacy/state")
	cfg, err = config.Load()
	require.NoError(t, err)
	assert.Equal(t, "/legacy/state", cfg.StateDir)
}

func TestLoad_WebSettings(t *testing.T) {
	t.Setenv("TAKESORT_HTTP_ADDR", "")
	t.Setenv("TAKESORT_PREVIEW_CACHE_BYTES", "")
	t.Setenv("TAKESORT_DONE_RETENTION", "")
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, ":8080", cfg.HTTPAddr)
	assert.Zero(t, cfg.PreviewCacheBytes)
	assert.Zero(t, cfg.DoneRetention)

	t.Setenv("TAKESORT_HTTP_ADDR", "127.0.0.1:9000")
	t.Setenv("TAKESORT_PREVIEW_CACHE_BYTES", "1048576")
	t.Setenv("TAKESORT_DONE_RETENTION", "72h")
	cfg, err = config.Load()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:9000", cfg.HTTPAddr)
	assert.Equal(t, int64(1048576), cfg.PreviewCacheBytes)
	assert.Equal(t, 72*time.Hour, cfg.DoneRetention)

	t.Setenv("TAKESORT_DONE_RETENTION", "0")
	cfg, err = config.Load()
	require.NoError(t, err)
	assert.Negative(t, cfg.DoneRetention, "0 keeps history forever")
}

func TestLoad_InvalidWebSettings(t *testing.T) {
	for key, value := range map[string]string{
		"TAKESORT_PREVIEW_CACHE_BYTES": "-1",
		"TAKESORT_DONE_RETENTION":      "soon",
	} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			_, err := config.Load()
			assert.Error(t, err)
		})
	}
}
