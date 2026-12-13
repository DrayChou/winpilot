package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var distroName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}._ -]*$`)

type Distribution struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	Default bool   `json:"isDefault"`
	Running bool   `json:"running"`
	Managed bool   `json:"managed"`
}

func distributions() ([]Distribution, error) {
	list := []Distribution{}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Lxss`, registry.READ)
	if err == registry.ErrNotExist {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	defer k.Close()
	def, _, _ := k.GetStringValue("DefaultDistribution")
	keys, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	for _, id := range keys {
		d, err := registry.OpenKey(k, id, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		name, _, err := d.GetStringValue("DistributionName")
		version, _, _ := d.GetIntegerValue("Version")
		d.Close()
		if err == nil && distroName.MatchString(name) {
			list = append(list, Distribution{Name: name, Version: int(version), Default: strings.EqualFold(id, def), Managed: strings.HasPrefix(strings.ToLower(name), "docker-desktop")})
		}
	}
	slices.SortFunc(list, func(a, b Distribution) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}
func (m *Manager) Distros() ([]string, error) {
	list, err := distributions()
	names := []string{}
	for _, d := range list {
		names = append(names, d.Name)
	}
	return names, err
}
func decodeWSL(b []byte) string {
	if len(b) > 1 && (b[1] == 0 || b[0] == 0xff && b[1] == 0xfe) {
		units := make([]uint16, len(b)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(b[i*2:])
		}
		return strings.TrimPrefix(string(utf16.Decode(units)), "\ufeff")
	}
	return string(b)
}
func wslExe() string { return filepath.Join(os.Getenv("SystemRoot"), `System32\wsl.exe`) }
func wsl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, wslExe(), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	b, err := cmd.CombinedOutput()
	s := strings.TrimSpace(decodeWSL(b))
	if err != nil {
		return "", fmt.Errorf("WSL: %w %s", err, s)
	}
	return s, nil
}
func (m *Manager) WSLList() ([]Distribution, error) {
	list, err := distributions()
	if err != nil || len(list) == 0 {
		return list, err
	}
	out, err := wsl("--list", "--running", "--quiet")
	if err != nil {
		return nil, err
	}
	for i := range list {
		for _, name := range strings.Split(out, "\n") {
			if strings.EqualFold(strings.TrimSpace(name), list[i].Name) {
				list[i].Running = true
			}
		}
	}
	return list, nil
}
func (m *Manager) WSLAction(name, action string) error {
	list, err := distributions()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(d Distribution) bool { return d.Name == name && !d.Managed }) {
		return errors.New("发行版不存在或由 Docker 管理")
	}
	switch action {
	case "terminal":
		// Do not redirect stdin/out to NUL as exec.Cmd does for nil streams.
		exe, err := windows.UTF16PtrFromString(wslExe())
		if err != nil {
			return err
		}
		line, err := windows.UTF16PtrFromString(`wsl.exe -d "` + name + `" --cd ~`)
		if err != nil {
			return err
		}
		var si windows.StartupInfo
		si.Cb = uint32(unsafe.Sizeof(si))
		var p windows.ProcessInformation
		if err := windows.CreateProcess(exe, line, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, nil, &si, &p); err != nil {
			return err
		}
		windows.CloseHandle(p.Thread)
		return windows.CloseHandle(p.Process)
	case "stop", "restart":
		if _, err = wsl("--terminate", name); err != nil || action == "stop" {
			return err
		}
	case "wake":
	default:
		return errors.New("未知 WSL 操作")
	}
	_, err = wsl("-d", name, "--exec", "/bin/true")
	return err
}
