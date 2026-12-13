package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

type Task struct {
	Group    string `json:"group"`
	Priority int    `json:"priority"`
	Stop     string `json:"stop"`
	Health   string `json:"health"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Command  string `json:"command"`
	Dir      string `json:"dir"`
	Mode     string `json:"mode"`
	Auto     bool   `json:"auto"`
	Delay    int    `json:"delay"`
	Keep     bool   `json:"keep"`
	Update   string `json:"update"`
	Daily    string `json:"daily"`
	Last     string `json:"last"`
}
type Row struct {
	Checked string `json:"checked"`
	Usage   string `json:"usage"`
	Task    Task   `json:"task"`
	Health  string `json:"health"`
	State   string `json:"state"`
	PID     int    `json:"pid"`
	Result  string `json:"result"`
}
type entry struct {
	watch    watchState
	stats    sample
	helper   *process
	deadline *time.Timer
	timedOut bool
	Row
	proc                     *process
	next, started, nextProbe time.Time
	retries                  int
	pending                  string // requested action after the running shell exits
	restore                  bool
}
type Manager struct {
	versionsState versionState
	wake          func(string) error
	editorMu      sync.Mutex
	cpu           cpuSample
	policy        Policy
	display       bool
	powerWarning  string
	updateLimit   time.Duration
	mu            sync.Mutex
	root          string
	entries       []*entry
	closed        bool
	awake         windows.Handle
}

func validate(t Task) error {
	if t.Priority < 0 || t.Priority > 999 {
		return errors.New("启动顺序范围为 0 到 999")
	}
	if strings.TrimSpace(t.Name) == "" || (t.Mode != "watch" && strings.TrimSpace(t.Command) == "") || strings.ContainsAny(t.Command+t.Update+t.Dir+t.Stop, "\r\n\x00") {
		return errors.New("请输入名称和单行命令")
	}
	if t.Health != "" {
		if _, _, err := endpoint(t.Health); err != nil {
			return err
		}
	}
	if _, _, err := commandLine(t.Command, t.Mode); err != nil {
		return err
	}
	if t.Mode == "watch" && (t.Auto && (t.Health == "" || !hasWake(t)) || t.Daily != "" || t.Update != "" || t.Stop != "" || strings.ContainsAny(t.Command, `"/*?`)) {
		return errors.New("请填写 Windows 任务名称和本机健康检查地址，不配置更新或停止命令")
	}
	if !slices.Contains([]string{"service", "terminal", "once", "native", "watch"}, t.Mode) || t.Delay < 0 || t.Delay > 86400 || t.Keep && t.Mode != "service" {
		return errors.New("无效的运行方式、延迟或保活设置")
	}
	if t.Dir != "" && !filepath.IsAbs(t.Dir) {
		return errors.New("工作目录须使用绝对路径")
	}
	if t.Daily != "" {
		v, e := time.Parse("15:04", t.Daily)
		if e != nil || v.Format("15:04") != t.Daily || strings.TrimSpace(t.Update) == "" {
			return errors.New("定时更新需要更新命令和 HH:mm 时间")
		}
	}
	return nil
}
func load(root string) (*Manager, error) {
	m := &Manager{root: root}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(root, "tasks.json"))
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Task
	if err = json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	for _, t := range list {
		if err = validate(t); err != nil {
			return nil, err
		}
		if !validID(t.ID) || m.find(t.ID) != nil {
			return nil, errors.New("配置中的任务 ID 非法或重复")
		}
		e := &entry{Row: Row{Task: t, State: "已停止"}}
		m.entries = append(m.entries, e)
		if t.Mode == "watch" {
			e.resetWatch()
		} else if t.Auto {
			e.State = "等待启动"
			e.next = time.Now().Add(time.Duration(t.Delay) * time.Second)
		}
	}
	return m, nil
}
func validID(id string) bool {
	return len(id) == 26 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}
