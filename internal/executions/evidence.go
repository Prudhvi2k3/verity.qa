package executions

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const MaxEvidenceBytes = 50 << 20 // 50 MB

var (
	ErrUnsupportedFileType = errors.New("unsupported file type; allowed: png, jpg, gif, webp, mp4, webm, mov, ogg, m4v, pdf, txt, log, csv, json, md")
	ErrFileTooLarge        = errors.New("file exceeds the 50 MB size limit")
	ErrInvalidStoragePath  = errors.New("invalid evidence storage path")
)

var allowedExtensions = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
	".mp4":  true,
	".webm": true,
	".mov":  true,
	".ogg":  true,
	".m4v":  true,
	".pdf":  true,
	".txt":  true,
	".log":  true,
	".csv":  true,
	".json": true,
	".md":   true,
}

// LocalEvidenceStorage stores uploaded evidence files safely on the local filesystem.
type LocalEvidenceStorage struct {
	baseDir string
}

// NewLocalEvidenceStorage initializes local evidence storage under baseDir.
func NewLocalEvidenceStorage(baseDir string) (*LocalEvidenceStorage, error) {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = "uploads/evidence"
	}
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolving upload dir: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("creating upload dir: %w", err)
	}
	return &LocalEvidenceStorage{baseDir: abs}, nil
}

// Save validates and writes an uploaded file to disk, returning (storageKey, safeFileName, contentType, sizeBytes, error).
func (s *LocalEvidenceStorage) Save(originalName string, r io.Reader) (string, string, string, int64, error) {
	safeName := filepath.Base(strings.TrimSpace(originalName))
	if safeName == "." || safeName == "" || safeName == string(filepath.Separator) {
		return "", "", "", 0, errors.New("invalid file name")
	}

	ext := strings.ToLower(filepath.Ext(safeName))
	if !allowedExtensions[ext] {
		return "", "", "", 0, ErrUnsupportedFileType
	}

	// Read up to MaxEvidenceBytes + 1 to detect oversized uploads.
	limited := io.LimitReader(r, MaxEvidenceBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return "", "", "", 0, fmt.Errorf("reading uploaded file: %w", err)
	}
	if int64(len(data)) > MaxEvidenceBytes {
		return "", "", "", 0, ErrFileTooLarge
	}

	contentType := http.DetectContentType(data)
	switch ext {
	case ".mp4", ".m4v":
		contentType = "video/mp4"
	case ".webm":
		contentType = "video/webm"
	case ".mov":
		contentType = "video/quicktime"
	case ".ogg":
		contentType = "video/ogg"
	}

	randBytes := make([]byte, 8)
	if _, err := rand.Read(randBytes); err != nil {
		return "", "", "", 0, fmt.Errorf("generating file key: %w", err)
	}
	storageKey := fmt.Sprintf("%s-%s%s", time.Now().UTC().Format("20060102"), hex.EncodeToString(randBytes), ext)

	destPath, err := s.ResolvePath(storageKey)
	if err != nil {
		return "", "", "", 0, err
	}

	if err := os.WriteFile(destPath, data, 0o640); err != nil {
		return "", "", "", 0, fmt.Errorf("writing evidence file: %w", err)
	}

	return storageKey, safeName, contentType, int64(len(data)), nil
}

// ResolvePath validates that storageKey stays strictly within baseDir (preventing path traversal).
func (s *LocalEvidenceStorage) ResolvePath(storageKey string) (string, error) {
	cleanKey := filepath.Base(strings.TrimSpace(storageKey))
	if cleanKey != storageKey || cleanKey == "." || cleanKey == ".." || cleanKey == "" {
		return "", ErrInvalidStoragePath
	}
	full := filepath.Join(s.baseDir, cleanKey)
	rel, err := filepath.Rel(s.baseDir, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", ErrInvalidStoragePath
	}
	return full, nil
}

// Delete removes a file by storageKey (used for rollback if DB insert fails).
func (s *LocalEvidenceStorage) Delete(storageKey string) {
	if p, err := s.ResolvePath(storageKey); err == nil {
		_ = os.Remove(p)
	}
}
