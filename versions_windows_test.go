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

func TestVersionSelection(t *testing.T) {
	for _, pair := range [][2]string{{"1.10.0", "1.9.9"}, {"v2.0.0", "1.99.0"}} {
		if !newer(pair[0], pair[1]) || newer(pair[1], pair[0]) {
			t.Fatal(pair)
		}
	}
	for _, bad := range []string{"1.0.1-beta", "foo", "01.3.4", "1.10", ""} {
		if stable(bad) != "" || newer("1.0.0", bad) {
			t.Fatal(bad)
		}
	}
	s := Software{Source: "npm", Name: "Pi Web", Installed: "1.0.1", Running: "1.0.0", Latest: "1.0.1"}
	s.classify()
	if s.Upgrade || s.Status != "已安装，待切换" {
		t.Fatal(s)
	}
	s.Installed = "1.0.0"
	s.classify()
	before := []Software{s}
	if !piAvailable(before) {
		t.Fatal(s)
	}
	s.Installed = "1.0.1"
	plan := PlanInfo{Ready: true}
	if strings.Contains(verification(before, []Software{s}, plan), "通过") {
		t.Fatal("stale process")
	}
	s.Running = s.Installed
	if !strings.Contains(verification(before, []Software{s}, plan), "通过") {
		t.Fatal("verified")
	}
	plan.Result = 3
	if !strings.Contains(verification(before, nil, plan), "延期") {
		t.Fatal("deferred")
	}
}
func TestVersionInputs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"currentVersion":"1.2.3","latestVersion":"9.0.0","version":"1.3.0"}`))
	}))
	defer server.Close()
	if requestVersion(localVersionClient, server.URL) != "1.2.3" || requestVersion(registryClient, server.URL) != "1.3.0" {
		t.Fatal("source mixup")
	}
	root := t.TempDir()
	for p, value := range map[string]string{"pkg/cli/current.json": `{"active":"1.2.3-abc"}`, "pkg/cli/versions/1.2.3-abc/node_modules/@earendil-works/pi-coding-agent/package.json": `{"version":"1.2.3"}`, "state/pi-web-version.txt": "1.1.0", "pkg/versions/1.1.0/node_modules/@agegr/pi-web/package.json": `{"version":"1.1.0"}`, "apps/demo/current/install.json": `{"bucket":"main"}`, "apps/demo/current/manifest.json": `{"version":"1.0.0"}`, "buckets/main/bucket/demo.json": `{"version":"1.1.0"}`} {
		path := filepath.Join(root, p)
		check(t, os.MkdirAll(filepath.Dir(path), 0700))
		check(t, os.WriteFile(path, []byte(value), 0600))
	}
	if a, b := piFolder(root); a != "1.2.3" || b != "1.1.0" {
		t.Fatal(a, b)
	}
	if rows := scoopVersions(root); len(rows) != 1 || !rows[0].Upgrade || piAvailable(rows) {
		t.Fatal(rows)
	}
}
func TestVersionPolicyGuards(t *testing.T) {
	m := &Manager{root: t.TempDir()}
	p := VersionPolicy{Hours: 6, Mode: "scheduled", WindowsPort: "http://example.org"}
	if m.SaveVersionPolicy(p) == nil {
		t.Fatal("invalid port")
	}
	p.WindowsPort = "8000"
	check(t, m.SaveVersionPolicy(p))
	next := &Manager{root: m.root}
	if next.VersionStatus().Policy != p {
		t.Fatal("policy not restored")
	}
	r := &next.versionsState.report
	r.Products = []Software{{Source: "npm", Upgrade: true}}
	r.Checked = time.Now().Unix()
	r.Pending = true
	if next.StartPiUpdate() == nil {
		t.Fatal("duplicate")
	}
	r.Pending = false
	r.Policy.Mode = "check"
	if next.StartPiUpdate() == nil {
		t.Fatal("disabled")
	}
	r.Policy.Mode = "scheduled"
	r.Checked = 1
	if next.StartPiUpdate() == nil {
		t.Fatal("expired")
	}
	if strings.Contains(safeEvent.FindString("2020-01-01T10:00:00 Windows Pi verified: 1.2.3 private"), "private") {
		t.Fatal("unexpected log details")
	}
}
func TestStackSingleRequest(t *testing.T) {
	m := &Manager{root: t.TempDir()}
	p := VersionPolicy{Mode: "idle", Hours: 6, WindowsPort: "30141", WSLPort: "30142", Distro: "Ubuntu"}
	check(t, storeVersionJSON(m.root, "pi-policy.json", p))
	m.initVersions()
	v := &m.versionsState
	v.report.Products = []Software{{Source: "npm", Upgrade: true}, {Source: "npm", Upgrade: true}}
	v.report.Checked = time.Now().Unix()
	calls := 0
	v.read = func() PlanInfo { return PlanInfo{Ready: true, Adapter: true} }
	v.launch = func(name string) error {
		calls++
		if name != "pi-update-daily" {
			t.Fatal(name)
		}
		m.versionTick(time.Now())
		if v.watching {
			t.Fatal("observed unfinished request")
		}
		return nil
	}
	check(t, m.StartPiUpdate())
	if m.StartPiUpdate() == nil || calls != 1 || !m.VersionStatus().Pending {
		t.Fatal("duplicate schedule request")
	}
}
func TestLiveVersionInventory(t *testing.T) {
	if os.Getenv("WINPILOT_CHECK_VERSIONS") != "1" {
		t.Skip()
	}
	m := &Manager{root: filepath.Join(os.Getenv("LOCALAPPDATA"), "WinPilot")}
	p := readPlan()
	t.Logf("%+v", p)
	if !p.Ready || !p.Adapter {
		t.Error("scheduler not linked")
	}
	rows, msg := m.scanSoftware(VersionPolicy{Distro: "Ubuntu", WindowsPort: "30141", WSLPort: "30142", Scoop: true})
	t.Log(msg, len(rows))
	for _, s := range rows {
		if s.Source == "npm" || s.Source == "GitHub" || s.Name == "syncthing" {
			t.Log(s)
			if s.Installed == "" || s.Latest == "" || s.Name == "Pi Web" && s.Running == "" {
				t.Error("missing version")
			}
		}
	}
}
