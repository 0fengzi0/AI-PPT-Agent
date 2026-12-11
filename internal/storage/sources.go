package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type SourceFile struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Bytes    int    `json:"bytes"`
}

var sourcePathPattern = regexp.MustCompile(`^sources/sha256/[a-f0-9]{64}[.]pptx$`)

func validSourcePath(value string) bool {
	return filepath.IsLocal(value) && sourcePathPattern.MatchString(value)
}

func (s *Store) ImportSource(project string, data []byte, filename string) (SourceFile, error) {
	p, err := s.Project(project)
	if err != nil {
		return SourceFile{}, err
	}
	if len(data) == 0 || len(data) > 64<<20 {
		return SourceFile{}, fmt.Errorf("IMPORT_TOO_LARGE: PPTX不能超过64MB")
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	source := SourceFile{ID: "source-" + digest[:24], Filename: filepath.Base(strings.ReplaceAll(filename, "\\", "/")), Path: "sources/sha256/" + digest + ".pptx", SHA256: digest, Bytes: len(data)}
	target := filepath.Join(p.Info.Directory, filepath.FromSlash(source.Path))
	if previous, e := os.ReadFile(target); os.IsNotExist(e) {
		if e = AtomicWrite(target, data); e != nil {
			return source, e
		}
	} else if e != nil {
		return source, e
	} else if !bytes.Equal(previous, data) {
		return source, fmt.Errorf("SOURCE_HASH_MISMATCH")
	}
	return source, s.PutRecord(project, "source", source.ID, source)
}

func (s *Store) ReadSource(project, id string) ([]byte, SourceFile, error) {
	var source SourceFile
	if err := s.GetRecord(project, "source", id, &source); err != nil {
		return nil, source, fmt.Errorf("SOURCE_MISSING: %w", err)
	}
	if !validSourcePath(source.Path) || len(source.SHA256) != 64 || !strings.Contains(source.Path, source.SHA256) || source.Bytes < 1 || source.Bytes > 64<<20 {
		return nil, source, fmt.Errorf("SOURCE_INVALID")
	}
	p, err := s.Project(project)
	if err != nil {
		return nil, source, err
	}
	file, err := os.Open(filepath.Join(p.Info.Directory, filepath.FromSlash(source.Path)))
	if err != nil {
		return nil, source, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(source.Bytes) {
		return nil, source, fmt.Errorf("SOURCE_INVALID")
	}
	data := make([]byte, source.Bytes)
	// ReadFull also prevents accepting a short read as an intact source.
	if _, err = io.ReadFull(file, data); err != nil {
		return nil, source, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != source.SHA256 {
		return nil, source, fmt.Errorf("SOURCE_HASH_MISMATCH")
	}
	return data, source, nil
}
