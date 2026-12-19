// Package capturedate reads capture dates and edits only independent staging copies.
package capturedate

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/pinn/takesort/internal/classifier"
	"github.com/pinn/takesort/internal/importerr"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var filename = regexp.MustCompile(`(?i)^(?:DJI|CAM)_(\d{14})_`)

// Eligible reports whether the capture date is read from metadata: any photo,
// RAW or video the classifier recognizes.
func Eligible(path string) bool {
	return classifier.IsMedia(path)
}

// Writable reports whether a manual date can be written into the file. It
// matches the formats write knows how to tag; others keep their metadata.
func Writable(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".dng", ".arw", ".mp4", ".mov", ".osv", ".lrf", ".lrv":
		return true
	}
	return false
}
func Location() *time.Location {
	if zone := os.Getenv("TZ"); zone != "" {
		if loc, e := time.LoadLocation(zone); e == nil {
			return loc
		}
	}
	if time.Local != time.UTC {
		return time.Local
	}
	l, err := time.LoadLocation("America/Sao_Paulo")
	if err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}
func Parse(value string) (time.Time, bool) {
	for _, layout := range []string{"2006:01:02 15:04:05.999999999Z07:00", "2006:01:02 15:04:05Z07:00", "2006:01:02 15:04:05.999999999", "2006:01:02 15:04:05", time.RFC3339} {
		if t, e := time.ParseInLocation(layout, value, Location()); e == nil && t.Year() > 1 {
			return t, true
		}
	}
	return time.Time{}, false
}
func FromName(path string) (time.Time, bool) {
	m := filename.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		return time.Time{}, false
	}
	t, e := time.ParseInLocation("20060102150405", m[1], Location())
	return t, e == nil
}

type Metadata struct {
	Date     time.Time
	Make     string
	Model    string
	FileType string
}

func Inspect(ctx context.Context, path string) (Metadata, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, "exiftool", "-j", "-G1", "-s", "-api", "QuickTimeUTC=1", "-DateTimeOriginal", "-CreateDate", "-CreationDate", "-OffsetTimeOriginal", "-FileType", "-Make", "-Model", "-CameraModelName", "-DeviceModelName", "-CreationDateValue", path).Output()
	if e != nil {
		if ctx.Err() != nil {
			e = ctx.Err()
		}
		return Metadata{}, importerr.Wrap(importerr.MetadataRead, e)
	}
	var rows []map[string]any
	if e = json.Unmarshal(b, &rows); e != nil || len(rows) == 0 {
		return Metadata{}, importerr.New(importerr.MetadataInvalid, "metadados inválidos")
	}
	row := rows[0]
	typ, _ := row["File:FileType"].(string)
	result := Metadata{FileType: typ}
	for key, value := range row {
		if strings.HasSuffix(key, ":Make") {
			result.Make, _ = value.(string)
		}
	}
	for _, key := range []string{"IFD0:Model", "Model", "CameraModelName", "ExifIFD:CameraModelName", "XMP-tiff:Model"} {
		if v, ok := row[key].(string); ok && strings.TrimSpace(v) != "" {
			result.Model = strings.TrimSpace(v)
			break
		}
	}
	if result.Model == "" {
		for key, value := range row {
			if strings.HasSuffix(key, ":Model") || strings.HasSuffix(key, ":CameraModelName") || strings.HasSuffix(key, ":DeviceModelName") {
				if v, ok := value.(string); ok && strings.TrimSpace(v) != "" {
					result.Model = strings.TrimSpace(v)
					break
				}
			}
		}
	}
	for _, key := range []string{"ExifIFD:DateTimeOriginal", "XMP-exif:DateTimeOriginal", "Keys:CreationDate", "XML:CreationDateValue", "ExifIFD:CreateDate", "XMP-xmp:CreateDate", "QuickTime:CreateDate"} {
		value, _ := row[key].(string)
		if strings.HasPrefix(key, "ExifIFD:") && len(value) == 19 {
			if offset, ok := row["ExifIFD:OffsetTimeOriginal"].(string); ok {
				value += offset
			}
		}
		if t, ok := Parse(value); ok {
			result.Date = t
			return result, nil
		}
	}
	return result, nil
}
func Read(ctx context.Context, path string) (time.Time, string, error) {
	m, err := Inspect(ctx, path)
	return m.Date, m.FileType, err
}
func IsDJI(path string, m Metadata) bool {
	name := strings.ToUpper(filepath.Base(path))
	return strings.Contains(strings.ToUpper(m.Make), "DJI") || strings.HasPrefix(strings.ToUpper(m.Model), "DJI") || strings.HasPrefix(name, "DJI_") || filename.MatchString(name) && strings.HasPrefix(name, "CAM_") || strings.EqualFold(filepath.Ext(path), ".osv")
}
func Resolved(path string, modified time.Time, m Metadata) (time.Time, string) {
	if IsDJI(path, m) {
		return modified.In(Location()).Truncate(time.Second), "modtime"
	}
	if !m.Date.IsZero() {
		return m.Date, "metadata"
	}
	if t, ok := FromName(path); ok {
		return t, "filename"
	}
	return modified.In(Location()), "modtime"
}
func Resolve(ctx context.Context, path string, modified time.Time) (time.Time, string) {
	m := Metadata{}
	if Eligible(path) {
		m, _ = Inspect(ctx, path)
	}
	return Resolved(path, modified, m)
}
func Manual(day string, previous time.Time, path string) time.Time {
	if previous.IsZero() {
		previous, _ = FromName(path)
	}
	loc := Location()
	if !previous.IsZero() {
		loc = previous.Location()
	}
	t, _ := time.ParseInLocation("2006-01-02", day, loc)
	return time.Date(t.Year(), t.Month(), t.Day(), previous.Hour(), previous.Minute(), previous.Second(), 0, loc)
}

