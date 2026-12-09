package storage

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/templates"
	"encoding/json"
	"fmt"
	"time"
)

func (s *Store) SaveTemplate(t templates.Template, base int) (templates.Template, error) {
	if e := t.Validate(); e != nil {
		return t, e
	}
	if t.ID == "" {
		t.ID = domain.ID("template")
	}
	tx, e := s.Catalog.Begin()
	if e != nil {
		return t, e
	}
	defer tx.Rollback()
	var latest int
	if e = tx.QueryRow("SELECT COALESCE(MAX(version),0) FROM templates WHERE id=?", t.ID).Scan(&latest); e != nil {
		return t, e
	}
	if latest != base {
		return t, fmt.Errorf("TEMPLATE_VERSION_CONFLICT")
	}
	t.Version = latest + 1
	b, e := json.Marshal(t)
	if e != nil {
		return t, e
	}
	_, e = tx.Exec("INSERT INTO templates VALUES(?,?,?,?)", t.ID, t.Version, b, time.Now().UTC().Format(time.RFC3339Nano))
	if e != nil {
		return t, e
	}
	return t, tx.Commit()
}
func (s *Store) Template(id string, version int) (templates.Template, error) {
	var b []byte
	var t templates.Template
	e := s.Catalog.QueryRow("SELECT payload FROM templates WHERE id=? AND version=?", id, version).Scan(&b)
	if e != nil {
		return t, fmt.Errorf("TEMPLATE_NOT_FOUND")
	}
	e = json.Unmarshal(b, &t)
	return t, e
}
func (s *Store) Templates() ([]templates.Template, error) {
	rows, e := s.Catalog.Query("SELECT payload FROM templates ORDER BY created_at DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []templates.Template{}
	for rows.Next() {
		var b []byte
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		var t templates.Template
		if e = json.Unmarshal(b, &t); e != nil {
			return nil, e
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
