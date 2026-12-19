package classifier

import (
	"path/filepath"
	"strings"
)

// FileType represents the classification of a media file.
type FileType int

const (
	Unknown   FileType = iota
	Video              // .mp4, .mov, .insv, ...
	Proxy              // .lrf, .lrv
	PhotoJPEG          // .jpg, .heic, .png, ... (any non-RAW photo)
	PhotoRAW           // .dng, .arw, .cr3, .nef, ...
	Audio              // .wav
	Trash              // .thm, .srt
)

var extMap = map[string]FileType{
	// Video, including 360 cameras and pro/consumer camcorders.
	".mp4": Video, ".osv": Video, ".mov": Video, ".m4v": Video, ".avi": Video,
	".mkv": Video, ".mts": Video, ".m2ts": Video, ".mxf": Video, ".3gp": Video,
	".insv": Video, ".360": Video,
	// Low-resolution proxies written next to the original.
	".lrf": Proxy, ".lrv": Proxy,
	// Processed photos.
	".jpg": PhotoJPEG, ".jpeg": PhotoJPEG, ".heic": PhotoJPEG, ".heif": PhotoJPEG,
	".png": PhotoJPEG, ".tif": PhotoJPEG, ".tiff": PhotoJPEG, ".webp": PhotoJPEG,
	".insp": PhotoJPEG,
	// Camera RAW.
	".dng": PhotoRAW, ".arw": PhotoRAW, ".cr2": PhotoRAW, ".cr3": PhotoRAW,
	".nef": PhotoRAW, ".raf": PhotoRAW, ".orf": PhotoRAW, ".rw2": PhotoRAW,
	".pef": PhotoRAW, ".srw": PhotoRAW, ".gpr": PhotoRAW,
	".wav": Audio,
	".thm": Trash, ".srt": Trash,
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

// IsMedia reports whether filename is a photo, RAW or video (proxies included).
func IsMedia(filename string) bool {
	switch Classify(filename) {
	case Video, Proxy, PhotoJPEG, PhotoRAW:
		return true
	}
	return false
}
