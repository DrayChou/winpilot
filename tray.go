package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
)

func (m *Manager) trayMenu(show func(), previous string) (*mygo.Menu, string) {
	rows := m.Rows()
	var key strings.Builder
	key.WriteString("tasks:")
	for _, r := range rows {
		fmt.Fprintf(&key, "%q%q%q%d", r.Task.ID, r.Task.Name, fmt.Sprint(r.State, r.Task.Mode, r.Task.Auto, hasWake(r.Task), r.Task.Health != ""), r.PID)
	}
	if key.String() == previous {
		return nil, previous
	}
	items := []*mygo.MenuItem{{Label: "打开 WinPilot", Click: func(*mygo.MenuItem, *mygo.Window) { show() }}}
	for _, r := range rows {
		item := func(label, action string) *mygo.MenuItem {
			return &mygo.MenuItem{Label: label, Click: func(*mygo.MenuItem, *mygo.Window) {
				if err := m.Action(r.Task.ID, action); err != nil {
					mygo.Dialog.Error("WinPilot", err.Error())
				}
			}}
		}
		options := []*mygo.MenuItem{item("启动", "start")}
		if r.Task.Mode == "watch" {
			options = []*mygo.MenuItem{item("立即检查", "check")}
			options[0].Disabled = r.Task.Health == ""
			if hasWake(r.Task) && r.Task.Health != "" {
				options = append(options, item("唤醒", "wake"))
				if r.Task.Auto {
					options = append(options, item("暂停自动唤醒", "pause"))
				} else {
					options = append(options, item("启用自动唤醒", "resume"))
				}
			}
		} else if r.PID != 0 {
			options = []*mygo.MenuItem{item("停止", "stop"), item("重启", "restart")}
		} else if strings.HasPrefix(r.State, "等待") {
			options = append(options, item("取消等待", "stop"))
		}
		items = append(items, &mygo.MenuItem{Label: r.Task.Name + " · " + r.State, Submenu: options, Disabled: r.State == "更新中" || r.State == "停止中"})
	}
	items = append(items, &mygo.MenuItem{Label: "停止托管任务并退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }})
	return mygo.NewMenu(items), key.String()
}
