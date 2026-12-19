package web

// resultDigest is the digest of the published content: the edited output when a
// legacy import changed metadata, otherwise the original.
func (f *File) resultDigest() string {
	if f.OutputDigest != "" {
		return f.OutputDigest
	}
	return f.Digest
}
