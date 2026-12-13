package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (m *Manager) recordUpdate(e *entry) {
	path := filepath.Join(m.root, "updates.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 256<<10 {
		os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		m.note(e, err.Error())
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s  %s  %s\n", time.Now().Format(time.DateTime), e.Task.Name, e.Result)
}
func (m *Manager) History() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := os.ReadFile(filepath.Join(m.root, "updates.log"))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return strings.Join(lines[max(0, len(lines)-100):], "\n"), nil
}
