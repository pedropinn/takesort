// Package layout implements shared, adaptive media organization.
package layout

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pinn/takesort/internal/appdata"
	"github.com/pinn/takesort/internal/classifier"
	"github.com/pinn/takesort/internal/importerr"
)

type Profile struct {
	Photos bool `json:"photos"`
	Videos bool `json:"videos"`
	Audio  bool `json:"audio"`
}

func (p *Profile) Include(kind classifier.FileType) {
	switch kind {
	case classifier.PhotoJPEG, classifier.PhotoRAW:
		p.Photos = true
	case classifier.Video, classifier.Proxy:
		p.Videos = true
	case classifier.Audio:
		p.Audio = true
	}
}
func (p Profile) Folder(kind classifier.FileType) string {
	switch kind {
	case classifier.Video:
		if p.Photos {
			return "videos"
		}
	case classifier.PhotoJPEG:
		if p.Videos {
			return "photo"
		}
	case classifier.PhotoRAW:
		if p.Videos {
			return filepath.Join("photo", "raw")
		}
		return "raw"
	case classifier.Audio:
		if p.Photos || p.Videos {
			return "audio"
		}
	case classifier.Proxy:
		if p.Photos {
			return filepath.Join("videos", "proxy")
		}
		return "proxy"
	}
	return ""
}

type Entry struct {
	ID       string
	Group    string
	Path     string
	Kind     classifier.FileType
	Digest   string
	Identity string
	Size     int64
	Modified int64
}
type Move struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Digest      string `json:"digest"`
	Identity    string `json:"identity,omitempty"`
}
type incoming struct {
	Entry          Entry
	Source         string
	SourceDigest   string
	SourceIdentity string
}
type state struct {
	Incoming *incoming
	Media    string
	Entries  map[string]Entry
	Pending  []Move
}
type Store struct {
	mu                sync.Mutex
	root, inbox, file string

	// cache holds the last catalog read or written, keyed by the file's
	// fingerprint, so repeated calls skip re-reading and re-parsing it.
	cache       *state
	fingerprint string
}

// clone returns a deep copy; callers mutate the state they load.
func (st state) clone() state {
	out := st
	out.Entries = make(map[string]Entry, len(st.Entries))
	for k, v := range st.Entries {
		out.Entries[k] = v
	}
	out.Pending = append([]Move(nil), st.Pending...)
	if st.Incoming != nil {
		in := *st.Incoming
		out.Incoming = &in
	}
	return out
}

// catalogFingerprint changes whenever layout.json is replaced or rewritten.
func catalogFingerprint(info os.FileInfo) string {
	return identity(info) + "/" + strconv.FormatInt(info.Size(), 10) + "/" + strconv.FormatInt(info.ModTime().UnixNano(), 10)
}

func New(root, inbox, data string) *Store {
	root, _ = filepath.Abs(root)
	inbox, _ = filepath.Abs(inbox)
	data, _ = filepath.Abs(data)
	if resolved, e := filepath.EvalSymlinks(root); e == nil {
		root = resolved
	}
	if resolved, e := filepath.EvalSymlinks(inbox); e == nil {
		inbox = resolved
	}
	return &Store{root: root, inbox: inbox, file: filepath.Join(data, "layout.json")}
}
func (s *Store) path(rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", importerr.New(importerr.InvalidPath, "destino absoluto")
	}
	p := filepath.Join(s.root, rel)
	r, err := filepath.Rel(s.root, p)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", importerr.New(importerr.InvalidPath, "destino fora da mídia")
	}
	in, _ := filepath.Rel(s.inbox, p)
	if in == "." || in != ".." && !strings.HasPrefix(in, ".."+string(filepath.Separator)) {
		return "", importerr.New(importerr.InvalidPath, "destino na entrada")
	}
	cur := s.root
	for _, part := range strings.Split(r, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		st, e := os.Lstat(cur)
		if e != nil && !os.IsNotExist(e) {
			return "", e
		}
		if e == nil && st.Mode()&os.ModeSymlink != 0 {
			return "", importerr.New(importerr.InvalidPath, "link simbólico no destino")
		}
	}
	return p, nil
}
func (s *Store) load() (state, error) {
	st := state{Media: s.root, Entries: map[string]Entry{}}
	if err := appdata.Check(s.inbox); err != nil {
		return st, importerr.Wrap(importerr.InvalidPath, err)
	}
	data := filepath.Dir(s.file)
	if err := appdata.Validate(s.root, s.inbox, data); err != nil {
		return st, importerr.Wrap(importerr.InvalidPath, err)
	}
	info, e := os.Stat(s.file)
	if os.IsNotExist(e) {
		s.cache = nil
		return st, nil
	}
	if e != nil {
		return st, importerr.Wrap(importerr.LayoutCatalog, e)
	}
	if s.cache != nil && s.fingerprint == catalogFingerprint(info) {
		return s.cache.clone(), nil
	}
	b, e := os.ReadFile(s.file)
	if e != nil {
		return st, importerr.Wrap(importerr.LayoutCatalog, e)
	}
	if e = json.Unmarshal(b, &st); e != nil {
		return st, importerr.Wrap(importerr.LayoutCatalog, e)
	}
	if st.Media != s.root {
		return st, importerr.New(importerr.LayoutCatalog, "catálogo pertence a outra raiz de mídia")
	}
	if st.Entries == nil {
		st.Entries = map[string]Entry{}
	}
	s.remember(st)
	return st, nil
}

