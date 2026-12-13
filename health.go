package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Only explicit loopback endpoints. Never follow redirects, use system proxies or send credentials.
func endpoint(raw string) (addr, web string, err error) {
	port := raw
	invalid := errors.New("请填写本机端口或 http://127.0.0.1:端口/路径")
	if u, e := url.Parse(raw); e == nil && u.Scheme == "http" {
		if u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" {
			return "", "", invalid
		}
		port = u.Port()
		u.Host = "127.0.0.1:" + port
		web = u.String()
	}
	n, e := strconv.Atoi(port)
	if e != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return "", "", invalid
	}
	return "127.0.0.1:" + port, web, nil
}
func listening(addr string) bool {
	c, err := net.DialTimeout("tcp4", addr, 200*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

var localHTTP = &http.Client{Timeout: 1500 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// CheckEndpoint uses the same loopback-only validation as scheduled probes.
func (m *Manager) CheckEndpoint(raw string) string { return probe(raw) }
func probe(raw string) string {
	addr, web, err := endpoint(raw)
	if err != nil {
		return "地址无效"
	}
	if web == "" {
		if listening(addr) {
			return "端口在线"
		}
		return "未监听"
	}
	resp, err := localHTTP.Get(web)
	if err != nil {
		return "HTTP 无响应"
	}
	resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return "HTTP 正常"
	}
	return fmt.Sprintf("HTTP %d", resp.StatusCode)
}
func (m *Manager) inspect(e *entry, now time.Time) {
	if e.Task.Health == "" || now.Before(e.nextProbe) {
		return
	}
	e.nextProbe = now.Add(10 * time.Second)
	target := e.Task.Health
	go func() {
		result := probe(target)
		m.mu.Lock()
		defer m.mu.Unlock()
		if e.Task.Health == target {
			e.Health = result
		}
	}()
}
func (m *Manager) guard(e *entry) error {
	if e.Task.Health == "" {
		return nil
	}
	addr, _, err := endpoint(e.Task.Health)
	if err != nil {
		return err
	}
	for _, other := range m.entries {
		if other != e && other.proc != nil {
			used, _, _ := endpoint(other.Task.Health)
			if used == addr {
				return errors.New("同一端口已有托管任务")
			}
		}
	}
	if listening(addr) {
		return fmt.Errorf("%s 已有监听，未启动或接管", addr)
	}
	return nil
}
