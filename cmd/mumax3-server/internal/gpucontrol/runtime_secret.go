package gpucontrol

import (
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"strings"
)

var errPrivateCredential = errors.New("coordination credential must be a private regular file containing one canonical 256-bit token")

// ReadCoordinationCredential never embeds the token, file contents or OS
// diagnostic in its errors. It does not generate or provision credentials.
// A single optional LF or CRLF is permitted for an editor-created token file.
func ReadCoordinationCredential(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errPrivateCredential
	}
	f, err := openPrivateCredential(filepath.Clean(path))
	if err != nil {
		return "", errPrivateCredential
	}
	raw, err := io.ReadAll(io.LimitReader(f, 67))
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return "", errPrivateCredential
	}
	value := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	// Only permit exactly one LF or CRLF, never a bare CR or whitespace.
	if string(raw) != value && string(raw) != value+"\n" && string(raw) != value+"\r\n" {
		return "", errPrivateCredential
	}
	b, err := hex.DecodeString(value)
	if err != nil || len(b) != 32 || hex.EncodeToString(b) != value {
		return "", errPrivateCredential
	}
	return value, nil
}
