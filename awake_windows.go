package main

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32      = windows.NewLazySystemDLL("kernel32.dll")
	createRequest = kernel32.NewProc("PowerCreateRequest")
	setRequest    = kernel32.NewProc("PowerSetRequest")
	clearRequest  = kernel32.NewProc("PowerClearRequest")
)

// REASON_CONTEXT, simple string variant. Reserve the entire union on both architectures.
type reasonContext struct {
	Version, Flags uint32
	Reason         *uint16
	unused         [2]uintptr
}

const systemRequired = 1 // PowerRequestSystemRequired, not DisplayRequired

func acquireAwake() (windows.Handle, error) {
	reason := reasonContext{Flags: 1, Reason: windows.StringToUTF16Ptr("WinPilot: keep background tasks running while idle")}
	raw, _, err := createRequest.Call(uintptr(unsafe.Pointer(&reason)))
	runtime.KeepAlive(reason)
	h := windows.Handle(raw)
	if h == windows.InvalidHandle || h == 0 {
		return 0, fmt.Errorf("PowerCreateRequest: %w", err)
	}
	if ok, _, err := setRequest.Call(raw, systemRequired); ok == 0 {
		windows.CloseHandle(h)
		return 0, fmt.Errorf("PowerSetRequest: %w", err)
	}
	return h, nil
}
func (m *Manager) releaseAwake() {
	if m.awake != 0 {
		if m.display {
			clearRequest.Call(uintptr(m.awake), 0)
			m.display = false
		}
		clearRequest.Call(uintptr(m.awake), systemRequired)
		windows.CloseHandle(m.awake)
		m.awake = 0
	}
}

// The marker stores the preference only. A live kernel handle is required for the UI to show On.
func (m *Manager) Awake(on, change bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false, os.ErrClosed
	}
	if !change || on == m.policy.Enabled {
		return m.policy.Enabled, nil
	}
	err := m.applyPolicy(Policy{Enabled: on})
	return m.awake != 0, err
}
