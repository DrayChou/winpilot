package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

// The main waiter owns the transition to stopped/restarted. A timer must never
// act on a replacement process, even when its PID has been reused.
func (m *Manager) graceful(e *entry, action string, timeout time.Duration) error {
	dir := e.Task.Dir
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	m.note(e, "执行停止命令")
	helper, err := launch(e.Task.Stop, dir, "service", m.path(e))
	if err != nil {
		return fmt.Errorf("停止命令启动失败，原服务仍保留：%w", err)
	}
	e.pending = action
	e.State = "停止中"
	e.helper = helper
	target := e.proc
	e.deadline = time.AfterFunc(timeout, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if e.proc != target || m.closed {
			return
		}
		m.note(e, "停止超时，强制结束托管进程树")
		if err := target.stop(); err != nil {
			e.pending = ""
			e.State = "运行中"
			e.Result = err.Error()
			m.note(e, e.Result)
			e.cancelHelper()
		}
	})
	go func() {
		err := helper.wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		helper.close()
		if e.helper == helper {
			e.helper = nil
			if err != nil {
				m.note(e, "停止命令失败，等待超时："+err.Error())
			}
		}
	}()
	return nil
}
func (e *entry) cancelHelper() {
	if e.deadline != nil {
		e.deadline.Stop()
		e.deadline = nil
	}
	if e.helper != nil {
		e.helper.stop()
		e.helper = nil
	}
}
func (m *Manager) OpenWeb(id string) error {
	m.mu.Lock()
	e := m.find(id)
	if e == nil {
		m.mu.Unlock()
		return errors.New("任务不存在")
	}
	raw := e.Task.Health
	m.mu.Unlock()
	addr, _, err := endpoint(raw)
	if err != nil {
		return err
	}
	return mygo.Shell.OpenExternal("http://" + addr + "/")
}

// Windows job accounting includes child processes. Memory is committed bytes,
// not working set. CPU is normalized to the machine's logical processor count.
type sample struct {
	at    time.Time
	cpu   int64
	value string
}

func (e *entry) usage(now time.Time) string {
	if e.proc == nil {
		return ""
	}
	age := now.Sub(e.started).Truncate(time.Second).String()
	if e.proc.job == 0 {
		return age
	}
	if now.Sub(e.stats.at) < 3*time.Second {
		return e.stats.value
	}
	var totals struct {
		user, kernel, periodUser, periodKernel int64
		faults, processes, active, terminated  uint32
	}
	err := windows.QueryInformationJobObject(e.proc.job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&totals)), uint32(unsafe.Sizeof(totals)), nil)
	if err != nil {
		return age
	}
	cpu := totals.user + totals.kernel
	value := age
	if !e.stats.at.IsZero() {
		value += fmt.Sprintf(" · CPU %.1f%%", float64(cpu-e.stats.cpu)*10000/float64(now.Sub(e.stats.at))/float64(runtime.NumCPU()))
	}
	var mem [2]uint64
	if windows.QueryInformationJobObject(e.proc.job, 28, uintptr(unsafe.Pointer(&mem)), uint32(unsafe.Sizeof(mem)), nil) == nil {
		value += fmt.Sprintf(" · 提交 %.1f MB", float64(mem[0])/(1<<20))
	}
	e.stats = sample{now, cpu, value}
	return value
}
