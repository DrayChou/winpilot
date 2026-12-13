package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// This index is local to the user and never part of the portable task export.
type ConfigLink struct {
	Group  string `json:"group"`
	Label  string `json:"label"`
	Path   string `json:"path"`
	Status string `json:"status,omitempty"`
}

func (m *Manager) catalog() ([]ConfigLink, error) {
	b, err := os.ReadFile(filepath.Join(m.root, "services.json"))
	if os.IsNotExist(err) {
		return []ConfigLink{}, nil
	}
	if err != nil {
		return nil, err
	}
	var list []ConfigLink
	if err = json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	for _, v := range list {
		if !filepath.IsAbs(v.Path) || strings.ContainsAny(v.Path, "\x00\r\n\"") || strings.HasPrefix(v.Path, `\\`) && !strings.HasPrefix(v.Path, `\\wsl.localhost\`) {
			return nil, errors.New("无效的本机配置路径")
		}
	}
	return list, nil
}
func (m *Manager) Configs() ([]ConfigLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list, err := m.catalog()
	if err != nil {
		return nil, err
	}
	for i, v := range list {
		if strings.HasPrefix(v.Path, `\\`) {
			list[i].Status = "WSL · 按需访问"
			continue
		}
		st, err := os.Stat(v.Path)
		if err != nil {
			list[i].Status = "未找到或不可访问"
		} else {
			list[i].Status = st.ModTime().Format("2006-01-02 15:04")
		}
	}
	return list, nil
}
func (m *Manager) AddConfig(group string) error {
	group = strings.TrimSpace(group)
	if group == "" {
		return errors.New("请输入服务名称")
	}
	files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "关联原有配置文件（不复制）"})
	if err != nil || len(files) == 0 {
		return err
	}
	p := files[0]
	if !filepath.IsAbs(p) || strings.HasPrefix(p, `\\`) && !strings.HasPrefix(p, `\\wsl.localhost\`) {
		return errors.New("请选择本地或 WSL 文件")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	list, err := m.catalog()
	if err != nil {
		return err
	}
	for _, v := range list {
		if strings.EqualFold(v.Path, p) {
			return errors.New("文件已关联")
		}
	}
	return m.writeCatalog(append(list, ConfigLink{Group: group, Label: filepath.Base(p), Path: p}))
}
func (m *Manager) writeCatalog(list []ConfigLink) error {
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(m.root, "services.json")
	if err = os.WriteFile(p+".tmp", b, 0600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}
func (m *Manager) ConfigAction(path, action string) error {
	m.mu.Lock()
	list, err := m.catalog()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	found := -1
	for i, v := range list {
		if v.Path == path {
			found = i
			break
		}
	}
	if found < 0 {
		m.mu.Unlock()
		return errors.New("未关联的文件")
	}
	if action == "unlink" {
		defer m.mu.Unlock()
		return m.writeCatalog(append(list[:found], list[found+1:]...))
	}
	m.mu.Unlock()
	// Never use the file association for a script. Opening a .ps1/.cmd must not run it.
	var cmd *exec.Cmd
	switch action {
	case "folder":
		cmd = exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), filepath.Dir(path))
	case "view":
		switch strings.ToLower(filepath.Ext(path)) {
		case ".json", ".yaml", ".yml", ".toml", ".ini", ".xml", ".conf", ".service", ".socket", ".ps1", ".cmd", ".bat", ".vbs", ".txt", ".wslconfig", ".cjs":
		default:
			return errors.New("此文件请通过所在目录打开")
		}
		if _, err := os.Stat(path); err != nil {
			return err
		}
		cmd = exec.Command(filepath.Join(os.Getenv("SystemRoot"), `System32\notepad.exe`), path)
	default:
		return errors.New("未知文件操作")
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
