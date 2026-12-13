package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type Scheduled struct {
	Demand    bool   `json:"demand"`
	Name      string `json:"name"`
	State     string `json:"state"`
	Triggers  string `json:"triggers"`
	Program   string `json:"program"`
	Arguments string `json:"arguments"`
	Dir       string `json:"dir"`
	Issue     string `json:"issue"`
}

// No user input is interpolated. Only inspect the current user's ordinary Exec tasks.
const readSchedules = `
$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
$me=[Security.Principal.WindowsIdentity]::GetCurrent()
$rows=@(Get-ScheduledTask | Where-Object {
 $_.TaskPath -notlike '\Microsoft\*' -and $_.Principal.UserId -in @($me.Name,$me.User.Value,$env:USERNAME) -and $_.Principal.RunLevel -eq 'Limited'
} | ForEach-Object {
 $a=@($_.Actions)
 if($a.Count -eq 1 -and $a[0].Execute){
  $triggers=@($_.Triggers | ForEach-Object { ($_.CimClass.CimClassName -replace '^MSFT_Task|Trigger$','') + $(if($_.Repetition.Interval){' '+$_.Repetition.Interval}) })
  [pscustomobject]@{name=($_.TaskPath+$_.TaskName).TrimStart('\');state=[string]$_.State;demand=[bool]($_.Settings.AllowDemandStart -and $_.Settings.Enabled -and $_.Settings.MultipleInstances -eq 'IgnoreNew');triggers=($triggers -join ', ');program=[Environment]::ExpandEnvironmentVariables($a[0].Execute.Trim('"'));arguments=[string]$a[0].Arguments;dir=[Environment]::ExpandEnvironmentVariables([string]$a[0].WorkingDirectory)}
 }
})
ConvertTo-Json -InputObject $rows -Compress
`

func (m *Manager) Schedules() ([]Scheduled, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", readSchedules)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("读取计划任务失败：%w", err)
	}
	list := []Scheduled{}
	if err = json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	for i := range list {
		s := &list[i]
		if s.Dir == "" {
			s.Dir = filepath.Join(os.Getenv("SystemRoot"), "System32")
		}
		if !filepath.IsAbs(s.Program) || !strings.EqualFold(filepath.Ext(s.Program), ".exe") || strings.ContainsAny(s.Program+s.Arguments+s.Dir, "\r\n\x00") || strings.Contains(s.Program, `"`) || !filepath.IsAbs(s.Dir) {
			s.Issue = "仅支持绝对路径 EXE 和单行参数"
		}
	}
	return list, nil
}

func commandLine(line, mode string) (string, string, error) {
	if mode != "native" {
		return filepath.Join(os.Getenv("SystemRoot"), `System32\cmd.exe`), `cmd.exe /d /s /c "` + line + `"`, nil
	}
	// Preserve the Task Scheduler argument string without a second CMD parse.
	p, rest, ok := strings.Cut(strings.TrimPrefix(line, `"`), `"`)
	if !ok || !strings.HasPrefix(line, `"`) || !filepath.IsAbs(p) || !strings.EqualFold(filepath.Ext(p), ".exe") || rest != "" && !strings.HasPrefix(rest, " ") {
		return "", "", fmt.Errorf("原生任务需要双引号包裹的 EXE 绝对路径")
	}
	return p, line, nil
}
