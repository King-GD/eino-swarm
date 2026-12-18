package backup

import (
	"archive/zip"
	"encoding/base64"
	"io"
	"path/filepath"
	"strings"
)

// Keep the v1 limits and the raw ZIP path rules. Only use v2 for a tree
// that cannot be represented by v1. Both formats check every entry's ratio.
const (
	maxExtendedEntries = 4_000_000
	maxExtendedBytes   = int64(512 << 30)
	maxManifestBytes   = int64(1 << 30)
	maxConfigBytes     = int64(64 << 20)
	encodedFilesPrefix = "encoded-files/"
)

// A colon or backslash is a literal Unix filename byte. Give such paths
// a separate namespace so a literal escape sequence never becomes an alias.
func archiveFileName(rel string) string {
	if strings.ContainsAny(rel, ":\\") {
		return encodedFilesPrefix + base64.RawURLEncoding.EncodeToString([]byte(rel))
	}
	return filesPrefix + rel
}

func archiveFilePath(name string) (string, error) {
	rel, plain := strings.CutPrefix(name, filesPrefix)
	if !plain {
		encoded, ok := strings.CutPrefix(name, encodedFilesPrefix)
		if !ok {
			return "", invalidf("unexpected entry %s", name)
		}
		raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
		if err != nil || archiveFileName(string(raw)) != name {
			return "", invalidf("encoded file name")
		}
		rel = string(raw)
	}
	// Localize checks every component and refuses names the destination
	// would interpret as separators, device names or alternate streams.
	local, err := filepath.Localize(rel)
	if err != nil || local == "." {
		return "", invalidf("path %q cannot be restored on this system", rel)
	}
	return local, nil
}

func excessiveRatio(size, compressed uint64) bool {
	return size > uint64(zipBombMinUncompressed) && (compressed == 0 || size/compressed > maxCompressRatio)
}

// Probe only until the compressed prefix alone is long enough for the
// entire file. Repetitive inputs that would fail the reader's bomb check
// use Store. The probe uses the same compressor as the archive.
func archiveMethod(source io.ReaderAt, size int64) uint16 {
	if size <= zipBombMinUncompressed {
		return zip.Deflate
	}
	var count copyCounter
	count.w = io.Discard
	probe := zip.NewWriter(&count)
	header := &zip.FileHeader{Name: "probe", Method: zip.Deflate}
	w, _ := probe.CreateHeader(header)
	r := io.NewSectionReader(source, 0, size)
	_ = probe.Flush()
	count.n = 0
	for count.n <= size/maxCompressRatio {
		if _, err := io.CopyN(w, r, progressStride); err != nil {
			break
		}
	}
	_ = probe.Close()
	if excessiveRatio(uint64(size), header.CompressedSize64) {
		return zip.Store
	}
	return zip.Deflate
}

func checkWrittenArchive(path string, format int) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()
	extended, err := validateHeaders(r.File)
	if err == nil && extended && format != extendedFormat {
		return invalidf("archive grew beyond format limits")
	}
	return err
}
