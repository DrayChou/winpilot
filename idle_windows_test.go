package main

import (
	"strings"
	"testing"
	"time"
)

func TestRetryWindow(t *testing.T) {
	now := time.Date(2026, 12, 14, 3, 35, 0, 0, time.Local)
	last := now.Add(-9 * time.Minute)
	r := VersionReport{Plan: PlanInfo{Ready: true, Adapter: true, Last: last.Format(time.DateTime), Result: 3}, Policy: VersionPolicy{Hours: 6, Mode: "idle"}, Products: []Software{{Source: "npm", Upgrade: true}}}
	if !retryAfter(r, time.Time{}, now).Equal(last.Add(15*time.Minute)) || !retryAfter(r, now, now).Equal(now.Add(15*time.Minute)) {
		t.Fatal("cooldown")
	}
	for _, change := range []func(*VersionReport){func(x *VersionReport) { x.Plan.Running = true }, func(x *VersionReport) { x.Policy.Hours = 0 }, func(x *VersionReport) { x.Policy.Mode = "check" }, func(x *VersionReport) { x.Plan.Result = 1 }, func(x *VersionReport) { x.Products = nil }, func(x *VersionReport) { x.Plan.Last = last.Add(-24 * time.Hour).Format(time.DateTime) }} {
		x := r
		change(&x)
		if !retryAfter(x, time.Time{}, now).IsZero() {
			t.Fatal("invalid retry")
		}
	}
}
func TestIndependentVerification(t *testing.T) {
	a := Software{Group: "Windows", Name: "Pi Web", Source: "npm", Latest: "1.1.0", Installed: "1.0.0", Running: "1.0.0", Upgrade: true}
	b := a
	b.Group = "WSL"
	c := b
	c.Installed = b.Latest
	verify := func() string {
		return verification([]Software{a, b}, []Software{a, c}, PlanInfo{Ready: true, Result: 3})
	}
	if strings.Contains(verify(), "已复核") {
		t.Fatal("old running version")
	}
	c.Running = c.Installed
	if s := verify(); !strings.Contains(s, "已复核：WSL Pi Web 1.1.0") || strings.Contains(s, "Windows") {
		t.Fatal(s)
	}
}
func TestIdleSummary(t *testing.T) {
	for json, want := range map[string]string{`{}`: "状态未知", `{"runningSessionIds":[],"awaitingInputSessionIds":[],"subagentsActiveSessionIds":[]}`: "空闲", `{"runningSessionIds":["private"],"awaitingInputSessionIds":[],"subagentsActiveSessionIds":["private"]}`: "运行 1、子任务 1"} {
		if got := activityText([]byte(json)); got != want {
			t.Fatal(got)
		}
	}
}