func (m *Manager) find(id string) *entry {
	for _, e := range m.entries {
		if e.Task.ID == id {
			return e
		}
	}
	return nil
}
func (m *Manager) persist() error {
	list := []Task{}
	for _, e := range m.entries {
		list = append(list, e.Task)
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(m.root, "tasks.json")
	if err = os.WriteFile(path+".tmp", b, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
func (m *Manager) Rows() []Row {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Row{}
	for _, e := range m.entries {
		r := e.Row
		r.Usage = e.usage(time.Now())
		out = append(out, r)
	}
	return out
}
func (m *Manager) Save(t Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := validate(t); err != nil {
		return err
	}
	for _, v := range m.entries {
		if v.Task.ID != t.ID && strings.EqualFold(v.Task.Name, t.Name) {
			return errors.New("任务名称重复")
		}
	}
	if t.ID == "" {
		t.ID = rand.Text()
		t.Last = ""
		added := &entry{Row: Row{Task: t, State: "已停止"}}
		if t.Mode == "watch" {
			added.resetWatch()
		}
		m.entries = append(m.entries, added)
		if err := m.persist(); err != nil {
			m.entries = m.entries[:len(m.entries)-1]
			return err
		}
		return nil
	}
	e := m.find(t.ID)
	if e == nil {
		return errors.New("任务不存在")
	}
	if e.proc != nil || e.watch.checking {
		return errors.New("请先停止任务或等待检查完成再编辑")
	}
	old := e.Task
	t.Last = old.Last
	e.Task = t
	if err := m.persist(); err != nil {
		e.Task = old
		return err
	}
	e.next = time.Time{}
	e.Health = ""
	e.nextProbe = time.Time{}
	e.State = "已停止"
	e.Checked = ""
	e.Result = ""
	if t.Mode == "watch" {
		e.resetWatch()
	}
	return nil
}
func (e *entry) resetWatch() {
	e.watch = watchState{after: time.Now().Add(time.Duration(e.Task.Delay) * time.Second)}
	e.State = "待检查"
	if e.Task.Health == "" {
		e.State = "待配置"
	}
}
func (m *Manager) path(e *entry) string { return filepath.Join(m.root, e.Task.ID+".log") }
func (m *Manager) note(e *entry, s string) {
	f, err := os.OpenFile(m.path(e), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err == nil {
		defer f.Close()
		fmt.Fprintf(f, "\r\n[%s] %s\r\n", time.Now().Format(time.DateTime), s)
	}
}
func (m *Manager) Log(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.find(id)
	if e == nil {
		return "", errors.New("任务不存在")
	}
	f, err := os.Open(m.path(e))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 65536 {
		f.Seek(-65536, io.SeekEnd)
	}
	b, err := io.ReadAll(f)
	return string(b), err
}
func (m *Manager) Action(id, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.find(id)
	if e == nil || m.closed {
		return errors.New("任务不存在或正在退出")
	}
	if e.pending != "" || e.State == "更新中" {
		return errors.New("操作进行中")
	}
	if e.Task.Mode == "watch" && action != "delete" {
		return m.watchAction(e, action)
	}
	switch action {
	case "delete":
		if e.proc != nil || e.watch.checking {
			return errors.New("请先停止任务")
		}
		old := m.entries
		m.entries = slices.Delete(slices.Clone(old), slices.Index(old, e), slices.Index(old, e)+1)
		if err := m.persist(); err != nil {
			m.entries = old
			return err
		}
		return nil
	case "start":
		if e.proc != nil {
			return errors.New("已经在运行")
		}
	case "update":
		if strings.TrimSpace(e.Task.Update) == "" {
			return errors.New("未配置更新命令")
		}
	case "restart", "stop":
	default:
		return errors.New("未知操作")
	}
	e.retries = 0
	return m.request(e, action)
}
func (m *Manager) request(e *entry, action string) error {
	if e.proc != nil {
		if e.Task.Mode == "service" && strings.TrimSpace(e.Task.Stop) != "" {
			return m.graceful(e, action, 15*time.Second)
		}
		if err := e.proc.stop(); err != nil {
			return err
		}
		e.pending = action
		e.State = "停止中"
		return nil
	}
	e.next = time.Time{}
	if action == "stop" {
		e.State = "已停止"
		return nil
	}
	return m.run(e, action == "update")
}

// Caller holds mu. Exactly one waiter owns each process and cleans up its handles.
func (m *Manager) run(e *entry, update bool) error {
	e.next = time.Time{}
	dir := e.Task.Dir
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	if err := m.guard(e); err != nil {
		e.State = "端口占用"
		e.restore = false
		m.note(e, err.Error())
		return err
	}
	e.nextProbe = time.Time{}
	cmd, mode := e.Task.Command, e.Task.Mode
	e.State = "运行中"
	if update {
		cmd, mode = e.Task.Update, "service"
		e.State = "更新中"
	}
	if info, err := os.Stat(m.path(e)); err == nil && info.Size() > 4<<20 {
		os.Rename(m.path(e), m.path(e)+".old")
	}
	m.note(e, e.State)
	e.stats = sample{}
	e.started = time.Now()
	p, err := launch(cmd, dir, mode, m.path(e))
	if err != nil {
		m.finish(e, update, err)
		return err
	}
	e.proc = p
	e.PID = int(p.pid)
	e.timedOut = false
	if update {
		limit := m.updateLimit
		if limit == 0 {
			limit = 15 * time.Minute
		}
		e.deadline = time.AfterFunc(limit, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if e.proc != p || m.closed {
				return
			}
			if err := p.stop(); err != nil {
				m.note(e, "更新超时，停止失败："+err.Error())
				return
			}
			e.timedOut = true
		})
	}
	go func() {
		err := p.wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		e.cancelHelper()
		if e.timedOut {
			err = errors.New("更新超时，已结束更新进程树")
		}
		p.close()
		e.proc = nil
		e.PID = 0
		if !m.closed {
			m.finish(e, update, err)
		}
	}()
	return nil
}
func (m *Manager) finish(e *entry, update bool, err error) {
	if a := e.pending; a != "" {
		e.pending = ""
		e.State = "已停止"
		m.note(e, "手动停止")
		if a != "stop" {
			e.restore = a == "update"
			m.run(e, e.restore)
		}
		return
	}
	if update {
		e.Result = time.Now().Format("01-02 15:04") + " 更新成功"
		e.State = "已停止"
		if err != nil {
			e.Result = "更新失败：" + err.Error()
			e.State = "更新失败"
		}
		m.note(e, e.Result)
		m.recordUpdate(e)
		if e.restore {
			e.restore = false
			m.run(e, false)
		}
		return
	}
	e.State = "已完成"
	if err != nil {
		e.State = "异常：" + err.Error()
	}
	m.note(e, e.State)
	if e.Task.Keep && err != nil {
		if time.Since(e.started) > time.Minute {
			e.retries = 0
		}
		if e.retries >= 5 {
			m.note(e, "连续失败，暂停保活")
			return
		}
		e.next = time.Now().Add((3 * time.Second) << e.retries)
		e.retries++
		e.State = fmt.Sprintf("等待重试 %d/5", e.retries)
	}
}
func (m *Manager) tick(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	m.powerWarning = ""
	if err := m.syncPower(now, supply() == "接通电源"); err != nil {
		m.powerWarning = err.Error()
	}
	ordered := slices.Clone(m.entries)
	slices.SortStableFunc(ordered, func(a, b *entry) int { return a.Task.Priority - b.Task.Priority })
	for _, e := range ordered {
		if e.Task.Mode == "watch" {
			if !now.Before(e.nextProbe) {
				m.checkWatch(e, "auto")
			}
			continue
		}
		m.inspect(e, now)
		if !e.next.IsZero() && !now.Before(e.next) {
			m.run(e, false)
			continue
		}
		if e.Task.Daily != "" && now.Format("15:04") == e.Task.Daily && e.Task.Last != now.Format(time.DateOnly) && e.pending == "" && e.State != "更新中" && e.next.IsZero() {
			if e.proc != nil && e.Task.Mode != "service" {
				continue
			}
			e.Task.Last = now.Format(time.DateOnly)
			if err := m.persist(); err != nil {
				e.Result = err.Error()
				continue
			}
			if err := m.request(e, "update"); err != nil {
				e.Result = err.Error()
			}
		}
	}
}
func (m *Manager) shutdown() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.releaseAwake()
	for _, e := range m.entries {
		e.cancelHelper()
		if e.proc != nil && e.State != "更新中" {
			e.proc.stop()
		}
	}
}
