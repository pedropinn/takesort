package web

import (
	"context"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestPreviewPairsShareAndInvalidate(t *testing.T) {
	s := service(t)
	raw := add(t, s, "DSC.ARW")
	jpg := add(t, s, "DSC.jPg")
	other := add(t, s, "other/DSC.DNG")
	if raw.PreviewSourceID != jpg.ID || previewKey(raw) != previewKey(jpg) || other.PreviewSourceID != "" {
		t.Fatal("incorrect pairing")
	}
	old := previewKey(raw)
	jpg.Modified = jpg.Modified.Add(time.Second)
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if previewKey(raw) == old || previewKey(raw) != previewKey(jpg) {
		t.Fatal("JPG modification did not invalidate pair")
	}
	jpg.Status = "unstable"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if raw.PreviewSourceID != "" || previewKey(raw) == previewKey(jpg) {
		t.Fatal("unstable JPG used")
	}
	jpg.Status = "missing"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if raw.PreviewSourceID != "" {
		t.Fatal("missing JPG used")
	}
}

func TestPairGeneratesOnceAndFallsBack(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		t.Run(map[bool]string{false: "shared", true: "fallback"}[fallback], func(t *testing.T) {
			s := service(t)
			raw := add(t, s, "DSC.ARW")
			jpg := add(t, s, "DSC.JPG")
			bin := t.TempDir()
			calls := filepath.Join(bin, "calls")
			failure := ""
			if fallback {
				failure = `case "$*" in *DSC.JPG*) exit 1;; esac`
			}
			fakeTool(t, bin, "ffmpeg", `printf x >> '`+calls+`'
`+failure+`
for arg; do out="$arg"; done
printf jpeg > "$out"
`)
			fakeTool(t, bin, "exiftool", `case "$*" in *PreviewImage*) printf embedded;; *) printf 1;; esac`)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			var wg sync.WaitGroup
			errs := make(chan error, 2)
			for _, f := range []File{*raw, *raw} {
				wg.Add(1)
				go func(f File) {
					defer wg.Done()
					_, _, err := s.ensurePreview(context.Background(), f, false)
					errs <- err
				}(f)
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					t.Fatal(err)
				}
			}
			data, _ := os.ReadFile(calls)
			expected := "x"
			if fallback {
				expected = "xx"
			}
			if string(data) != expected {
				t.Fatal("duplicate or absent generation", string(data))
			}
			if !fallback {
				a, _, _ := s.ensurePreview(context.Background(), *raw, false)
				b, _, _ := s.ensurePreview(context.Background(), *jpg, false)
				if a != b {
					t.Fatal("separate cache files")
				}
			}
		})
	}
}

func TestTwoGenerationSlots(t *testing.T) {
	s := service(t)
	a := add(t, s, "a.JPG")
	b := add(t, s, "b.JPG")
	c := add(t, s, "c.JPG")
	bin := t.TempDir()
	release := filepath.Join(bin, "release")
	fakeTool(t, bin, "ffmpeg", `for arg; do out="$arg"; done
touch "$out.started"
while [ ! -f '`+release+`' ]; do sleep 0.01; done
printf jpeg > "$out"
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	for _, f := range []File{*a, *b, *c} {
		wg.Add(1)
		go func(f File) {
			defer wg.Done()
			if _, _, err := s.ensurePreview(ctx, f, false); err != nil {
				t.Error(err)
			}
		}(f)
	}
	defer func() {
		if err := os.WriteFile(release, nil, 0600); err != nil {
			t.Error(err)
		}
		wg.Wait()
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		files, _ := filepath.Glob(filepath.Join(s.data, "previews", "*.started"))
		if len(files) == 2 {
			time.Sleep(40 * time.Millisecond)
			files, _ = filepath.Glob(filepath.Join(s.data, "previews", "*.started"))
			if len(files) != 2 {
				t.Fatal("more than two generators")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("two generators did not run concurrently")
}

func TestRawPreviewScaledAndOriented(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	s := service(t)
	raw := add(t, s, "solo.ARW")
	bin := t.TempDir()
	fixture := filepath.Join(bin, "embedded.jpg")
	out, err := os.Create(fixture)
	if err != nil {
		t.Fatal(err)
	}
	err = jpeg.Encode(out, image.NewRGBA(image.Rect(0, 0, 1200, 800)), nil)
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	fakeTool(t, bin, "exiftool", `case "$*" in *PreviewImage*) cat '`+fixture+`';; *) printf 6;; esac`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	path, _, err := s.ensurePreview(context.Background(), *raw, false)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}()
	dimensions, err := jpeg.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	if dimensions.Width > 480 || dimensions.Height > 320 || dimensions.Width >= dimensions.Height {
		t.Fatal("orientation/size incorrect", dimensions)
	}
}
