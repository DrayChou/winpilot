package main

import (
	_ "embed"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed resources/icon.png
var icon []byte

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func (m *Manager) Startup(on bool, change bool) (bool, error) {
	path, err := os.Executable()
	if err != nil {
		return false, err
	}
	value := `"` + path + `" --tray`
	access := uint32(registry.QUERY_VALUE)
	if change {
		access |= registry.SET_VALUE
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, access)
	if err != nil {
		return false, err
	}
	defer k.Close()
	current, _, err := k.GetStringValue("WinPilot")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return false, err
	}
	if !change {
		return current == value, nil
	}
	if on {
		if len(windows.StringToUTF16(value)) > 260 {
			return false, errors.New("程序路径过长，请移动到短路径")
		}
		err = k.SetStringValue("WinPilot", value)
	} else if current == value {
		err = k.DeleteValue("WinPilot")
	}
	return on, err
}
func (m *Manager) LLMDir() string {
	exe, _ := os.Executable()
	p := filepath.Dir(exe)
	for i := 0; i < 6; i++ {
		dir := filepath.Join(p, "local-llm")
		if _, err := os.Stat(filepath.Join(dir, "serve.ps1")); err == nil {
			return dir
		}
		p = filepath.Dir(p)
	}
	return ""
}

var dropped = mygo.NewEvent[[]string]("taskFiles")

func main() {
	app := mygo.App
	if !app.RequestSingleInstanceLock() {
		return
	}
	m, err := load(filepath.Join(os.Getenv("LOCALAPPDATA"), "WinPilot"))
	if err != nil {
		windows.MessageBox(0, windows.StringToUTF16Ptr(fmt.Sprint("无法读取任务配置，未启动任何任务：", err)), windows.StringToUTF16Ptr("WinPilot"), windows.MB_ICONERROR)
		return
	}
	if err := m.restoreAwake(); err != nil {
		windows.MessageBox(0, windows.StringToUTF16Ptr("无法恢复防睡眠请求："+err.Error()), windows.StringToUTF16Ptr("WinPilot"), windows.MB_ICONWARNING)
	}
	m.initVersions()
	mygo.Bind(m)
	app.WhenReady(func() {
		tray, err := mygo.NewTray(mygo.TrayOptions{Icon: icon, ToolTip: "WinPilot"})
		w := mygo.NewWindow(mygo.WindowOptions{Title: "WinPilot", Width: 1140, Height: 740, MinWidth: 850, MinHeight: 560, Hidden: err == nil && slices.Contains(os.Args, "--tray"), URL: "/", StateKey: "main"})
		w.OnFileDrop(func(e *mygo.FileDropEvent) { _ = dropped.Emit(w, e.Paths) })
		show := func() { w.Show(); w.Restore(); w.Focus() }
		app.OnSecondInstance(func(_ []string, _ string) { show() })
		quitting := false
		app.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
		previous := ""
		if err == nil {
			w.OnClose(func(ev *mygo.CloseEvent) {
				if !quitting {
					ev.PreventDefault()
					w.Hide()
				}
			})
			tray.OnClick(show)
			menu, key := m.trayMenu(show, previous)
			previous = key
			tray.SetMenu(menu)
		}
		go func() {
			for now := range time.Tick(time.Second) {
				m.tick(now)
				m.versionTick(now)
				if err == nil {
					menu, key := m.trayMenu(show, previous)
					if key != previous {
						tray.SetMenu(menu)
						previous = key
					}
				}
			}
		}()
	})
	app.OnQuit(m.shutdown)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
