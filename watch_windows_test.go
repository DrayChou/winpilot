package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func stepWatch(t *testing.T, m *Manager, action string) Row {
	t.Helper()
	e := m.entries[0]
	m.mu.Lock()
	m.checkWatch(e, action)
	m.mu.Unlock()
	for range 300 {
		m.mu.Lock()
		done := !e.watch.checking
		m.mu.Unlock()
		if done {
			return m.Rows()[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("probe timed out")
	return Row{}
}
func TestWatchRecovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	m := fixture(t, Task{Mode: "watch", Auto: true, Command: "demo", Health: server.URL})
	id := m.Rows()[0].Task.ID
	var calls atomic.Int32
	m.wake = func(string) error { calls.Add(1); return nil }
	if stepWatch(t, m, "wake").State != "在线" || calls.Load() != 0 {
		t.Fatal("duplicate wake")
	}
	server.Close()
	for range 2 {
		stepWatch(t, m, "auto")
	}
	stepWatch(t, m, "check")
	if calls.Load() != 0 {
		t.Fatal("early wake")
	}
	if stepWatch(t, m, "auto").State != "等待恢复" || calls.Load() != 1 {
		t.Fatal("expected wake")
	}
	stepWatch(t, m, "auto")
	if calls.Load() != 1 {
		t.Fatal("cooldown")
	}
	check(t, m.Action(id, "pause"))
	next, err := load(m.root)
	check(t, err)
	if next.Rows()[0].Task.Auto {
		t.Fatal("pause lost")
	}
	if m.Action(id, "stop") == nil {
		t.Fatal("cannot stop external service")
	}
	for range 4 {
		stepWatch(t, m, "auto")
	}
	if calls.Load() != 1 {
		t.Fatal("paused")
	}
}
func TestMonitorWithoutWake(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	task := Task{Name: "local", Mode: "watch", Health: server.URL}
	check(t, validate(task))
	task.Auto = true
	if validate(task) == nil {
		t.Fatal("automatic wake needs a task")
	}
	task.Auto = false
	m := fixture(t, task)
	r := stepWatch(t, m, "auto")
	if r.State != "在线" {
		t.Fatal(r.State)
	}
	for _, action := range []string{"resume", "wake"} {
		if m.Action(r.Task.ID, action) == nil {
			t.Fatal(action)
		}
	}
	if m.CheckEndpoint("http://example.org:80/") != "地址无效" || m.CheckEndpoint(server.URL) != "HTTP 正常" {
		t.Fatal("loopback check")
	}
}
func TestWatchOccupied(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer server.Close()
	m := fixture(t, Task{Mode: "watch", Command: "demo", Health: server.URL})
	m.wake = func(string) error { t.Error("occupied"); return nil }
	if stepWatch(t, m, "wake").State != "接口异常" {
		t.Fatal("not guarded")
	}
}
