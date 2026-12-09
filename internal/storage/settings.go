package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type WorkspaceSettings struct {
	ProjectsDirectory string `json:"projectsDirectory"`
}

func (s *Store) WorkspaceSettings() (WorkspaceSettings, error) {
	var settings WorkspaceSettings
	err := s.GetSetting("workspace", &settings)
	if errors.Is(err, sql.ErrNoRows) {
		settings.ProjectsDirectory, err = filepath.Abs(filepath.Join(s.Root, "projects"))
	}
	if err != nil {
		return WorkspaceSettings{}, err
	}
	if !filepath.IsAbs(settings.ProjectsDirectory) {
		return WorkspaceSettings{}, fmt.Errorf("INVALID_DIRECTORY: 项目文件夹必须是完整的绝对路径")
	}
	return settings, nil
}

func (s *Store) SaveWorkspaceSettings(directory string) (WorkspaceSettings, error) {
	directory = strings.TrimSpace(directory)
	if !filepath.IsAbs(directory) {
		return WorkspaceSettings{}, fmt.Errorf("INVALID_DIRECTORY: 请输入项目文件夹的完整绝对路径")
	}
	directory = filepath.Clean(directory)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return WorkspaceSettings{}, fmt.Errorf("INVALID_DIRECTORY: 无法创建或访问项目文件夹: %w", err)
	}
	probe, err := os.CreateTemp(directory, ".ai-ppt-write-check-*")
	if err != nil {
		return WorkspaceSettings{}, fmt.Errorf("INVALID_DIRECTORY: 项目文件夹不可写入: %w", err)
	}
	closeErr := probe.Close()
	removeErr := os.Remove(probe.Name())
	if closeErr != nil || removeErr != nil {
		return WorkspaceSettings{}, fmt.Errorf("INVALID_DIRECTORY: 项目文件夹写入检查失败: %w", errors.Join(closeErr, removeErr))
	}
	settings := WorkspaceSettings{ProjectsDirectory: directory}
	if err := s.SetSetting("workspace", settings); err != nil {
		return WorkspaceSettings{}, err
	}
	return settings, nil
}
