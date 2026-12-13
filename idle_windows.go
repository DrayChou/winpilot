package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const retryGap = 15 * time.Minute

// Shared by the scheduler and the UI. This is a lower bound, not a reservation.
func retryAfter(r VersionReport, lastRetry, now time.Time) time.Time {
	p := r.Plan
	if !p.Ready || !p.Adapter || p.Running || p.Result != 3 || r.Pending || r.Policy.Mode != "idle" || r.Policy.Hours == 0 || !piAvailable(r.Products) {
		return time.Time{}
	}
	last, err := time.ParseInLocation(time.DateTime, p.Last, now.Location())
	if err != nil || last.After(now) || last.Format(time.DateOnly) != now.Format(time.DateOnly) {
		return time.Time{}
	}
	if lastRetry.After(last) {
		last = lastRetry
	}
	due := last.Add(retryGap)
	if due.Format(time.DateOnly) != now.Format(time.DateOnly) {
		return time.Time{}
	}
	return due
}

func activityText(b []byte) string {
	var v struct {
		Running  []string `json:"runningSessionIds"`
		Waiting  []string `json:"awaitingInputSessionIds"`
		Children []string `json:"subagentsActiveSessionIds"`
	}
	if json.Unmarshal(b, &v) != nil || v.Running == nil || v.Waiting == nil || v.Children == nil {
		return "状态未知"
	}
	var parts []string
	for _, s := range []struct {
		name string
		n    int
	}{{"运行", len(v.Running)}, {"等待输入", len(v.Waiting)}, {"子任务", len(v.Children)}} {
		if s.n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", s.name, s.n))
		}
	}
	if len(parts) == 0 {
		return "空闲"
	}
	return strings.Join(parts, "、")
}
func webActivity(port string) string {
	if port == "" {
		return "未配置"
	}
	resp, err := localVersionClient.Get("http://127.0.0.1:" + port + "/api/agent/running")
	if err != nil {
		return "状态未知"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "状态未知"
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return "状态未知"
	}
	return activityText(b)
}

// Only sample while the update page is visible. Never persist session data.
func (v *versionState) idleStatus(r *VersionReport, now time.Time) {
	p := r.Policy
	if p.Mode != "idle" || !r.Plan.Adapter {
		return
	}
	if due := retryAfter(*r, v.lastRetry, now); !due.IsZero() {
		r.RetryAt = due.Unix()
	}
	if v.samplePolicy == p {
		r.Activity = v.activity
	}
	if v.sampling || (v.samplePolicy == p && now.Before(v.nextSample)) {
		return
	}
	v.sampling = true
	go func() {
		win := webActivity(p.WindowsPort)
		guest := webActivity(p.WSLPort)
		v.Lock()
		defer v.Unlock()
		v.samplePolicy = p
		v.sampling = false
		v.nextSample = time.Now().Add(15 * time.Second)
		v.activity = "Windows Pi Web：" + win + "　·　WSL Pi Web：" + guest
	}()
}