// WriteTo produces an independent edited output without changing the source.
func WriteTo(ctx context.Context, path, output string, date time.Time) error {
	return write(ctx, path, output, date)
}
func write(ctx context.Context, path, output string, date time.Time) error {
	_, typ, e := Read(ctx, path)
	if e != nil {
		return importerr.Wrap(importerr.MetadataRead, e)
	}
	stamp := date.Format("2006:01:02 15:04:05")
	args := []string{"-overwrite_original_in_place", "-P"}
	if output != "" {
		args = []string{"-P", "-o", output}
	}
	switch typ {
	case "JPEG", "DNG", "ARW":
		args = append(args, "-EXIF:DateTimeOriginal="+stamp, "-EXIF:CreateDate="+stamp, "-EXIF:OffsetTimeOriginal="+date.Format("-07:00"), "-XMP-exif:DateTimeOriginal="+date.Format("2006:01:02 15:04:05-07:00"), "-XMP-xmp:CreateDate="+date.Format("2006:01:02 15:04:05-07:00"))
	case "MP4", "MOV":
		args = append(args, "-QuickTime:CreateDate="+date.UTC().Format("2006:01:02 15:04:05"), "-QuickTime:TrackCreateDate="+date.UTC().Format("2006:01:02 15:04:05"), "-QuickTime:MediaCreateDate="+date.UTC().Format("2006:01:02 15:04:05"), "-Keys:CreationDate="+date.Format("2006:01:02 15:04:05-07:00"), "-XMP-exif:DateTimeOriginal="+date.Format("2006:01:02 15:04:05-07:00"))
	default:
		return importerr.Wrap(importerr.MetadataUnsupported, fmt.Errorf("formato %s sem suporte à gravação de data", typ))
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if b, e := exec.CommandContext(ctx, "exiftool", append(args, path)...).CombinedOutput(); e != nil {
		if ctx.Err() != nil {
			e = ctx.Err()
		}
		return importerr.Wrap(importerr.MetadataWrite, fmt.Errorf("ExifTool: %s: %w", strings.TrimSpace(string(b)), e))
	}
	if output != "" {
		path = output
	}
	got, _, e := Read(ctx, path)
	if e != nil || got.IsZero() || !got.Equal(date) {
		return importerr.New(importerr.MetadataMismatch, "data gravada não pôde ser verificada")
	}
	return nil
}
