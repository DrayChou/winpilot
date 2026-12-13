package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

type VersionPolicy struct {
	Hours       int    `json:"hours"`
	Mode        string `json:"mode"`
	Distro      string `json:"distro"`
	WindowsPort string `json:"windowsPort"`
	WSLPort     string `json:"wslPort"`
	Scoop       bool   `json:"scoop"`
}
type PlanInfo struct {
	Independent bool   `json:"independent"`
	Ready       bool   `json:"ready"`
	Running     bool   `json:"running"`
	Adapter     bool   `json:"adapter"`
	Last        string `json:"last"`
	Next        string `json:"next"`
	Result      int64  `json:"result"`
}
type VersionReport struct {
	Activity string        `json:"activity"`
	RetryAt  int64         `json:"retryAt"`
	Policy   VersionPolicy `json:"policy"`
	Plan     PlanInfo      `json:"plan"`
	Products []Software    `json:"products"`
	Checked  int64         `json:"checked"`
	Checking bool          `json:"checking"`
	Pending  bool          `json:"pending"`
	Notice   string        `json:"notice"`
	Details  string        `json:"details"`
	Outcome  string        `json:"outcome"`
}
type versionState struct {
	sync.Mutex
	report       VersionReport
	initialized  bool
	nextPlan     time.Time
	watching     bool
	baseline     string
	requested    time.Time
	lastRetry    time.Time
	sampling     bool
	nextSample   time.Time
	samplePolicy VersionPolicy
	activity     string
	launching    bool
	read         func() PlanInfo
	launch       func(string) error
}

// The caller never supplies the executable, task name or arguments. Refuse unrelated same-name plans.
const planScript = `$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
$t=Get-ScheduledTask -TaskPath '\' -TaskName 'pi-update-daily'
$me=[Security.Principal.WindowsIdentity]::GetCurrent()
$base=Join-Path $env:LOCALAPPDATA 'PiStackMaintenance'
$path=Join-Path $base 'update-windows.ps1'
$wrapper=Join-Path $base 'run-hidden-wait.vbs'
$valid=($t.Principal.UserId -in @($me.Name,$me.User.Value,$env:USERNAME) -and $t.Principal.RunLevel -eq 'Limited' -and $t.Actions.Count -eq 1 -and $t.Actions[0].Execute -eq (Join-Path $env:SystemRoot 'System32\wscript.exe') -and $t.Actions[0].Arguments -eq ('//B "'+$wrapper+'" "'+$path+'"') -and $t.Settings.Enabled -and $t.Settings.AllowDemandStart -and $t.Settings.MultipleInstances -eq 'IgnoreNew')
if(!$valid){exit 2}
$i=Get-ScheduledTaskInfo -InputObject $t
[pscustomobject]@{independent=[bool](Select-String -Path $path -SimpleMatch 'WinPilot independent components v1' -Quiet);ready=$true;running=($t.State -in 'Running','Queued');adapter=[bool](Select-String -Path $path -SimpleMatch 'WinPilot policy v1' -Quiet);last=$(if($i.LastRunTime){$i.LastRunTime.ToString('yyyy-MM-dd HH:mm:ss')}else{''});next=$(if($i.NextRunTime){$i.NextRunTime.ToString('yyyy-MM-dd HH:mm:ss')}else{''});result=[long]$i.LastTaskResult}|ConvertTo-Json -Compress`