// remember caches st under the current fingerprint of the catalog file.
func (s *Store) remember(st state) {
	info, err := os.Stat(s.file)
	if err != nil {
		s.cache = nil
		return
	}
	cached := st.clone()
	s.cache, s.fingerprint = &cached, catalogFingerprint(info)
}
func (s *Store) save(st state) error {
	if e := os.MkdirAll(filepath.Dir(s.file), 0750); e != nil {
		return importerr.Wrap(importerr.LayoutCatalog, e)
	}
	b, e := json.Marshal(st)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(s.file), ".layout-*")
	if e != nil {
		return importerr.Wrap(importerr.LayoutCatalog, e)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e == nil {
		e = os.Rename(f.Name(), s.file)
	}
	if e == nil {
		var d *os.File
		d, e = os.Open(filepath.Dir(s.file))
		if e == nil {
			e = d.Sync()
			_ = d.Close()
		}
	}
	if e == nil {
		s.remember(st)
	} else {
		s.cache = nil
	}
	return importerr.Wrap(importerr.LayoutCatalog, e)
}
func Hash(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	_, e = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), e
}
func (s *Store) seed(st *state, entries []Entry) {
	for _, v := range entries {
		if _, ok := st.Entries[v.ID]; !ok && v.Digest != "" {
			st.Entries[v.ID] = v
		}
	}
}
func (s *Store) preview(st state, group string, p Profile) (Profile, []Move, error) {
	for _, e := range st.Entries {
		if e.Group == group {
			path, err := s.path(e.Path)
			if err != nil {
				return p, nil, err
			}
			info, err := os.Stat(path)
			if err != nil {
				return p, nil, importerr.Wrap(importerr.LayoutChanged, err)
			}
			if !info.Mode().IsRegular() || (e.Identity != "" && (identity(info) != e.Identity || info.Size() != e.Size || info.ModTime().UnixNano() != e.Modified)) {
				return p, nil, importerr.New(importerr.LayoutChanged, "arquivo registrado mudou: "+e.Path)
			}
			p.Include(e.Kind)
		}
	}
	moves := []Move{}
	for _, e := range st.Entries {
		if e.Group == group {
			dest := filepath.Join(group, p.Folder(e.Kind), filepath.Base(e.Path))
			if dest != e.Path {
				moves = append(moves, Move{ID: e.ID, Source: e.Path, Destination: dest, Digest: e.Digest, Identity: e.Identity})
			}
		}
	}
	sort.Slice(moves, func(i, j int) bool { return moves[i].Source < moves[j].Source })
	targets := map[string]bool{}
	for _, m := range moves {
		dst, err := s.path(m.Destination)
		if err != nil {
			return p, nil, err
		}
		if targets[dst] {
			return p, nil, importerr.New(importerr.LayoutCollision, "colisão na reorganização")
		}
		targets[dst] = true
		if _, err = os.Lstat(dst); err == nil {
			return p, nil, importerr.New(importerr.LayoutCollision, "destino da reorganização já existe: "+m.Destination)
		} else if !os.IsNotExist(err) {
			return p, nil, err
		}
	}
	return p, moves, nil
}
func (s *Store) Preview(group string, p Profile, seeds []Entry) (Profile, []Move, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, e := s.load()
	if e != nil {
		return p, nil, e
	}
	if len(st.Pending) > 0 {
		return p, nil, importerr.New(importerr.LayoutBusy, "reorganização pendente; aguarde ou retome a importação")
	}
	s.seed(&st, seeds)
	return s.preview(st, group, p)
}
func (s *Store) resume(st *state) error {
	for len(st.Pending) > 0 {
		m := st.Pending[0]
		src, e := s.path(m.Source)
		if e != nil {
			return e
		}
		dst, e := s.path(m.Destination)
		if e != nil {
			return e
		}
		_, se := os.Stat(src)
		_, de := os.Stat(dst)
		if se == nil {
			info, statErr := os.Stat(src)
			if statErr != nil || (m.Identity != "" && identity(info) != m.Identity) {
				return importerr.New(importerr.LayoutChanged, "identidade do arquivo registrado mudou: "+m.Source)
			}
			hash, e := Hash(src)
			if e != nil || hash != m.Digest {
				return importerr.New(importerr.LayoutChanged, "arquivo registrado mudou: "+m.Source)
			}
			if de == nil {
				a, _ := os.Stat(src)
				b, _ := os.Stat(dst)
				if !os.SameFile(a, b) {
					return importerr.New(importerr.LayoutCollision, "destino ocupado: "+m.Destination)
				}
			} else {
				if !os.IsNotExist(de) {
					return importerr.Wrap(importerr.LayoutMove, de)
				}
				if e = os.MkdirAll(filepath.Dir(dst), 0750); e != nil {
					return importerr.Wrap(importerr.LayoutMove, e)
				}
				if _, e = s.path(m.Destination); e != nil {
					return e
				}
				if e = os.Link(src, dst); e != nil {
					if e = renameExclusive(src, dst); e != nil {
						return importerr.Wrap(importerr.LayoutMove, e)
					}
				}
			}
			if e = syncDirectory(filepath.Dir(dst)); e != nil {
				return importerr.Wrap(importerr.LayoutMove, e)
			}
			info, err := os.Stat(dst)
			if err != nil || (m.Identity != "" && identity(info) != m.Identity) {
				return importerr.New(importerr.LayoutChanged, "identidade do destino reorganizado mudou")
			}
			sum, err := Hash(dst)
			if err != nil {
				return importerr.Wrap(importerr.LayoutChanged, err)
			}
			if sum != m.Digest {
				return importerr.New(importerr.LayoutChanged, "destino reorganizado divergente: "+m.Destination)
			}
			if e = os.Remove(src); e != nil && !os.IsNotExist(e) {
				return importerr.Wrap(importerr.LayoutMove, e)
			}
		} else if !os.IsNotExist(se) {
			return importerr.Wrap(importerr.LayoutMove, se)
		}
		if e = syncDirectory(filepath.Dir(src)); e != nil {
			return importerr.Wrap(importerr.LayoutMove, e)
		}
		info, statErr := os.Stat(dst)
		if statErr != nil || (m.Identity != "" && identity(info) != m.Identity) {
			return importerr.New(importerr.LayoutChanged, "identidade do destino reorganizado mudou")
		}
		hash, e := Hash(dst)
		if e != nil || hash != m.Digest {
			return importerr.New(importerr.LayoutChanged, "destino reorganizado divergente: "+m.Destination)
		}
		entry := st.Entries[m.ID]
		entry.Path = m.Destination
		if info, e := os.Stat(dst); e == nil {
			entry.Identity = identity(info)
			entry.Size = info.Size()
			entry.Modified = info.ModTime().UnixNano()
		}
		st.Entries[m.ID] = entry
		st.Pending = st.Pending[1:]
		if e = s.save(*st); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) Apply(group string, p Profile, seeds []Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, e := s.load()
	if e != nil {
		return e
	}
	if e = s.resume(&st); e != nil {
		return e
	}
	s.seed(&st, seeds)
	_, moves, e := s.preview(st, group, p)
	if e != nil {
		return e
	}
	for i := range moves {
		m := moves[i]
		src, e := s.path(m.Source)
		if e != nil {
			return e
		}
		info, statErr := os.Stat(src)
		if statErr != nil {
			return importerr.Wrap(importerr.LayoutChanged, statErr)
		}
		if m.Identity != "" && identity(info) != m.Identity {
			return importerr.New(importerr.LayoutChanged, "identidade do arquivo registrado mudou")
		}
		moves[i].Identity = identity(info)
		h, e := Hash(src)
		if e != nil || h != m.Digest {
			return importerr.New(importerr.LayoutChanged, "arquivo registrado mudou: "+m.Source)
		}
	}
	st.Pending = moves
	if e = s.save(st); e != nil {
		return e
	}
	return s.resume(&st)
}
func (s *Store) Register(e Entry) error { return s.register(e, false) }

// Adopt records entries the catalog does not know yet, such as imports made
// before the catalog existed, without verifying them again.
func (s *Store) Adopt(entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.load()
	if err != nil {
		return err
	}
	before := len(st.Entries)
	s.seed(&st, entries)
	if len(st.Entries) == before {
		return nil
	}
	return s.save(st)
}

// RegisterVerified accepts a digest already verified by the import publisher.
func (s *Store) RegisterVerified(e Entry) error { return s.register(e, true) }
func (s *Store) register(e Entry, verified bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.load()
	if err != nil {
		return err
	}
	p, err := s.path(e.Path)
	if err != nil {
		return err
	}
	h := e.Digest
	if !verified || h == "" {
		h, err = Hash(p)
	}
	if err != nil {
		return importerr.Wrap(importerr.LayoutChanged, err)
	}
	if e.Digest != "" && h != e.Digest {
		return importerr.New(importerr.LayoutChanged, "conteúdo importado divergente")
	}
	info, err := os.Stat(p)
	if err != nil {
		return importerr.Wrap(importerr.LayoutChanged, err)
	}
	if verified && e.Modified != 0 && (e.Size != info.Size() || e.Modified != info.ModTime().UnixNano()) {
		return importerr.New(importerr.LayoutChanged, "arquivo mudou após verificação")
	}
	e.Identity = identity(info)
	e.Size = info.Size()
	e.Modified = info.ModTime().UnixNano()
	e.Digest = h
	st.Entries[e.ID] = e
	if st.Incoming != nil && st.Incoming.Entry.ID == e.ID {
		st.Incoming = nil
	}
	return s.save(st)
}
func Revision(moves []Move) string {
	b, _ := json.Marshal(moves)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// LegacyGroup only strips known type suffixes from recorded destinations.
func LegacyGroup(path string, kind classifier.FileType) string {
	dir := filepath.Dir(path)
	suffixes := []string{}
	switch kind {
	case classifier.PhotoRAW:
		suffixes = []string{"photos/raw", "photo/raw", "raw"}
	case classifier.PhotoJPEG:
		suffixes = []string{"photos/jpeg", "photos", "photo"}
	case classifier.Proxy:
		suffixes = []string{"videos/proxy", "proxy"}
	case classifier.Video:
		suffixes = []string{"videos"}
	case classifier.Audio:
		suffixes = []string{"audio"}
	}
	for _, suffix := range suffixes {
		suffix = filepath.FromSlash(suffix)
		if strings.HasSuffix(dir, string(filepath.Separator)+suffix) {
			base := strings.TrimSuffix(dir, string(filepath.Separator)+suffix)
			if legacyDay(base) {
				return base
			}
			return ""
		}
	}
	if legacyDay(dir) {
		return dir
	}
	return ""
}
func legacyDay(dir string) bool {
	day := filepath.Base(dir)
	if len(day) < 10 {
		return false
	}
	date, err := time.Parse("2006-01-02", day[:10])
	return err == nil && filepath.Base(filepath.Dir(dir)) == date.Format("2006")
}
func within(path, root string) bool {
	r, e := filepath.Rel(root, path)
	return e == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

// Warnings reports unowned content without using it to infer a profile or moving it.
func (s *Store) Warnings(group string, seeds []Entry) ([]importerr.Detail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.load()
	if err != nil {
		return nil, err
	}
	s.seed(&st, seeds)
	root, err := s.path(group)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, entry := range st.Entries {
		known[entry.Path] = true
	}
	warnings := []importerr.Detail{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, e := filepath.Rel(s.root, path)
		if e != nil {
			return e
		}
		if d.IsDir() {
			if path != root {
				for _, entry := range st.Entries {
					if entry.Group == rel && entry.Group != group {
						return filepath.SkipDir
					}
				}
			}
			return nil
		}
		if !known[rel] && len(warnings) < 100 {
			warnings = append(warnings, importerr.Details(importerr.New(importerr.LayoutUnregistered, "Preservado sem reorganizar: "+rel))...)
		}
		return nil
	})
	return warnings, importerr.Wrap(importerr.LayoutCatalog, err)
}

func (s *Store) Recover() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, e := s.load()
	if e != nil {
		return e
	}
	if err := s.resume(&st); err != nil {
		return err
	}
	return s.recoverIncoming(&st)
}
func (s *Store) Entries() ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, e := s.load()
	if e != nil {
		return nil, e
	}
	out := []Entry{}
	for _, v := range st.Entries {
		out = append(out, v)
	}
	return out, nil
}

