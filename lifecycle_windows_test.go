package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGraceful(t *testing.T) {
	dir := t.TempDir()
	m := fixture(t, Task{Mode: "service", Dir: dir, Command: `powershell.exe -NoProfile -Command "while (!(Test-Path done)) { Start-Sleep -Milliseconds 50 }"`, Stop: `echo done > done`, Keep: true})
	id := m.Rows()[0].Task.ID
	check(t, m.Action(id, "start"))
	r := until(t, m, "运行中")
	if r.Usage == "" {
		t.Fatal("missing metrics")
	}
	t.Log(r.Usage)
	check(t, m.Action(id, "stop"))
	until(t, m, "已停止")
	_, err := os.Stat(filepath.Join(dir, "done"))
	check(t, err)
}
func TestGraceTimeout(t *testing.T) {
	m := fixture(t, Task{Mode: "service", Command: `ping.exe -n 60 127.0.0.1`, Stop: `ping.exe -n 60 127.0.0.1`})
	id := m.Rows()[0].Task.ID
	check(t, m.Action(id, "start"))
	m.mu.Lock()
	err := m.graceful(m.entries[0], "restart", 100*time.Millisecond)
	m.mu.Unlock()
	check(t, err)
	until(t, m, "运行中")
	log, err := m.Log(id)
	check(t, err)
	if !strings.Contains(log, "停止超时") {
		t.Fatal(log)
	}
}
func TestListWSL(t *testing.T) {
	if decodeWSL([]byte{'A', 0, 'B', 0}) != "AB" {
		t.Fatal("decode")
	}
	if os.Getenv("WINPILOT_TEST_WSL") == "" {
		t.Skip("opt-in")
	}
	list, err := new(Manager).WSLList()
	check(t, err)
	t.Log(list)
}
