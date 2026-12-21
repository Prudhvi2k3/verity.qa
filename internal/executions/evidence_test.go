package executions

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestLocalEvidenceStorage_SaveAndResolve(t *testing.T) {
	store, err := NewLocalEvidenceStorage(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalEvidenceStorage failed: %v", err)
	}

	// Valid text/log upload with traversal filename gets sanitized.
	key, safeName, mime, size, err := store.Save("../../logs/failure.log", strings.NewReader("stack trace line 1"))
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if safeName != "failure.log" {
		t.Errorf("expected sanitized filename 'failure.log', got %q", safeName)
	}
	if size != int64(len("stack trace line 1")) {
		t.Errorf("unexpected size: %d", size)
	}
	if mime == "" || key == "" {
		t.Errorf("expected non-empty mime and key")
	}

	fullPath, err := store.ResolvePath(key)
	if err != nil {
		t.Fatalf("ResolvePath failed: %v", err)
	}
	if _, err := os.Stat(fullPath); err != nil {
		t.Fatalf("expected file on disk at %s: %v", fullPath, err)
	}

	// Unsupported extension is rejected.
	if _, _, _, _, err := store.Save("payload.exe", strings.NewReader("mz")); !errors.Is(err, ErrUnsupportedFileType) {
		t.Errorf("expected ErrUnsupportedFileType, got %v", err)
	}

	// Oversized file (> 10 MB) is rejected.
	tooBig := bytes.Repeat([]byte("a"), MaxEvidenceBytes+5)
	if _, _, _, _, err := store.Save("big.txt", bytes.NewReader(tooBig)); !errors.Is(err, ErrFileTooLarge) {
		t.Errorf("expected ErrFileTooLarge, got %v", err)
	}

	// Path traversal in ResolvePath is blocked.
	for _, bad := range []string{"../etc/passwd", "/etc/passwd", "sub/file.txt", ".."} {
		if _, err := store.ResolvePath(bad); !errors.Is(err, ErrInvalidStoragePath) {
			t.Errorf("expected ErrInvalidStoragePath for %q, got %v", bad, err)
		}
	}
}
