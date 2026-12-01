package capturedate

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestDates(t *testing.T) {
	name := "CAM_20261119105342_0077_D.JPG"
	got, ok := FromName(name)
	if !ok || got.Format("2006-01-02 15:04:05") != "2026-11-19 10:53:42" {
		t.Fatal(got)
	}
	if _, ok = FromName("CAM_20261119255342_0077_D.JPG"); ok {
		t.Fatal("invalid hour accepted")
	}
	manual := Manual("2025-02-03", got, name)
	if manual.Format("2006-01-02 15:04:05") != "2025-02-03 10:53:42" {
		t.Fatal(manual)
	}
	if Manual("2025-02-03", time.Time{}, "other.jpg").Hour() != 0 {
		t.Fatal("invented hour")
	}
	if _, ok := Parse("0000:00:00 00:00:00"); ok {
		t.Fatal("zero date accepted")
	}
}
func TestRealJPEG(t *testing.T) {
	if _, e := exec.LookPath("exiftool"); e != nil {
		t.Skip("ExifTool required")
	}
	root := t.TempDir()
	src := filepath.Join(root, "CAM_20261119105342_0077_D.JPG")
	f, e := os.Create(src)
	if e != nil {
		t.Fatal(e)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.White)
	if e = jpeg.Encode(f, img, nil); e != nil {
		t.Fatal(e)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	stamp, source := Resolve(ctx, src, time.Now())
	if source != "modtime" {
		t.Fatal(source)
	}
	original, _ := os.ReadFile(src)
	dst := filepath.Join(root, "out", "capture.jpg")
	warning, e := Import(ctx, src, dst, stamp)
	if e != nil || warning != "" {
		t.Fatalf("%s %v", warning, e)
	}
	got, _, e := Read(ctx, dst)
	if e != nil || !got.Equal(stamp) {
		t.Fatal(got, e)
	}
	if _, e = os.Stat(src); !os.IsNotExist(e) {
		t.Fatal("source retained")
	}
	after, _ := os.Open(dst)
	decoded, e := jpeg.Decode(after)
	if err := after.Close(); err != nil {
		t.Fatal(err)
	}
	if e != nil {
		t.Fatal(e)
	}
	before, e := jpeg.Decode(bytes.NewReader(original))
	if e != nil {
		t.Fatal(e)
	}
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			if color.RGBAModel.Convert(before.At(x, y)) != color.RGBAModel.Convert(decoded.At(x, y)) {
				t.Fatal("pixels changed")
			}
		}
	}
	updated := Manual("2024-01-02", stamp, dst)
	if e = Write(ctx, dst, updated); e != nil {
		t.Fatal(e)
	}
	resolved, source := Resolve(ctx, dst, time.Now())
	if source != "metadata" || !resolved.Equal(updated) {
		t.Fatal(resolved, source)
	}
}
func TestUnsupportedFallback(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "bad.JPG")
	data := []byte("unsupported bytes")
	if err := os.WriteFile(src, data, 0600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(root, "out.jpg")
	warning, e := Import(context.Background(), src, dst, time.Now())
	if e != nil || warning == "" {
		t.Fatal(warning, e)
	}
	got, _ := os.ReadFile(dst)
	if string(got) != string(data) {
		t.Fatal("changed fallback bytes")
	}
	if err := os.WriteFile(src, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, e = Import(context.Background(), src, dst, time.Now()); e == nil {
		t.Fatal("overwrote destination")
	}
	if _, e = os.Stat(src); e != nil {
		t.Fatal("lost source")
	}
}

func TestRealVideo(t *testing.T) {
	if _, e := exec.LookPath("exiftool"); e != nil {
		t.Skip("ExifTool required")
	}
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("FFmpeg required")
	}
	root := t.TempDir()
	src := filepath.Join(root, "CAM_20261119235959_0001_D.mp4")
	if b, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=16x16:rate=1", "-t", "1", "-c:v", "mpeg4", src).CombinedOutput(); e != nil {
		t.Fatalf("%s %v", b, e)
	}
	payload := func(path string) string {
		t.Helper()
		b, e := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:v", "-c", "copy", "-f", "hash", "-").Output()
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	before := payload(src)
	stamp, _ := FromName(src)
	dst := filepath.Join(root, "out.mp4")
	w, e := Import(context.Background(), src, dst, stamp)
	if e != nil || w != "" {
		t.Fatal(w, e)
	}
	if payload(dst) != before {
		t.Fatal("video payload changed")
	}
	got, _, e := Read(context.Background(), dst)
	if e != nil || !got.Equal(stamp) {
		t.Fatal(got, e)
	}
}

func TestRealDNG(t *testing.T) {
	if _, e := exec.LookPath("exiftool"); e != nil {
		t.Skip("ExifTool required")
	}
	// Minimal uncompressed grayscale DNG, with a distinct four-byte pixel strip.
	tags := [][4]uint32{{256, 4, 1, 2}, {257, 4, 1, 2}, {258, 3, 1, 8}, {259, 3, 1, 1}, {262, 3, 1, 1}, {273, 4, 1, 146}, {277, 3, 1, 1}, {278, 4, 1, 2}, {279, 4, 1, 4}, {284, 3, 1, 1}, {50706, 1, 4, 0x401}}
	data := make([]byte, 150)
	copy(data, []byte{'I', 'I', 42, 0, 8, 0, 0, 0})
	binary.LittleEndian.PutUint16(data[8:], uint16(len(tags)))
	for i, tag := range tags {
		offset := 10 + 12*i
		binary.LittleEndian.PutUint16(data[offset:], uint16(tag[0]))
		binary.LittleEndian.PutUint16(data[offset+2:], uint16(tag[1]))
		binary.LittleEndian.PutUint32(data[offset+4:], tag[2])
		binary.LittleEndian.PutUint32(data[offset+8:], tag[3])
	}
	copy(data[146:], []byte{17, 69, 131, 243})
	path := filepath.Join(t.TempDir(), "photo.dng")
	if e := os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	stamp, _ := FromName("CAM_20261119105342_0001_D.dng")
	if e := Write(context.Background(), path, stamp); e != nil {
		t.Fatal(e)
	}
	got, typ, e := Read(context.Background(), path)
	if e != nil || typ != "DNG" || !got.Equal(stamp) {
		t.Fatal(got, typ, e)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Contains(after, []byte{17, 69, 131, 243}) {
		t.Fatal("RAW strip changed")
	}
}

func TestDJIModifiedDatePriority(t *testing.T) {
	modified := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		m    Metadata
	}{
		{"DJI_20200101000000_1.MP4", Metadata{}}, {"clip.MP4", Metadata{Make: "DJI", Date: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)}},
	} {
		got, source := Resolved(c.name, modified, c.m)
		if source != "modtime" || !got.Equal(modified) {
			t.Fatal(got, source)
		}
	}
	got, source := Resolved("sony.JPG", modified, Metadata{Date: modified.Add(-time.Hour)})
	if source != "metadata" || !got.Equal(modified.Add(-time.Hour)) {
		t.Fatal(got, source)
	}
}
