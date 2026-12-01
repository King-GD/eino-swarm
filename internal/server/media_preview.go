package server

import (
	"path/filepath"
	"strings"
)

// Workspace files are untrusted. The preview response may only declare a
// known media type, regardless of OS MIME registrations or file contents.
var workspaceMediaTypes = map[string]string{
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".m4a": "audio/mp4",
	".aac": "audio/aac", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".opus": "audio/ogg", ".flac": "audio/flac",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime",
	".webm": "video/webm", ".ogv": "video/ogg",
}

func workspaceMediaType(name string) string {
	return workspaceMediaTypes[strings.ToLower(filepath.Ext(name))]
}
