package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

type Policy struct {
	Enabled bool  `json:"enabled"`
	ACOnly  bool  `json:"acOnly"`
	Display bool  `json:"display"`
	Until   int64 `json:"until"`
}

func (p Policy) wanted(now time.Time, ac bool) bool {
	return p.Enabled && (!p.ACOnly || ac) && (p.Until == 0 || now.Unix() < p.Until)
}
func (m *Manager) syncPower(now time.Time, ac bool) error {
	if m.policy.Until > 0 && now.Unix() >= m.policy.Until {
		m.policy = Policy{}
	}
	if !m.policy.wanted(now, ac) {
		m.releaseAwake()
		return nil
	}
	if m.awake != 0 && m.display == m.policy.Display {
		return nil
	}
	h, err := acquireAwake()
	if err != nil {
		return err
	}
	if m.policy.Display {
		if ok, _, err := setRequest.Call(uintptr(h), 0); ok == 0 {
			clearRequest.Call(uintptr(h), systemRequired)
			windows.CloseHandle(h)
			return err
		}
	}
	m.releaseAwake()
	m.awake = h
	m.display = m.policy.Display
	return nil
}
func (m *Manager) SetPower(on, ac, display bool, minutes int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return os.ErrClosed
	}
	if minutes < -1 || minutes > 1440 {
		return errors.New("防睡眠时长须在 0 到 1440 分钟之间")
	}
	p := Policy{Enabled: on, ACOnly: ac, Display: display}
	if minutes == -1 && on {
		if m.policy.Until <= time.Now().Unix() {
			return errors.New("计时已结束")
		}
		p.Until = m.policy.Until
	}
	if minutes > 0 {
		p.Until = time.Now().Add(time.Duration(minutes) * time.Minute).Unix()
	}
	if !on {
		p = Policy{}
	}
	return m.applyPolicy(p)
}
func (m *Manager) applyPolicy(p Policy) error {
	old := m.policy
	m.policy = p
	now := time.Now()
	ac := supply() == "接通电源"
	if err := m.syncPower(now, ac); err != nil {
		m.policy = old
		return err
	}
	path := filepath.Join(m.root, "keep-awake.enabled")
	var err error
	if !p.Enabled {
		err = os.Remove(path)
		if os.IsNotExist(err) {
			err = nil
		}
	} else {
		b, _ := json.Marshal(p)
		err = os.WriteFile(path+".tmp", b, 0600)
		if err == nil {
			err = os.Rename(path+".tmp", path)
		}
	}
	if err != nil {
		m.policy = old
		_ = m.syncPower(now, ac)
		return err
	}
	m.powerWarning = ""
	return nil
}
func (m *Manager) restoreAwake() error {
	b, err := os.ReadFile(filepath.Join(m.root, "keep-awake.enabled"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if string(b) == "1\n" || string(b) == "1" {
		m.policy = Policy{Enabled: true}
	} else if err = json.Unmarshal(b, &m.policy); err != nil {
		m.policy = Policy{}
		return err
	}
	return m.syncPower(time.Now(), supply() == "接通电源")
}
