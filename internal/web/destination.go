package web

import "errors"

// The media root may contain the inbox, but published files must never land
// inside it (or replace an ancestor). safePath also rejects symlink traversal.
func (s *Service) destinationPath(relative string) (string, error) {
	path, err := safePath(s.media, relative)
	if err != nil {
		return "", err
	}
	if inside(path, s.input) || inside(s.input, path) {
		return "", errors.New("destino não pode estar dentro da entrada nem substituí-la")
	}
	return path, nil
}
