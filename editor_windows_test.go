package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEditorRoundTrip(t *testing.T) {
	m, err := load(t.TempDir())
	check(t, err)
	p := filepath.Join(t.TempDir(), "示例.json")
	original := []byte("\xef\xbb\xbf{\r\n  \"example\": 1234567890123456789\r\n}\r\n")
	check(t, os.WriteFile(p, original, 0600))
	if _, err = m.ReadConfig(p, ""); err == nil {
		t.Fatal("unlinked source")
	}
	check(t, m.writeCatalog([]ConfigLink{{Group: "demo", Path: p}}))
	doc, err := m.ReadConfig(p, "")
	check(t, err)
	if m.SaveConfig(p, doc.Revision, "{", false) == nil {
		t.Fatal("invalid JSON")
	}
	next := "{\n  \"example\": 2\n}\n"
	check(t, m.SaveConfig(p, doc.Revision, next, false))
	fresh, err := m.ReadConfig(p, "")
	check(t, err)
	if fresh.Text != next || len(fresh.Versions) != 1 {
		t.Fatal(fresh)
	}
	if m.SaveConfig(p, doc.Revision, "{}", false) == nil {
		t.Fatal("stale write")
	}
	enc, err := os.ReadFile(filepath.Join(m.backupDir(p), fresh.Versions[0]))
	check(t, err)
	if bytes.Contains(enc, []byte("example")) {
		t.Fatal("plaintext backup")
	}
	old, err := m.ReadConfig(p, fresh.Versions[0])
	check(t, err)
	check(t, m.SaveConfig(p, fresh.Revision, old.Text, false))
	b, err := os.ReadFile(p)
	check(t, err)
	if !bytes.Equal(b, original) {
		t.Fatal("round trip changed BOM or CRLF")
	}
	if _, err = m.ReadConfig(p, "../test"); err == nil {
		t.Fatal("invalid version")
	}
	for range 21 {
		check(t, m.SaveConfig(p, doc.Revision, "", true))
	}
	versions, err := m.versions(p)
	check(t, err)
	if len(versions) != 20 {
		t.Fatal(len(versions))
	}
}
func TestSyntax(t *testing.T) {
	for ext, s := range map[string]string{".xml": "<a/><b/>", ".yaml": "key: [", ".json": "["} {
		if checkSyntax("file"+ext, s) == nil {
			t.Fatal(ext)
		}
	}
}
func TestTimeoutRestores(t *testing.T) {
	m := fixture(t, Task{Mode: "service", Command: `ping.exe -n 60 127.0.0.1`, Update: `ping.exe -n 60 127.0.0.1`})
	m.updateLimit = 150 * time.Millisecond
	id := m.Rows()[0].Task.ID
	check(t, m.Action(id, "start"))
	check(t, m.Action(id, "update"))
	r := until(t, m, "运行中")
	if !strings.Contains(r.Result, "超时") {
		t.Fatal(r)
	}
	check(t, m.Action(id, "stop"))
	until(t, m, "已停止")
}
