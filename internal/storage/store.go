package storage

import (
	"ai-ppt-agent/internal/domain"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type ProjectInfo struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Directory string `json:"directory"`
	Revision  int    `json:"revision"`
	Pages     int    `json:"pages"`
	UpdatedAt string `json:"updatedAt"`
	Available bool   `json:"available"`
}
type Revision struct {
	Revision  int    `json:"revision"`
	Origin    string `json:"origin"`
	Summary   string `json:"summary"`
	CreatedAt string `json:"createdAt"`
}
type Project struct {
	sync.Mutex
	Info    ProjectInfo
	DB      *sql.DB
	release func()
	history []int
	redo    []int
}
type Store struct {
	sync.Mutex
	Root     string
	Catalog  *sql.DB
	projects map[string]*Project
	release  func()
}

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", filepath.ToSlash(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, p := range []string{"PRAGMA busy_timeout=5000", "PRAGMA foreign_keys=ON", "PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL"} {
		if _, err = db.Exec(p); err != nil {
			db.Close()
			return nil, err
		}
	}
	return db, nil
}
func New(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	release, e := lockProject(filepath.Join(root, ".app.lock"))
	if e != nil {
		return nil, fmt.Errorf("APP_ALREADY_RUNNING: 应用数据目录正由另一个进程使用")
	}
	db, e := openDB(filepath.Join(root, "catalog.db"))
	if e != nil {
		release()
		return nil, e
	}
	_, e = db.Exec(`CREATE TABLE IF NOT EXISTS projects(id TEXT PRIMARY KEY,title TEXT NOT NULL,directory TEXT NOT NULL UNIQUE,revision INTEGER NOT NULL,pages INTEGER NOT NULL,updated_at TEXT NOT NULL);
    CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY,value BLOB NOT NULL);
    CREATE TABLE IF NOT EXISTS templates(id TEXT NOT NULL,version INTEGER NOT NULL,payload BLOB NOT NULL,created_at TEXT NOT NULL,PRIMARY KEY(id,version));`)
	if e != nil {
		release()
		db.Close()
		return nil, e
	}
	return &Store{Root: root, Catalog: db, projects: map[string]*Project{}, release: release}, nil
}
func (s *Store) Close() {
	s.Lock()
	defer s.Unlock()
	for _, p := range s.projects {
		p.DB.Close()
		p.release()
	}
	s.Catalog.Close()
	if s.release != nil {
		s.release()
	}
}
func (s *Store) List() ([]ProjectInfo, error) {
	rows, e := s.Catalog.Query("SELECT id,title,directory,revision,pages,updated_at FROM projects ORDER BY updated_at DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	a := []ProjectInfo{}
	for rows.Next() {
		var p ProjectInfo
		if e = rows.Scan(&p.ID, &p.Title, &p.Directory, &p.Revision, &p.Pages, &p.UpdatedAt); e != nil {
			return nil, e
		}
		_, err := os.Stat(filepath.Join(p.Directory, "project.db"))
		p.Available = err == nil
		a = append(a, p)
	}
	return a, rows.Err()
}
func (s *Store) Create(directory string, d domain.Deck) (ProjectInfo, error) {
	if err := d.Validate(); err != nil {
		return ProjectInfo{}, err
	}
	if directory == "" {
		settings, err := s.WorkspaceSettings()
		if err != nil {
			return ProjectInfo{}, err
		}
		directory = filepath.Join(settings.ProjectsDirectory, d.ID)
	}
	directory, e := filepath.Abs(directory)
	if e != nil {
		return ProjectInfo{}, e
	}
	if _, e = os.Stat(filepath.Join(directory, "project.db")); e == nil {
		return ProjectInfo{}, fmt.Errorf("PROJECT_EXISTS: 目录已有项目")
	}
	if e = os.MkdirAll(filepath.Join(directory, "assets", "sha256"), 0700); e != nil {
		return ProjectInfo{}, e
	}
	p, e := s.openDirectory(directory, true)
	if e != nil {
		return ProjectInfo{}, e
	}
	success := false
	defer func() {
		if !success {
			p.DB.Close()
			p.release()
		}
	}()
	b, _ := json.Marshal(d)
	tx, e := p.DB.Begin()
	if e != nil {
		return ProjectInfo{}, e
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, e = tx.Exec("INSERT INTO meta(id,current_revision) VALUES(?,?)", d.ID, 1); e != nil {
		return ProjectInfo{}, e
	}
	if _, e = tx.Exec("INSERT INTO revisions(revision,payload,origin,summary,created_at) VALUES(?,?,?,?,?)", 1, b, "create", "创建项目", now); e != nil {
		return ProjectInfo{}, e
	}
	if e = tx.Commit(); e != nil {
		return ProjectInfo{}, e
	}
	p.Info = ProjectInfo{d.ID, d.Title, directory, 1, len(d.Slides), now, true}
	s.Lock()
	s.projects[d.ID] = p
	s.Unlock()
	if e = s.register(p.Info); e != nil {
		return ProjectInfo{}, e
	}
	success = true
	return p.Info, nil
}
func (s *Store) openDirectory(directory string, create bool) (*Project, error) {
	if !create {
		if _, e := os.Stat(filepath.Join(directory, "project.db")); e != nil {
			return nil, fmt.Errorf("PROJECT_NOT_FOUND: %w", e)
		}
	}
	release, e := lockProject(filepath.Join(directory, ".project.lock"))
	if e != nil {
		return nil, fmt.Errorf("PROJECT_LOCKED: 项目正由其他进程使用: %w", e)
	}
	db, e := openDB(filepath.Join(directory, "project.db"))
	if e != nil {
		release()
		return nil, e
	}
	_, e = db.Exec(`CREATE TABLE IF NOT EXISTS meta(id TEXT PRIMARY KEY,current_revision INTEGER NOT NULL);
    CREATE TABLE IF NOT EXISTS revisions(revision INTEGER PRIMARY KEY,payload BLOB NOT NULL,origin TEXT NOT NULL,summary TEXT NOT NULL,created_at TEXT NOT NULL);
    CREATE TABLE IF NOT EXISTS records(kind TEXT NOT NULL,id TEXT NOT NULL,payload BLOB NOT NULL,PRIMARY KEY(kind,id));
    CREATE TABLE IF NOT EXISTS history_state(singleton INTEGER PRIMARY KEY CHECK(singleton=1),undo BLOB NOT NULL,redo BLOB NOT NULL);
    CREATE TABLE IF NOT EXISTS events(sequence INTEGER PRIMARY KEY AUTOINCREMENT,type TEXT NOT NULL,payload BLOB NOT NULL,created_at TEXT NOT NULL);`)
	if e != nil {
		db.Close()
		release()
		return nil, e
	}
	p := &Project{DB: db, release: release}
	var undo, redo []byte
	if err := db.QueryRow("SELECT undo,redo FROM history_state WHERE singleton=1").Scan(&undo, &redo); err == nil {
		if json.Unmarshal(undo, &p.history) != nil || json.Unmarshal(redo, &p.redo) != nil {
			db.Close()
			release()
			return nil, fmt.Errorf("HISTORY_CORRUPT")
		}
	} else if err != sql.ErrNoRows {
		db.Close()
		release()
		return nil, err
	}
	return p, nil
}
func (s *Store) Open(directory string) (ProjectInfo, error) {
	directory, e := filepath.Abs(directory)
	if e != nil {
		return ProjectInfo{}, e
	}
	s.Lock()
	for _, p := range s.projects {
		if strings.EqualFold(p.Info.Directory, directory) {
			s.Unlock()
			return p.Info, nil
		}
	}
	s.Unlock()
	p, e := s.openDirectory(directory, false)
	if e != nil {
		return ProjectInfo{}, e
	}
	var id string
	var rev int
	e = p.DB.QueryRow("SELECT id,current_revision FROM meta").Scan(&id, &rev)
	if e != nil {
		p.DB.Close()
		p.release()
		return ProjectInfo{}, e
	}
	var b []byte
	var when string
	e = p.DB.QueryRow("SELECT payload,created_at FROM revisions WHERE revision=?", rev).Scan(&b, &when)
	var d domain.Deck
	if e == nil {
		e = json.Unmarshal(b, &d)
	}
	if e == nil {
		e = d.Validate()
	}
	if e != nil {
		p.DB.Close()
		p.release()
		return ProjectInfo{}, e
	}
	p.Info = ProjectInfo{id, d.Title, directory, rev, len(d.Slides), when, true}
	s.Lock()
	s.projects[id] = p
	s.Unlock()
	if e = s.register(p.Info); e != nil {
		return ProjectInfo{}, e
	}
	return p.Info, nil
}
func (s *Store) Project(id string) (*Project, error) {
	s.Lock()
	p := s.projects[id]
	s.Unlock()
	if p != nil {
		return p, nil
	}
	var dir string
	e := s.Catalog.QueryRow("SELECT directory FROM projects WHERE id=?", id).Scan(&dir)
	if e != nil {
		return nil, fmt.Errorf("NOT_FOUND: 项目不存在")
	}
	_, e = s.Open(dir)
	if e != nil {
		return nil, e
	}
	s.Lock()
	p = s.projects[id]
	s.Unlock()
	return p, nil
}
func (s *Store) register(p ProjectInfo) error {
	_, e := s.Catalog.Exec(`INSERT INTO projects(id,title,directory,revision,pages,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET title=excluded.title,directory=excluded.directory,revision=excluded.revision,pages=excluded.pages,updated_at=excluded.updated_at`, p.ID, p.Title, p.Directory, p.Revision, p.Pages, p.UpdatedAt)
	return e
}
func snapshot(p *Project, rev int) (domain.Deck, error) {
	if rev == 0 {
		if e := p.DB.QueryRow("SELECT current_revision FROM meta").Scan(&rev); e != nil {
			return domain.Deck{}, e
		}
	}
	var b []byte
	e := p.DB.QueryRow("SELECT payload FROM revisions WHERE revision=?", rev).Scan(&b)
	var d domain.Deck
	if e == nil {
		e = json.Unmarshal(b, &d)
	}
	return d, e
}
func (s *Store) Snapshot(id string, rev int) (domain.Deck, error) {
	p, e := s.Project(id)
	if e != nil {
		return domain.Deck{}, e
	}
	p.Lock()
	defer p.Unlock()
	return snapshot(p, rev)
}

type RevisionRecord struct {
	Kind, ID string
	Value    any
}

func commit(p *Project, base int, d domain.Deck, origin, summary string, undo, redo []int, records ...RevisionRecord) error {
	if e := d.Validate(); e != nil {
		return e
	}
	tx, e := p.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var current int
	if e = tx.QueryRow("SELECT current_revision FROM meta").Scan(&current); e != nil {
		return e
	}
	if current != base {
		return errors.New("REVISION_CONFLICT: 页面已变更")
	}
	d.Revision = current + 1
	b, _ := json.Marshal(d)
	when := time.Now().UTC().Format(time.RFC3339Nano)
	if _, e = tx.Exec("INSERT INTO revisions VALUES(?,?,?,?,?)", d.Revision, b, origin, summary, when); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE meta SET current_revision=?", d.Revision); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO events(type,payload,created_at) VALUES(?,?,?)", "slide.revision_committed", b, when); e != nil {
		return e
	}
	undoBytes, _ := json.Marshal(undo)
	redoBytes, _ := json.Marshal(redo)
	if _, e = tx.Exec("INSERT INTO history_state VALUES(1,?,?) ON CONFLICT(singleton) DO UPDATE SET undo=excluded.undo,redo=excluded.redo", undoBytes, redoBytes); e != nil {
		return e
	}
	for _, record := range records {
		value, err := json.Marshal(record.Value)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO records VALUES(?,?,?) ON CONFLICT(kind,id) DO UPDATE SET payload=excluded.payload", record.Kind, record.ID, value); err != nil {
			return err
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	p.history = undo
	p.redo = redo
	p.Info.Title = d.Title
	p.Info.Revision = d.Revision
	p.Info.Pages = len(d.Slides)
	p.Info.UpdatedAt = when
	return nil
}
func (s *Store) Apply(id string, base int, commands []domain.Command, scope *domain.Scope, origin, summary string) (domain.Deck, error) {
	p, e := s.Project(id)
	if e != nil {
		return domain.Deck{}, e
	}
	p.Lock()
	defer p.Unlock()
	d, e := snapshot(p, 0)
	if e != nil {
		return d, e
	}
	next, e := domain.Apply(d, base, commands, scope)
	if e != nil {
		return d, e
	}
	if e = commit(p, base, next, origin, summary, append(append([]int{}, p.history...), base), nil); e != nil {
		return d, e
	}
	_ = s.register(p.Info)
	return next, nil
}
func (s *Store) Replace(id string, base int, next domain.Deck, origin, summary string) (domain.Deck, error) {
	return s.ReplaceWithRecords(id, base, next, origin, summary)
}

// ReplaceWithRecords commits provenance/diagnostics with the same revision so
// a saved import cannot lose its limitations if a later write fails.
func (s *Store) ReplaceWithRecords(id string, base int, next domain.Deck, origin, summary string, records ...RevisionRecord) (domain.Deck, error) {
	p, e := s.Project(id)
	if e != nil {
		return domain.Deck{}, e
	}
	p.Lock()
	defer p.Unlock()
	current, e := snapshot(p, 0)
	if e != nil {
		return current, e
	}
	if next.ID != current.ID {
		return current, errors.New("项目标识不匹配")
	}
	next.Revision = base + 1
	next.SchemaVersion = domain.SceneVersion
	if e = commit(p, base, next, origin, summary, append(append([]int{}, p.history...), base), nil, records...); e != nil {
		return current, e
	}
	_ = s.register(p.Info)
	return next, nil
}
func (s *Store) Restore(id string, target int, mode string) (domain.Deck, error) {
	p, e := s.Project(id)
	if e != nil {
		return domain.Deck{}, e
	}
	p.Lock()
	defer p.Unlock()
	current, e := snapshot(p, 0)
	if e != nil {
		return current, e
	}
	switch mode {
	case "undo":
		if len(p.history) == 0 {
			return current, errors.New("NO_HISTORY: 没有可撤销操作")
		}
		target = p.history[len(p.history)-1]
	case "redo":
		if len(p.redo) == 0 {
			return current, errors.New("NO_HISTORY: 没有可重做操作")
		}
		target = p.redo[len(p.redo)-1]
	}
	d, e := snapshot(p, target)
	if e != nil {
		return current, e
	}
	d.Revision = current.Revision + 1
	for i := range d.Slides {
		d.Slides[i].Revision++
	}
	undo, redo := append([]int{}, p.history...), append([]int{}, p.redo...)
	switch mode {
	case "undo":
		undo = undo[:len(undo)-1]
		redo = append(redo, current.Revision)
	case "redo":
		redo = redo[:len(redo)-1]
		undo = append(undo, current.Revision)
	default:
		undo = append(undo, current.Revision)
		redo = nil
	}
	if e = commit(p, current.Revision, d, mode, fmt.Sprintf("恢复修订 %d", target), undo, redo); e != nil {
		return current, e
	}
	_ = s.register(p.Info)
	return d, nil
}
func (s *Store) History(id string) ([]Revision, error) {
	p, e := s.Project(id)
	if e != nil {
		return nil, e
	}
	rows, e := p.DB.Query("SELECT revision,origin,summary,created_at FROM revisions ORDER BY revision DESC LIMIT 200")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	a := []Revision{}
	for rows.Next() {
		var r Revision
		if e = rows.Scan(&r.Revision, &r.Origin, &r.Summary, &r.CreatedAt); e != nil {
			return nil, e
		}
		a = append(a, r)
	}
	return a, rows.Err()
}
func (s *Store) PutRecord(project, kind, id string, value any) error {
	p, e := s.Project(project)
	if e != nil {
		return e
	}
	b, e := json.Marshal(value)
	if e != nil {
		return e
	}
	_, e = p.DB.Exec("INSERT INTO records VALUES(?,?,?) ON CONFLICT(kind,id) DO UPDATE SET payload=excluded.payload", kind, id, b)
	return e
}
func (s *Store) Records(project, kind string) ([]json.RawMessage, error) {
	p, e := s.Project(project)
	if e != nil {
		return nil, e
	}
	rows, e := p.DB.Query("SELECT payload FROM records WHERE kind=? ORDER BY rowid", kind)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	a := []json.RawMessage{}
	for rows.Next() {
		var b []byte
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		a = append(a, json.RawMessage(b))
	}
	return a, rows.Err()
}
func (s *Store) GetRecord(project, kind, id string, target any) error {
	p, e := s.Project(project)
	if e != nil {
		return e
	}
	var b []byte
	if e = p.DB.QueryRow("SELECT payload FROM records WHERE kind=? AND id=?", kind, id).Scan(&b); e != nil {
		return e
	}
	return json.Unmarshal(b, target)
}
func (s *Store) SetSetting(key string, value any) error {
	b, e := json.Marshal(value)
	if e != nil {
		return e
	}
	_, e = s.Catalog.Exec("INSERT INTO settings VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, b)
	return e
}
func (s *Store) GetSetting(key string, target any) error {
	var b []byte
	if e := s.Catalog.QueryRow("SELECT value FROM settings WHERE key=?", key).Scan(&b); e != nil {
		return e
	}
	return json.Unmarshal(b, target)
}

func (s *Store) DeleteSetting(key string) error {
	_, err := s.Catalog.Exec("DELETE FROM settings WHERE key=?", key)
	return err
}