func readPlan() PlanInfo {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", planScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	b, err := cmd.Output()
	var p PlanInfo
	if err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p
}
func storeVersionJSON(root, file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	path := filepath.Join(root, file)
	_, err = os.Stat(path)
	return writeTempAndReplace(path, b, err == nil)
}
func readPolicy(root string) (VersionPolicy, error) {
	var p VersionPolicy
	err := json.Unmarshal(readSmall(filepath.Join(root, "pi-policy.json")), &p)
	if err != nil {
		return p, err
	}
	return p, validatePolicy(p)
}
func (m *Manager) initVersions() {
	v := &m.versionsState
	v.Lock()
	defer v.Unlock()
	if v.initialized {
		return
	}
	v.initialized = true
	p, err := readPolicy(m.root)
	if err != nil {
		p = VersionPolicy{Mode: "scheduled"}
		if _, e := os.Stat(filepath.Join(m.root, "pi-policy.json")); e == nil {
			p.Mode = "check"
			v.report.Notice = "更新设置无效，请重新保存"
		}
	}
	var old VersionReport
	if err == nil && json.Unmarshal(readSmall(filepath.Join(m.root, "version-cache.json")), &old) == nil && old.Policy == p && slices.ContainsFunc(old.Products, func(s Software) bool { return s.Source == "GitHub" && s.Installed == appVersion }) {
		v.report.Products = old.Products
		v.report.Checked = old.Checked
		v.report.Outcome = old.Outcome
		v.report.Notice = old.Notice
		v.report.Details = old.Details
		v.report.Plan = old.Plan
	}
	v.report.Policy = p
	if v.report.Products == nil {
		v.report.Products = []Software{}
	}
}
func (m *Manager) VersionStatus() VersionReport {
	m.initVersions()
	v := &m.versionsState
	v.Lock()
	defer v.Unlock()
	r := v.report
	v.idleStatus(&r, time.Now())
	return r
}
func (m *Manager) SaveVersionPolicy(p VersionPolicy) error {
	if err := validatePolicy(p); err != nil {
		return err
	}
	m.initVersions()
	v := &m.versionsState
	v.Lock()
	defer v.Unlock()
	if v.report.Pending || v.report.Checking || v.watching {
		return errors.New("请等待当前检查或更新完成")
	}
	if p.Mode != v.report.Policy.Mode || p.Mode == "idle" {
		plan := readPlan()
		if !plan.Adapter || plan.Running {
			return errors.New("更新计划未接入策略或正在运行，未修改")
		}
	}
	if p.Mode == "idle" && (p.Distro != "Ubuntu" || p.WindowsPort != "30141" || p.WSLPort != "30142") {
		return errors.New("本机空闲策略需要同时检测 Ubuntu 和原计划的 30141、30142 端口")
	}
	if err := storeVersionJSON(m.root, "pi-policy.json", p); err != nil {
		return err
	}
	v.report.Policy = p
	v.report.Checked = 0
	v.report.Products = []Software{}
	v.nextPlan = time.Time{}
	return nil
}
func (m *Manager) CheckVersions() error {
	m.initVersions()
	v := &m.versionsState
	v.Lock()
	defer v.Unlock()
	if v.report.Checking || v.report.Pending || v.watching {
		return errors.New("已有检查或更新正在进行")
	}
	v.report.Checking = true
	go m.checkVersions(v.report.Policy, false)
	return nil
}
func piAvailable(rows []Software) bool {
	return slices.ContainsFunc(rows, func(s Software) bool { return s.Source == "npm" && s.Upgrade })
}
func verification(before, after []Software, plan PlanInfo) string {
	if !plan.Ready {
		return "无法复核计划任务"
	}
	if plan.Result == 3 {
		var done []string
		for _, s := range before {
			if s.Source != "npm" || !s.Upgrade {
				continue
			}
			for _, a := range after {
				if a.Group == s.Group && a.Name == s.Name && a.Installed != "" && !newer(s.Latest, a.Installed) && (a.Name != "Pi Web" || a.Running == a.Installed) {
					done = append(done, a.Group+" "+a.Name+" "+a.Installed)
				}
			}
		}
		if len(done) > 0 {
			return "已复核：" + strings.Join(done, "、") + "；其余步骤有延期"
		}
		return "原计划有步骤延期，请查看维护记录"
	}
	if plan.Result != 0 {
		return fmt.Sprintf("计划返回 %d，已重新检查版本", plan.Result)
	}
	matched := 0
	for _, s := range before {
		if s.Source != "npm" || !s.Upgrade {
			continue
		}
		matched++
		idx := slices.IndexFunc(after, func(v Software) bool { return v.Name == s.Name && v.Group == s.Group })
		if idx < 0 {
			return "更新后缺少版本信息"
		}
		a := after[idx]
		if a.Installed == "" || newer(s.Latest, a.Installed) || (a.Name == "Pi Web" && a.Running != a.Installed) {
			return "计划已结束，未确认全部升级，请查看记录"
		}
	}
	if matched == 0 {
		return "计划已结束，已重新检查版本"
	}
	return "更新前的目标版本已复核通过"
}

// Never return command output, credentials, or session IDs. Extract only known maintenance events.
var safeEvent = regexp.MustCompile(`^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d) (Windows Pi(?: Web)? (?:verified|unchanged): [0-9.]+|WSL maintenance: WSL updater exit [0-9]+|WSL maintenance (?:completed|deferred)|daily end failed=(?:True|False) deferred=(?:True|False)|WinPilot: (?:(?:Windows Web )?busy or unknown; deferred|check only; no install)|rollback verified: [0-9.]+|Update-Windows(?:Pi|Web):|smoke failed)`)

