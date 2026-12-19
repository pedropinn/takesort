package web

import (
	"errors"

	"github.com/pinn/takesort/internal/fsutil"
)

// The media root may contain the inbox, but published files must never land
// inside it (or replace an ancestor). safePath also rejects symlink traversal.
func (s *Service) destinationPath(relative string) (string, error) {
	path, err := safePath(s.media, relative)
	if err != nil {
		return "", err
	}
	if fsutil.Within(path, s.input) || fsutil.Within(s.input, path) {
		return "", errors.New("destino não pode estar dentro da entrada nem substituí-la")
	}
	return path, nil
}
