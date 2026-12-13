package main

import "testing"

func TestAwakeLifecycle(t *testing.T) {
	root := t.TempDir()
	m, err := load(root)
	check(t, err)
	defer m.shutdown()
	check(t, m.restoreAwake())
	if m.awake != 0 {
		t.Fatal("unexpected default")
	}
	on, err := m.Awake(true, true)
	check(t, err)
	if !on || m.awake == 0 {
		t.Fatal("no kernel request")
	}
	h := m.awake
	_, err = m.Awake(true, true)
	check(t, err)
	if m.awake != h {
		t.Fatal("duplicate request")
	}
	m.shutdown()
	if m.awake != 0 {
		t.Fatal("request not released")
	}
	next, err := load(root)
	check(t, err)
	defer next.shutdown()
	check(t, next.restoreAwake())
	if next.awake == 0 {
		t.Fatal("preference lost")
	}
	on, err = next.Awake(false, true)
	check(t, err)
	check(t, next.restoreAwake())
	if on || next.awake != 0 {
		t.Fatal("not disabled")
	}
}
func TestDistros(t *testing.T) {
	for _, s := range []string{"bad&cmd", "%path%", "x\"", "a|b"} {
		if distroName.MatchString(s) {
			t.Fatal(s)
		}
	}
	names, err := new(Manager).Distros()
	check(t, err)
	t.Log(names)
}
