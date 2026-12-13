package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPolicyTransitions(t *testing.T) {
	dir := t.TempDir()
	m, err := load(dir)
	check(t, err)
	defer m.shutdown()
	check(t, os.WriteFile(filepath.Join(dir, "keep-awake.enabled"), []byte("1\n"), 0600))
	check(t, m.restoreAwake())
	if !m.policy.Enabled || m.awake == 0 {
		t.Fatal("legacy preference lost")
	}
	check(t, m.SetPower(true, true, false, 60))
	now := time.Now()
	check(t, m.syncPower(now, false))
	if m.awake != 0 {
		t.Fatal("not suspended")
	}
	check(t, m.syncPower(now, true))
	if m.awake == 0 {
		t.Fatal("not resumed")
	}
	check(t, m.syncPower(now.Add(61*time.Minute), true))
	if m.awake != 0 || m.policy.Enabled {
		t.Fatal("not expired")
	}
	v, err := m.Overview()
	check(t, err)
	if v.Memory < 1 || v.Host == "" {
		t.Fatal(v)
	}
}
func TestCatalogDoesNotCopy(t *testing.T) {
	dir := t.TempDir()
	m, err := load(dir)
	check(t, err)
	p := filepath.Join(dir, "test.json")
	check(t, os.WriteFile(p, []byte("private-content"), 0600))
	check(t, m.writeCatalog([]ConfigLink{{Group: "demo", Path: p}}))
	b, err := os.ReadFile(filepath.Join(dir, "services.json"))
	check(t, err)
	if strings.Contains(string(b), "private-content") {
		t.Fatal("copied file")
	}
	check(t, m.ConfigAction(p, "unlink"))
	if _, err = os.Stat(p); err != nil {
		t.Fatal(err)
	}
	if m.ConfigAction(p, "view") == nil {
		t.Fatal("unlinked file accepted")
	}
}
func TestMachineCatalog(t *testing.T) {
	if os.Getenv("WINPILOT_CHECK_CATALOG") == "" {
		t.Skip("local inventory opt-in")
	}
	m := Manager{root: filepath.Join(os.Getenv("LOCALAPPDATA"), "WinPilot")}
	list, err := m.Configs()
	check(t, err)
	t.Log(len(list))
	for _, f := range list {
		if strings.HasPrefix(f.Status, "未找到") {
			t.Error(f.Group, f.Label)
		}
	}
}
