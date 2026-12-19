package mover_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pinn/takesort/internal/mover"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMoveFile_VideoMovedToDateDir(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	require.NoError(t, os.MkdirAll(srcDir, 0o755))

	srcFile := filepath.Join(srcDir, "clip.mp4")
	require.NoError(t, os.WriteFile(srcFile, []byte("video content"), 0o644))

	destDir := filepath.Join(mediaDir, "2026", "2026-03-15")

	err := mover.MoveFile(srcFile, destDir)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(destDir, "clip.mp4"))
	assert.NoFileExists(t, srcFile)
}

func TestMoveFile_PhotoJPEGMovedToRoot(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	require.NoError(t, os.MkdirAll(srcDir, 0o755))

	srcFile := filepath.Join(srcDir, "photo.jpg")
	require.NoError(t, os.WriteFile(srcFile, []byte("jpeg data"), 0o644))

	destDir := filepath.Join(mediaDir, "2026", "2026-03-15")

	err := mover.MoveFile(srcFile, destDir)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(destDir, "photo.jpg"))
	assert.NoFileExists(t, srcFile)
}

func TestMoveFile_PhotoRAWMovedToRaw(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	require.NoError(t, os.MkdirAll(srcDir, 0o755))

	srcFile := filepath.Join(srcDir, "photo.dng")
	require.NoError(t, os.WriteFile(srcFile, []byte("raw data"), 0o644))

	destDir := filepath.Join(mediaDir, "2026", "2026-03-15", "raw")

	err := mover.MoveFile(srcFile, destDir)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(destDir, "photo.dng"))
	assert.NoFileExists(t, srcFile)
}

func TestMoveFile_AudioMovedToRoot(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	require.NoError(t, os.MkdirAll(srcDir, 0o755))

	srcFile := filepath.Join(srcDir, "sound.wav")
	require.NoError(t, os.WriteFile(srcFile, []byte("wav data"), 0o644))

	destDir := filepath.Join(mediaDir, "2026", "2026-03-15")

	err := mover.MoveFile(srcFile, destDir)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(destDir, "sound.wav"))
	assert.NoFileExists(t, srcFile)
}

func TestMoveFile_CreatesDirectoryAutomatically(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	require.NoError(t, os.MkdirAll(srcDir, 0o755))

	srcFile := filepath.Join(srcDir, "clip.mp4")
	require.NoError(t, os.WriteFile(srcFile, []byte("video content"), 0o644))

	destDir := filepath.Join(mediaDir, "2026", "2026-03-15")

	// destDir does not exist yet
	assert.NoDirExists(t, destDir)

	err := mover.MoveFile(srcFile, destDir)

	require.NoError(t, err)
	assert.DirExists(t, destDir)
	assert.FileExists(t, filepath.Join(destDir, "clip.mp4"))
}

func TestExclusivePublicationPreservesConflict(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source", "clip.mp4")
	dest := filepath.Join(root, "dest")
	require.NoError(t, os.MkdirAll(filepath.Dir(src), 0750))
	require.NoError(t, os.MkdirAll(dest, 0750))
	require.NoError(t, os.WriteFile(src, []byte("original"), 0640))
	target := filepath.Join(dest, "clip.mp4")
	require.NoError(t, os.WriteFile(target, []byte("foreign"), 0640))
	require.Error(t, mover.MoveFile(src, dest))
	original, err := os.ReadFile(src)
	require.NoError(t, err)
	assert.Equal(t, "original", string(original))
	existing, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "foreign", string(existing))
}
