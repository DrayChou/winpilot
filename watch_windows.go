package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// A watch has no owned PID. Windows remains the sole launcher. A successful
// scheduler request isn't proof of readiness; only the next probe can be.
type watchState struct {
	checking           bool
	failures, attempts int
	after              time.Time
}

func healthy(result string) bool { return result == "HTTP 正常" || result == "端口在线" }
func hasWake(t Task) bool        { return strings.Trim(strings.TrimSpace(t.Command), `\`) != "" }
func scheduleWake(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), `System32\schtasks.exe`), "/Run", "/TN", `\`+strings.TrimLeft(name, `\`))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
func (m *Manager) watchAction(e *entry, action string) error {
	if (action == "wake" || action == "resume") && !hasWake(e.Task) {
		return errors.New("仅监测任务，请先选择唤醒计划")
	}
	switch action {
	case "pause", "resume":
		if action == "resume" && e.Task.Health == "" {
			return errors.New("请先填写健康检查地址")
		}
		prev := e.Task.Auto
		e.Task.Auto = action == "resume"
		if err := m.persist(); err != nil {
			e.Task.Auto = prev
			return err
		}
		e.watch.attempts = 0
		e.watch.failures = 0
		e.nextProbe = time.Time{}
		if e.Task.Auto {
			m.note(e, "已启用离线唤醒")
		} else {
			m.note(e, "已暂停 WinPilot 自动唤醒，不影响 Windows 原计划")
		}
		return nil
	case "check", "wake":
		if e.watch.checking {
			return errors.New("正在检查，请稍候")
		}
		if e.Task.Health == "" {
			return errors.New("请先配置本机健康检查地址")
		}
		m.checkWatch(e, action)
		return nil
	default:
		return errors.New("外部服务仅支持检查、唤醒和暂停自动唤醒")
	}
}
func (m *Manager) checkWatch(e *entry, action string) {
	manual := action == "wake"
	if e.watch.checking || e.Task.Health == "" {
		return
	}
	e.watch.checking = true
	target := e.Task.Health
	go func() {
		result := probe(target)
		now := time.Now()
		m.mu.Lock()
		defer m.mu.Unlock()
		defer func() { e.watch.checking = false; e.nextProbe = time.Now().Add(10 * time.Second) }()
		if m.closed || m.find(e.Task.ID) != e {
			return
		}
		w := &e.watch
		was := e.Health
		e.Health = result
		e.Checked = now.Format("15:04:05")
		if healthy(result) {
			if !healthy(was) {
				e.Result = ""
				m.note(e, "在线 · "+result)
			}
			e.State = "在线"
			w.failures = 0
			w.attempts = 0
			if manual {
				e.Result = "服务已在线，未重复启动"
				m.note(e, e.Result)
			}
			return
		}
		if was != result {
			m.note(e, "检查失败 · "+result)
		}
		if action == "check" {
			if e.State == "在线" || e.State == "待检查" {
				e.State = "离线"
			}
			return
		}
		w.failures++
		e.State = "离线"
		if !manual && (!e.Task.Auto || w.failures < 3) {
			return
		}
		if !hasWake(e.Task) {
			return
		}
		if now.Before(w.after) && (!manual || w.attempts > 0) {
			e.State = "等待恢复"
			if manual {
				e.Result = "唤醒冷却中"
			}
			return
		}
		// Never race another process listening on this port, even if HTTP is unhealthy.
		addr, _, _ := endpoint(target)
		if listening(addr) {
			e.State = "接口异常"
			e.Result = "端口仍有监听，不强制重启"
			return
		}
		if !manual && w.attempts >= 3 {
			e.State = "重试暂停"
			return
		}
		if manual {
			w.attempts = 0
		}
		w.attempts++
		w.after = now.Add(time.Duration(w.attempts) * time.Minute)
		e.State = "唤醒中"
		e.Result = "请求 Windows 运行计划任务"
		m.note(e, fmt.Sprintf("唤醒请求 %d · %s", w.attempts, e.Task.Command))
		name := e.Task.Command
		wake := m.wake
		if wake == nil {
			wake = scheduleWake
		}
		m.mu.Unlock()
		err := wake(name)
		m.mu.Lock()
		if err != nil {
			e.State = "唤醒失败"
			e.Result = err.Error()
		} else {
			e.State = "等待恢复"
			e.Result = "已请求唤醒，等待探测"
		}
		m.note(e, e.Result)
	}()
}
