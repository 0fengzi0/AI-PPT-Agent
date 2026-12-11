package storage

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type DeleteResult struct {
	FilesDeleted bool   `json:"filesDeleted"`
	Warning      string `json:"warning,omitempty"`
}

// Delete removes the catalog entry, optionally removing only owned source
// files. Exports and unrecognized files stay in place. prune joins the catalog
// transaction, so task history and the project entry disappear together.
func (s *Store) Delete(id string, files bool, prune func(*sql.Tx) error) (result DeleteResult, err error) {
	s.Lock()
	defer s.Unlock()
	var info ProjectInfo
	if e := s.Catalog.QueryRow("SELECT id,directory FROM projects WHERE id=?", id).Scan(&info.ID, &info.Directory); e != nil {
		if e == sql.ErrNoRows {
			return result, fmt.Errorf("NOT_FOUND: 项目不存在")
		}
		return result, e
	}
	p := s.projects[id]
	cached := p != nil
	if p != nil {
		p.Lock()
		defer p.Unlock()
	}
	if files {
		if e := safeProjectDirectory(info.Directory); e != nil {
			return result, e
		}
		if p == nil {
			p, err = s.openDirectory(info.Directory, false)
			if err != nil {
				return result, err
			}
			defer func() {
				if p.DB != nil {
					p.DB.Close()
				}
				p.release()
			}()
		}
		var actualID string
		if err = p.DB.QueryRow("SELECT id FROM meta").Scan(&actualID); err != nil {
			return result, err
		}
		if actualID != id {
			return result, fmt.Errorf("PROJECT_ID_MISMATCH: 目录中的项目已改变，未删除文件")
		}
	}
	tx, err := s.Catalog.Begin()
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if files && prune != nil {
		if err = prune(tx); err != nil {
			return result, err
		}
	}
	if _, err = tx.Exec("DELETE FROM projects WHERE id=?", id); err != nil {
		return result, err
	}
	if !files {
		if err = tx.Commit(); err != nil {
			return result, err
		}
		if cached {
			p.DB.Close()
			p.release()
			delete(s.projects, id)
		}
		return result, nil
	}

	// Close SQLite before collecting its companion files; hold the project lock
	// throughout staging and rollback. A failed rename never leaves a half project.
	if err = p.DB.Close(); err != nil {
		return result, err
	}
	committed := false
	defer func() {
		if !committed {
			// Never create a replacement database if rollback left the real
			// database in staging; its recovery path is already in the error.
			_, reopen := os.Stat(filepath.Join(info.Directory, "project.db"))
			if reopen == nil {
				p.DB, reopen = openDB(filepath.Join(info.Directory, "project.db"))
			}
			if reopen != nil {
				delete(s.projects, id)
				if cached {
					p.release()
				}
				err = fmt.Errorf("PROJECT_DELETE_FAILED: %v；重新打开项目失败: %v", err, reopen)
			}
		}
	}()
	paths, err := projectSourceFiles(info.Directory)
	if err != nil {
		return result, err
	}
	stage, err := os.MkdirTemp(filepath.Dir(info.Directory), ".ai-ppt-delete-")
	if err != nil {
		return result, err
	}
	moved := []string{}
	defer func() {
		if committed {
			return
		}
		for i := len(moved) - 1; i >= 0; i-- {
			rel := moved[i]
			if e := os.Rename(filepath.Join(stage, rel), filepath.Join(info.Directory, rel)); e != nil {
				err = fmt.Errorf("PROJECT_DELETE_FAILED: %v；文件保留在 %s: %v", err, stage, e)
				return
			}
		}
		_ = os.RemoveAll(stage)
	}()
	for _, rel := range paths {
		target := filepath.Join(stage, rel)
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return result, err
		}
		if err = os.Rename(filepath.Join(info.Directory, rel), target); err != nil {
			return result, fmt.Errorf("PROJECT_DELETE_FAILED: 文件正在使用或无法移动: %w", err)
		}
		moved = append(moved, rel)
	}
	if err = tx.Commit(); err != nil {
		return result, err
	}
	committed = true
	if cached {
		p.release()
		delete(s.projects, id)
	} else {
		// The deferred release also runs for uncached projects; make it a no-op.
		p.release()
		p.release = func() {}
	}
	_ = os.Remove(filepath.Join(info.Directory, ".project.lock"))
	if e := os.RemoveAll(stage); e != nil {
		result.Warning = "项目已移除，部分源文件未能清理，保留在：" + stage
	} else {
		result.FilesDeleted = true
	}
	// Remove only empty containers. Never recurse through the user's directory.
	_ = os.Remove(filepath.Join(info.Directory, "assets", "sha256"))
	_ = os.Remove(filepath.Join(info.Directory, "assets"))
	_ = os.Remove(filepath.Join(info.Directory, "sources", "sha256"))
	_ = os.Remove(filepath.Join(info.Directory, "sources"))
	_ = os.Remove(info.Directory)
	return result, nil
}

func safeProjectDirectory(directory string) error {
	resolved, e := filepath.EvalSymlinks(directory)
	if e != nil {
		return fmt.Errorf("PROJECT_NOT_FOUND: 项目文件不可用，可选择仅从列表移除: %w", e)
	}
	if !strings.EqualFold(filepath.Clean(resolved), filepath.Clean(directory)) || filepath.Dir(directory) == directory {
		return fmt.Errorf("PROJECT_DELETE_UNSAFE: 项目目录存在路径链接或为磁盘根目录，可选择仅从列表移除")
	}
	for _, rel := range []string{"project.db", ".project.lock", "assets", "assets/sha256", "sources", "sources/sha256"} {
		info, e := os.Lstat(filepath.Join(directory, filepath.FromSlash(rel)))
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("PROJECT_DELETE_UNSAFE: 项目源文件包含路径链接，未删除文件")
		}
	}
	return nil
}

func projectSourceFiles(directory string) ([]string, error) {
	paths := []string{"project.db"}
	for _, rel := range []string{"project.db-wal", "project.db-shm"} {
		if _, e := os.Lstat(filepath.Join(directory, rel)); e == nil {
			paths = append(paths, rel)
		} else if !os.IsNotExist(e) {
			return nil, e
		}
	}
	entries, e := os.ReadDir(filepath.Join(directory, "assets", "sha256"))
	if e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	for _, entry := range entries {
		rel := "assets/sha256/" + entry.Name()
		if validAssetPath(rel) && !entry.IsDir() {
			paths = append(paths, filepath.FromSlash(rel))
		}
	}
	sources, e := os.ReadDir(filepath.Join(directory, "sources", "sha256"))
	if e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	for _, entry := range sources {
		rel := "sources/sha256/" + entry.Name()
		if validSourcePath(rel) && !entry.IsDir() {
			paths = append(paths, filepath.FromSlash(rel))
		}
	}
	for _, rel := range paths {
		info, e := os.Lstat(filepath.Join(directory, rel))
		if e != nil {
			return nil, e
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("PROJECT_DELETE_UNSAFE: 项目源文件包含非普通文件，未删除文件")
		}
	}
	return paths, nil
}
