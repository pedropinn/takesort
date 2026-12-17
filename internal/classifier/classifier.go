package classifier

import (
	"path/filepath"
	"strings"
)

// FileType represents the classification of a media file.
type FileType int

const (
	Unknown   FileType = iota
	Video              // .mp4
	Proxy              // .lrf, .lrv
	PhotoJPEG          // .jpg
	PhotoRAW           // .dng
	Audio              // .wav
	Trash              // .thm, .srt
)

var extMap = map[string]FileType{
	".mp4":  Video,
	".osv":  Video,
	".lrf":  Proxy,
	".lrv":  Proxy,
	".jpg":  PhotoJPEG,
	".jpeg": PhotoJPEG,
	".dng":  PhotoRAW,
	".arw":  PhotoRAW,
	".wav":  Audio,
	".thm":  Trash,
	".srt":  Trash,
}

// ClassifyInput recognizes contextual camera files in an inbox copy.
func ClassifyInput(filename string) FileType {
	normalized := strings.ToLower(strings.ReplaceAll(filepath.ToSlash(filename), "\\", "/"))
	if strings.Contains("/"+normalized, "/private/m4root/sub/") && strings.EqualFold(filepath.Ext(filename), ".mp4") {
		return Proxy
	}
	if strings.Contains("/"+normalized, "/private/m4root/thmbnl/") {
		return Trash
	}
	return Classify(filename)
}

// Classify returns the FileType based on the extension.
func Classify(filename string) FileType {
	ext := strings.ToLower(filepath.Ext(filename))
	if ft, ok := extMap[ext]; ok {
		return ft
	}
	return Unknown
}