func maintenanceSummary() string {
	f, err := os.Open(filepath.Join(os.Getenv("LOCALAPPDATA"), "PiStackMaintenance", "update.log"))
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, e := f.Stat(); e == nil && info.Size() > 65536 {
		_, _ = f.Seek(-65536, 2)
	}
	b := make([]byte, 65536)
	n, _ := f.Read(b)
	var lines []string
	for _, line := range strings.Split(string(b[:n]), "\n") {
		if x := safeEvent.FindString(line); x != "" {
			lines = append(lines, x)
		}
	}
	return strings.Join(lines[max(0, len(lines)-10):], "\n")
}
func (m *Manager) checkVersions(cfg VersionPolicy, verify bool) {
	plan := readPlan()
	rows, msg := m.scanSoftware(cfg)
	details := maintenanceSummary()
	v := &m.versionsState
	v.Lock()
	defer v.Unlock()
	r := &v.report
	if plan.Running {
		r.Outcome = "原计划正在执行，等待结束后复核"
		if len(r.Products) > 0 {
			rows = r.Products
		} // Preserve the pre-update targets until verification.
	} else if verify || (r.Plan.Last != "" && plan.Last != r.Plan.Last) {
		r.Outcome = verification(r.Products, rows, plan)
	}
	r.Products = rows
	r.Notice = msg
	r.Details = details
	r.Checked = time.Now().Unix()
	r.Checking = false
	r.Plan = plan
	r.Pending = plan.Running
	v.nextPlan = time.Now().Add(time.Minute)
	if plan.Running {
		v.nextPlan = time.Time{}
	}
	if err := storeVersionJSON(m.root, "version-cache.json", *r); err != nil {
		r.Notice += " 版本缓存写入失败"
	}
}
func (m *Manager) StartPiUpdate() error { return m.startPi(false) }
func (m *Manager) startPi(retry bool) error {
	m.initVersions()
	v := &m.versionsState
	v.Lock()
	r := &v.report
	age := time.Since(time.Unix(r.Checked, 0))
	if r.Checking || r.Pending || v.watching || v.launching || r.Policy.Mode == "check" || !piAvailable(r.Products) || r.Checked == 0 || age < 0 || age > 24*time.Hour || retry && (r.Policy.Mode != "idle" || r.Policy.Hours == 0) {
		v.Unlock()
		return errors.New("没有可用更新、未允许安装或任务忙，请重新检查")
	}
	r.Pending = true
	v.launching = true
	cfg := r.Policy
	read, launch := v.read, v.launch
	if read == nil {
		read = readPlan
	}
	if launch == nil {
		launch = scheduleWake
	}
	v.Unlock()
	plan := read()
	var err error
	if retry && (plan.Result != 3 || plan.Last == "" || !strings.HasPrefix(plan.Last, time.Now().Format(time.DateOnly))) {
		err = errors.New("延期状态已变化，跳过自动重试")
	} else if !plan.Ready || !plan.Adapter || plan.Running {
		err = errors.New("计划不可用、未接入策略或正在运行")
	} else if policy, e := readPolicy(m.root); e != nil || policy != cfg {
		err = errors.New("请先保存并核对更新策略")
	} else {
		err = launch("pi-update-daily")
	}
	v.Lock()
	defer v.Unlock()
	v.launching = false
	if err != nil {
		r.Pending = false
		r.Outcome = err.Error()
		return err
	}
	v.baseline = plan.Last
	v.requested = time.Now()
	v.nextPlan = time.Time{}
	r.Outcome = "已请求原计划，等待执行和版本复核"
	return nil
}

// Poll the scheduler only for opted-in users. No separate timer starts an install at the daily trigger.
func (m *Manager) versionTick(now time.Time) {
	v := &m.versionsState
	if !v.TryLock() {
		return
	}
	defer v.Unlock()
	r := &v.report
	if !v.initialized || r.Checking || v.watching || v.launching {
		return
	}
	auto := r.Policy.Hours > 0
	if !r.Pending && auto && (r.Checked == 0 || now.Unix()-r.Checked >= int64(r.Policy.Hours*3600) || now.Unix() < r.Checked) {
		r.Checking = true
		go m.checkVersions(r.Policy, false)
		return
	}
	if (!r.Pending && (!auto || !r.Plan.Ready)) || now.Before(v.nextPlan) {
		return
	}
	v.watching = true
	go m.observePlan()
}
func (m *Manager) observePlan() {
	p := readPlan()
	v := &m.versionsState
	v.Lock()
	defer v.Unlock()
	v.watching = false
	now := time.Now()
	v.nextPlan = now.Add(5 * time.Minute)
	r := &v.report
	if r.Checking {
		return
	}
	if !p.Ready {
		if r.Pending {
			r.Pending = false
			r.Outcome = "计划状态不可用，请手动复核"
		}
		return
	}
	if p.Running {
		r.Pending = true
		r.Plan = p
		v.nextPlan = now.Add(10 * time.Second)
		return
	}
	if r.Pending && !v.requested.IsZero() && p.Last == v.baseline && !r.Plan.Running {
		if now.Sub(v.requested) < time.Minute {
			v.nextPlan = now.Add(5 * time.Second)
		} else {
			r.Pending = false
			r.Outcome = "未观察到计划启动，请检查任务计划程序"
			v.requested = time.Time{}
		}
		return
	}
	if r.Pending || r.Plan.Last != p.Last || r.Plan.Running {
		v.requested = time.Time{}
		r.Pending = false
		r.Checking = true
		go m.checkVersions(r.Policy, true)
		return
	}
	r.Plan = p
	due := retryAfter(*r, v.lastRetry, now)
	if !due.IsZero() && now.Before(due) && due.Before(v.nextPlan) {
		v.nextPlan = due
	}
	if !due.IsZero() && !now.Before(due) {
		v.lastRetry = now
		go m.startPi(true)
	}
}
