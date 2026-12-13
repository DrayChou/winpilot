package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T, task Task) *Manager {
	t.Helper()
	m, err := load(t.TempDir())
	check(t, err)
	task.Name = "test"
	check(t, m.Save(task))
	m, err = load(m.root)
	check(t, err)
	t.Cleanup(m.shutdown)
	return m
}
func until(t *testing.T, m *Manager, prefix string) Row {
	t.Helper()
	for range 300 {
		r := m.Rows()[0]
		if strings.HasPrefix(r.State, prefix) {
			return r
		}
		time.Sleep(20 * time.Millisecond)
	}
	log, _ := m.Log(m.Rows()[0].Task.ID)
	t.Fatalf("state: %+v, log: %s", m.Rows(), log)
	return Row{}
}
func TestDelayRetryCancel(t *testing.T) {
	m := fixture(t, Task{Mode: "service", Auto: true, Delay: 5, Command: "exit /b 7", Keep: true})
	now := time.Now()
	m.tick(now)
	until(t, m, "等待启动")
	m.tick(now.Add(time.Minute))
	r := until(t, m, "等待重试 1")
	check(t, m.Action(r.Task.ID, "stop"))
	m.tick(now.Add(time.Hour))
	until(t, m, "已停止")
}
func TestProcessAndUpdate(t *testing.T) {
	m := fixture(t, Task{Mode: "service", Command: `ping.exe -n 60 127.0.0.1`, Keep: true, Update: "echo updated"})
	id := m.Rows()[0].Task.ID
	check(t, m.Action(id, "start"))
	first := until(t, m, "运行中")
	if m.Action(id, "start") == nil {
		t.Fatal("duplicate")
	}
	check(t, m.Action(id, "update"))
	next := until(t, m, "运行中")
	if next.PID == first.PID || !strings.Contains(next.Result, "成功") {
		t.Fatal(next)
	}
	check(t, m.Action(id, "stop"))
	until(t, m, "已停止")
	b, err := m.Log(id)
	check(t, err)
	if !strings.Contains(b, "updated") {
		t.Fatal(b)
	}
}
func TestDailyOnce(t *testing.T) {
	m := fixture(t, Task{Mode: "once", Command: `echo ready`, Daily: "04:10", Update: `echo daily`})
	id := m.Rows()[0].Task.ID
	check(t, m.Action(id, "start"))
	until(t, m, "已完成")
	now := time.Date(2026, 1, 2, 4, 10, 0, 0, time.Local)
	m.tick(now)
	until(t, m, "已停止")
	m2, err := load(m.root)
	check(t, err)
	m2.tick(now)
	until(t, m2, "已停止")
	b, err := m2.Log(id)
	check(t, err)
	if strings.Count(b, "daily") != 1 || !strings.Contains(b, "ready") {
		t.Fatal(b)
	}
}
func TestBadConfig(t *testing.T) {
	root := t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "tasks.json"), []byte(`[{"id":"../bad","mode":"service","name":"bad","command":"echo"}]`), 0600))
	if _, err := load(root); err == nil {
		t.Fatal("accepted unsafe id")
	}
}