func syncDirectory(path string) error {
	d, e := os.Open(path)
	if e != nil {
		return e
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

func (s *Store) Validate(path string) error { _, e := s.path(path); return e }

// BeginImport records the original kind and verified source before the daemon
// publishes it. Metadata imports register the verified result before unlinking.
func (s *Store) BeginImport(src string, e *Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.load()
	if err != nil {
		return err
	}
	if st.Incoming != nil {
		return importerr.New(importerr.LayoutBusy, "importação anterior requer recuperação")
	}
	if _, err = s.path(e.Path); err != nil {
		return err
	}
	rel, err := filepath.Rel(s.inbox, src)
	if err != nil || !within(src, s.inbox) {
		return importerr.New(importerr.InvalidPath, "origem fora da entrada")
	}
	if err = checkComponents(s.inbox, rel); err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return importerr.Wrap(importerr.SourceStat, err)
	}
	if !info.Mode().IsRegular() {
		return importerr.New(importerr.InvalidPath, "origem não é um arquivo regular")
	}
	sum, err := Hash(src)
	if err != nil {
		return importerr.Wrap(importerr.HashRead, err)
	}
	e.Digest = sum
	e.Size = info.Size()
	e.Modified = info.ModTime().UnixNano()
	st.Incoming = &incoming{Entry: *e, Source: rel, SourceDigest: sum, SourceIdentity: identity(info)}
	return s.save(st)
}
func checkComponents(root, rel string) error {
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return importerr.New(importerr.InvalidPath, "link simbólico na origem")
		}
	}
	return nil
}
func (s *Store) recoverIncoming(st *state) error {
	in := st.Incoming
	if in == nil {
		return nil
	}
	if filepath.IsAbs(in.Source) || !within(filepath.Join(s.inbox, in.Source), s.inbox) {
		return importerr.New(importerr.InvalidPath, "origem inválida no catálogo")
	}
	src := filepath.Join(s.inbox, in.Source)
	dst, err := s.path(in.Entry.Path)
	if err != nil {
		return err
	}
	source, srcErr := os.Lstat(src)
	target, dstErr := os.Lstat(dst)
	if srcErr == nil {
		if err = checkComponents(s.inbox, in.Source); err != nil {
			return err
		}
		sum, err := Hash(src)
		if err != nil || sum != in.SourceDigest || identity(source) != in.SourceIdentity {
			return importerr.New(importerr.LayoutChanged, "origem da importação interrompida mudou: "+in.Source)
		}
		if dstErr == nil && os.SameFile(source, target) {
			// A crash after linking left two names for the same verified original.
			if err = syncDirectory(filepath.Dir(dst)); err != nil {
				return importerr.Wrap(importerr.DirectorySync, err)
			}
			if err = os.Remove(src); err != nil {
				return importerr.Wrap(importerr.SourceRemove, err)
			}
			if err = syncDirectory(filepath.Dir(src)); err != nil {
				return importerr.Wrap(importerr.DirectorySync, err)
			}
			entry := in.Entry
			entry.Identity, entry.Size, entry.Modified = identity(target), target.Size(), target.ModTime().UnixNano()
			st.Entries[entry.ID] = entry
			st.Incoming = nil
			return s.save(*st)
		}
		if !os.IsNotExist(dstErr) {
			return importerr.New(importerr.LayoutChanged, "importação interrompida com destino preservado para revisão: "+in.Entry.Path)
		}
		// Publication never happened: the watcher can safely try the intact source again.
		st.Incoming = nil
		return s.save(*st)
	}
	if !os.IsNotExist(srcErr) {
		return importerr.Wrap(importerr.SourceStat, srcErr)
	}
	if dstErr != nil {
		return importerr.Wrap(importerr.LayoutChanged, dstErr)
	}
	if !target.Mode().IsRegular() {
		return importerr.New(importerr.LayoutChanged, "destino da importação interrompida inválido")
	}
	sum, err := Hash(dst)
	if err != nil || sum != in.SourceDigest {
		return importerr.New(importerr.LayoutChanged, "destino da importação interrompida diverge; preservado para revisão: "+in.Entry.Path)
	}
	entry := in.Entry
	entry.Identity, entry.Size, entry.Modified = identity(target), target.Size(), target.ModTime().UnixNano()
	st.Entries[entry.ID] = entry
	st.Incoming = nil
	return s.save(*st)
}
