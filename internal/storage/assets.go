package storage

import (
	"ai-ppt-agent/internal/domain"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
)

func (s *Store) ImportAsset(project string, data []byte, provenance string) (domain.Asset, error) {
	p, e := s.Project(project)
	if e != nil {
		return domain.Asset{}, e
	}
	if len(data) > 32<<20 {
		return domain.Asset{}, fmt.Errorf("ASSET_TOO_LARGE: 图片不能超过32MB")
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil {
		return domain.Asset{}, fmt.Errorf("ASSET_INVALID: 仅接受有效 PNG/JPEG 图片")
	}
	if cfg.Width > 16384 || cfg.Height > 16384 {
		return domain.Asset{}, fmt.Errorf("ASSET_TOO_LARGE: 图片尺寸过大")
	}
	ext, mime := "png", "image/png"
	if format == "jpeg" {
		ext, mime = "jpg", "image/jpeg"
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	rel := "assets/sha256/" + digest + "." + ext
	target := filepath.Join(p.Info.Directory, filepath.FromSlash(rel))
	if existing, err := os.ReadFile(target); os.IsNotExist(err) {
		if e = AtomicWrite(target, data); e != nil {
			return domain.Asset{}, e
		}
	} else if err != nil {
		return domain.Asset{}, err
	} else if sha256.Sum256(existing) != sum {
		return domain.Asset{}, fmt.Errorf("ASSET_HASH_MISMATCH")
	}
	a := domain.Asset{ID: "asset-" + digest[:24], Path: rel, Mime: mime, SHA256: digest, WidthPx: cfg.Width, HeightPx: cfg.Height, Provenance: provenance}
	if e = s.PutRecord(project, "asset", a.ID, a); e != nil {
		return domain.Asset{}, e
	}
	return a, nil
}
func (s *Store) ReadAsset(project, id string) ([]byte, domain.Asset, error) {
	d, e := s.Snapshot(project, 0)
	if e != nil {
		return nil, domain.Asset{}, e
	}
	p, e := s.Project(project)
	if e != nil {
		return nil, domain.Asset{}, e
	}
	var staged domain.Asset
	if s.GetRecord(project, "asset", id, &staged) == nil {
		d.Assets = append(d.Assets, staged)
	}
	for _, a := range d.Assets {
		if a.ID == id {
			if !validAssetPath(a.Path) {
				return nil, a, fmt.Errorf("ASSET_INVALID")
			}
			b, e := os.ReadFile(filepath.Join(p.Info.Directory, filepath.FromSlash(a.Path)))
			if e != nil {
				return nil, a, e
			}
			sum := sha256.Sum256(b)
			if hex.EncodeToString(sum[:]) != a.SHA256 {
				return nil, a, fmt.Errorf("ASSET_HASH_MISMATCH")
			}
			return b, a, nil
		}
	}
	return nil, domain.Asset{}, fmt.Errorf("ASSET_MISSING")
}
func validAssetPath(p string) bool {
	return filepath.IsLocal(p) && regexp.MustCompile(`^assets/sha256/[a-f0-9]{64}[.](png|jpg|jpeg|webp)$`).MatchString(p)
}
func AtomicWrite(target string, b []byte) error {
	if e := os.MkdirAll(filepath.Dir(target), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(target), ".write-*")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return replaceFile(tmp, target)
}
