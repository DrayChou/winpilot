package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalGuard(t *testing.T) {
	for _, s := range []string{"0", "65536", "http://example.test:80/", "http://user@localhost:80/", "http://127.0.0.1:80/?x=y"} {
		if _, _, err := endpoint(s); err == nil {
			t.Fatal(s)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/", 302)
		}
	}))
	defer srv.Close()
	if probe(srv.URL) != "HTTP 正常" || probe(srv.URL+"/redirect") != "HTTP 302" {
		t.Fatal("unexpected HTTP result")
	}
	port := strings.Split(srv.URL, ":")[2]
	if probe(port) != "端口在线" {
		t.Fatal(port)
	}
	m := fixture(t, Task{Mode: "service", Health: srv.URL, Auto: true, Command: "echo should-not-run", Update: "echo no"})
	m.tick(time.Now())
	r := until(t, m, "端口占用")
	if r.PID != 0 || m.Action(r.Task.ID, "update") == nil {
		t.Fatal(r)
	}
	srv.Close()
	check(t, m.Action(r.Task.ID, "start"))
	until(t, m, "已完成")
}
func TestNativeArguments(t *testing.T) {
	path := filepath.Join(os.Getenv("SystemRoot"), `System32\where.exe`)
	line := `"` + path + `" cmd.exe`
	exe, raw, err := commandLine(line+` "a&b"`, "native")
	check(t, err)
	if exe != path || raw != line+` "a&b"` {
		t.Fatal(raw)
	}
	m := fixture(t, Task{Mode: "native", Command: line})
	id := m.Rows()[0].Task.ID
	check(t, m.Action(id, "start"))
	until(t, m, "已完成")
}
func TestScheduleInventory(t *testing.T) {
	if os.Getenv("WINPILOT_TEST_SCHEDULES") == "" {
		t.Skip("local inventory opt-in")
	}
	items, err := new(Manager).Schedules()
	check(t, err)
	count := 0
	for _, s := range items {
		if strings.HasPrefix(s.Name, "pi-") || s.Name == "local-llm-swap" || s.Name == "syncthing-ensure-10m" {
			count++
			t.Log(s.Name, s.State, s.Triggers, s.Issue)
			if s.Issue != "" {
				t.Error(s.Name)
			}
		}
	}
	t.Log(len(items), count)
}
