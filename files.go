package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"github.com/egoist/mygo"
)

func (m *Manager) Pick(directory bool) (string, error) {
	opts := mygo.OpenDialogOptions{Directory: directory, Title: "选择工作目录"}
	if !directory {
		opts.Title = "选择程序或脚本"
		opts.Filters = []mygo.FileFilter{{Name: "程序和脚本", Extensions: []string{"exe", "cmd", "bat", "ps1"}}}
	}
	files, err := mygo.Dialog.Open(opts)
	if err != nil || len(files) == 0 {
		return "", err
	}
	return files[0], nil
}

var jsonFilter = []mygo.FileFilter{{Name: "WinPilot JSON", Extensions: []string{"json"}}}

func (m *Manager) ExportTasks() (bool, error) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "导出任务（包含完整命令）", DefaultPath: "winpilot.json", Filters: jsonFilter})
	if err != nil || path == "" {
		return false, err
	}
	list := []Task{}
	for _, r := range m.Rows() {
		list = append(list, r.Task)
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return false, err
	}
	return true, os.WriteFile(path, b, 0600)
}
func (m *Manager) ImportTasks() (int, error) {
	files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "导入任务（关闭自启及定时更新）", Filters: jsonFilter})
	if err != nil || len(files) == 0 {
		return 0, err
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		return 0, err
	}
	var list []Task
	if err = json.Unmarshal(b, &list); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	added := []*entry{}
	names := map[string]bool{}
	for _, e := range m.entries {
		names[strings.ToLower(e.Task.Name)] = true
	}
	for _, t := range list {
		if err := validate(t); err != nil {
			return 0, err
		}
		key := strings.ToLower(t.Name)
		if names[key] {
			continue
		}
		names[key] = true
		t.ID = rand.Text()
		t.Auto = false
		// Imported URLs must not trigger requests until explicitly configured.
		t.Health = ""
		t.Daily = ""
		t.Last = ""
		item := &entry{Row: Row{Task: t, State: "已停止"}}
		if t.Mode == "watch" {
			item.resetWatch()
		}
		added = append(added, item)
	}
	if len(added) == 0 {
		return 0, errors.New("没有可导入的新任务，同名项已跳过")
	}
	old := m.entries
	m.entries = append(m.entries, added...)
	if err = m.persist(); err != nil {
		m.entries = old
		return 0, err
	}
	return len(added), nil
}
