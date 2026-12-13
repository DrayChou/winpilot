package main

import (
	"fmt"
	"os"
	"time"
	"unsafe"
)

var (
	systemTimes  = kernel32.NewProc("GetSystemTimes")
	memoryStatus = kernel32.NewProc("GlobalMemoryStatusEx")
	tickCount    = kernel32.NewProc("GetTickCount64")
	powerStatus  = kernel32.NewProc("GetSystemPowerStatus")
)

type cpuSample struct{ idle, kernel, user uint64 }
type Overview struct {
	Host       string `json:"host"`
	Uptime     string `json:"uptime"`
	CPU        int    `json:"cpu"`
	Memory     int    `json:"memory"`
	MemoryText string `json:"memoryText"`
	Supply     string `json:"supply"`
	Active     bool   `json:"active"`
	Policy     Policy `json:"policy"`
	Warning    string `json:"warning"`
}

func supply() string {
	var status [12]byte
	if ok, _, _ := powerStatus.Call(uintptr(unsafe.Pointer(&status))); ok != 0 {
		switch status[0] {
		case 0:
			return "电池"
		case 1:
			return "接通电源"
		}
	}
	return "供电未知"
}
func (m *Manager) Overview() (Overview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	host, _ := os.Hostname()
	r := Overview{Host: host, CPU: -1, Supply: supply(), Active: m.awake != 0, Policy: m.policy, Warning: m.powerWarning}
	var cur cpuSample
	if ok, _, err := systemTimes.Call(uintptr(unsafe.Pointer(&cur.idle)), uintptr(unsafe.Pointer(&cur.kernel)), uintptr(unsafe.Pointer(&cur.user))); ok == 0 {
		return r, err
	}
	prev := m.cpu
	m.cpu = cur
	total := cur.kernel - prev.kernel + cur.user - prev.user
	if prev.kernel != 0 && total > 0 && cur.idle-prev.idle <= total {
		r.CPU = 100 - int((cur.idle-prev.idle)*100/total)
	}
	var mem struct {
		size, load  uint32
		total, free uint64
		other       [5]uint64
	}
	mem.size = uint32(unsafe.Sizeof(mem))
	if ok, _, err := memoryStatus.Call(uintptr(unsafe.Pointer(&mem))); ok == 0 {
		return r, err
	}
	r.Memory = int(mem.load)
	r.MemoryText = fmt.Sprintf("%.1f / %.1f GiB", float64(mem.total-mem.free)/(1<<30), float64(mem.total)/(1<<30))
	ms, _, _ := tickCount.Call()
	r.Uptime = (time.Duration(ms) * time.Millisecond).Truncate(time.Second).String()
	return r, nil
}
