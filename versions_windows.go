package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

//go:embed mygo.config.ts
var appConfig string
var appVersion = regexp.MustCompile(`version:\s*"([0-9.]+)"`).FindStringSubmatch(appConfig)[1]

const cliPackage = "@earendil-works/pi-coding-agent"
const webPackage = "@agegr/pi-web"
const releasesURL = "https://github.com/DrayChou/winpilot/releases/latest"

var semverStable = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func stable(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if semverStable.MatchString(v) {
		return v
	}
	return ""
}
func newer(a, b string) bool {
	if stable(a) == "" || stable(b) == "" {
		return false
	}
	x, y := strings.Split(stable(a), "."), strings.Split(stable(b), ".")
	for i := range x {
		n, _ := strconv.Atoi(x[i])
		m, _ := strconv.Atoi(y[i])
		if n != m {
			return n > m
		}
	}
	return false
}

type Software struct {
	Group     string `json:"group"`
	Name      string `json:"name"`
	Installed string `json:"installed"`
	Running   string `json:"running"`
	Latest    string `json:"latest"`
	Status    string `json:"status"`
	Source    string `json:"source"`
	Upgrade   bool   `json:"upgrade"`
}

func (s *Software) classify() {
	s.Upgrade = false
	switch {
	case s.Installed == "":
		s.Status = "未检测到安装"
	case s.Latest == "":
		s.Status = "版本源不可用"
	case s.Name == "Pi Web" && s.Running == "":
		s.Status = "运行版本未知"
	case s.Name == "Pi Web" && s.Running != s.Installed:
		if s.Installed == s.Latest && newer(s.Installed, s.Running) {
			s.Status = "已安装，待切换"
		} else {
			s.Status = "运行版本不一致"
		}
	case newer(s.Latest, s.Installed):
		s.Status = "可更新"
		s.Upgrade = true
	case s.Latest == s.Installed:
		s.Status = "已是最新"
	default:
		s.Status = "本地较新"
	}
}
func readSmall(path string) []byte {
	f, e := os.Open(path)
	if e != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	return b
}
func manifest(path string) string {
	var v struct{ Version string }
	if json.Unmarshal(readSmall(path), &v) != nil {
		return ""
	}
	return stable(v.Version)
}
func piFolder(root string) (string, string) {
	if root == "" {
		return "", ""
	}
	var ptr struct{ Active string }
	_ = json.Unmarshal(readSmall(filepath.Join(root, "pkg/cli/current.json")), &ptr)
	cli := ""
	if regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[a-fA-F0-9]+)?$`).MatchString(ptr.Active) {
		cli = manifest(filepath.Join(root, "pkg/cli/versions", ptr.Active, "node_modules", cliPackage, "package.json"))
	}
	v := stable(string(readSmall(filepath.Join(root, "state/pi-web-version.txt"))))
	web := ""
	if v != "" {
		web = manifest(filepath.Join(root, "pkg/versions", v, "node_modules", webPackage, "package.json"))
	}
	return cli, web
}
func (m *Manager) windowsPackages() (string, string) {
	links, _ := m.catalog()
	var cli, web string
	for _, link := range links {
		if strings.EqualFold(filepath.Base(link.Path), "pi-web-version.txt") && !strings.HasPrefix(link.Path, `\\`) {
			cli, web = piFolder(filepath.Dir(filepath.Dir(link.Path)))
			if cli != "" || web != "" {
				break
			}
		}
	}
	for _, base := range []string{filepath.Join(os.Getenv("APPDATA"), "npm"), filepath.Join(scoopHome(), "apps/nodejs/current/bin"), filepath.Join(scoopHome(), "apps/nodejs-lts/current/bin")} {
		if cli == "" {
			cli = manifest(filepath.Join(base, "node_modules", cliPackage, "package.json"))
		}
		if web == "" {
			web = manifest(filepath.Join(base, "node_modules", webPackage, "package.json"))
		}
	}
	return cli, web
}
func scoopHome() string {
	if s := os.Getenv("SCOOP"); s != "" {
		return s
	}
	return filepath.Join(os.Getenv("USERPROFILE"), "scoop")
}

var bucketName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

func scoopVersions(root string) []Software {
	var rows []Software
	dirs, _ := os.ReadDir(filepath.Join(root, "apps"))
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		name := d.Name()
		dir := filepath.Join(root, "apps", name, "current")
		var meta struct{ Bucket string }
		var have string
		for _, prefix := range []string{"scoop-", ""} {
			if json.Unmarshal(readSmall(filepath.Join(dir, prefix+"install.json")), &meta) == nil {
				have = manifest(filepath.Join(dir, prefix+"manifest.json"))
				break
			}
		}
		if have == "" || !bucketName.MatchString(meta.Bucket) {
			continue
		}
		latest := manifest(filepath.Join(root, "buckets", meta.Bucket, "bucket", name+".json"))
		s := Software{Group: "Scoop", Name: name, Installed: have, Latest: latest, Source: "本机 bucket · " + meta.Bucket}
		s.classify()
		if latest == "" {
			s.Status = "本地清单未知"
		} else if have == latest {
			s.Status = "与清单一致"
		}
		rows = append(rows, s)
	}
	return rows
}

var registryClient = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func requestVersion(client *http.Client, url string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "WinPilot/"+appVersion)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ""
	}
	var v struct {
		Version string
		Tag     string `json:"tag_name"`
		Current string `json:"currentVersion"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&v) != nil {
		return ""
	}
	switch {
	case client == localVersionClient:
		return stable(v.Current)
	case strings.HasPrefix(url, "https://api.github.com/"):
		return stable(v.Tag)
	default:
		return stable(v.Version)
	}
}

var localVersionClient = &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, CheckRedirect: registryClient.CheckRedirect}

// No shell profile or interpolated input. Read the active version, not the newest staged directory.
const guestVersions = `set -u
p="$HOME/.local/lib/node_modules"; root="$HOME/pi-stack"
read_ver(){ /usr/bin/grep -m1 -E '^[[:space:]]*"version"[[:space:]]*:' "$1/package.json" 2>/dev/null | /usr/bin/cut -d '"' -f4; }
printf 'cli=%s\n' "$(read_ver "$p/@earendil-works/pi-coding-agent")"
v=$(head -n1 "$root/state/pi-web-version.txt" 2>/dev/null)
if [[ $v =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then p="$root/versions/$v/node_modules"; fi
printf 'web=%s\n' "$(read_ver "$p/@agegr/pi-web")"
tail -n 100 "$HOME/.local/state/pi-stack-maintenance/update.log" 2>/dev/null | awk '/npm error code ETARGET/{s="ETARGET"} /verified: WSL Pi CLI|unchanged: WSL Pi CLI/{s=""} /WSL daily end cli=/{if($0~/cli=0 web=0/)s=""} END{print s}'`

func (m *Manager) scanSoftware(cfg VersionPolicy) ([]Software, string) {
	var cli, web, guestCLI, guestWeb, latestCLI, latestWeb, latestApp, live, guestLive, notice string
	var wg sync.WaitGroup
	run := func(fn func()) { wg.Add(1); go func() { defer wg.Done(); fn() }() }
	run(func() {
		latestCLI = requestVersion(registryClient, "https://registry.npmjs.org/@earendil-works%2fpi-coding-agent/latest")
	})
	run(func() {
		latestWeb = requestVersion(registryClient, "https://registry.npmjs.org/@agegr%2fpi-web/latest")
	})
	run(func() {
		latestApp = requestVersion(registryClient, "https://api.github.com/repos/DrayChou/winpilot/releases/latest")
	})
	run(func() { cli, web = m.windowsPackages() })
	local := func(port string) string {
		if port == "" {
			return ""
		}
		return requestVersion(localVersionClient, "http://127.0.0.1:"+port+"/api/app-update")
	}
	run(func() { live = local(cfg.WindowsPort) })
	if cfg.Distro != "" {
		run(func() {
			ds, err := m.WSLList()
			if err != nil || !slices.ContainsFunc(ds, func(d Distribution) bool { return d.Running && !d.Managed && d.Name == cfg.Distro }) {
				notice = "WSL 未运行或无法读取，已跳过"
				return
			}
			guestLive = local(cfg.WSLPort)
			out, err := wsl("-d", cfg.Distro, "--exec", "/bin/bash", "--noprofile", "--norc", "-c", guestVersions)
			if err != nil {
				notice = "读取 WSL 软件清单失败"
				return
			}
			for _, v := range strings.Split(out, "\n") {
				if strings.HasPrefix(v, "cli=") {
					guestCLI = stable(v[4:])
				}
				if strings.HasPrefix(v, "web=") {
					guestWeb = stable(v[4:])
				}
				if strings.TrimSpace(v) == "ETARGET" {
					notice = "WSL npm ETARGET：所需依赖版本不可用"
				}
			}
		})
	}
	var scoop []Software
	if cfg.Scoop {
		run(func() { scoop = scoopVersions(scoopHome()) })
	}
	wg.Wait()
	rows := []Software{{Group: "Windows", Name: "Pi CLI", Installed: cli, Latest: latestCLI, Source: "npm"}, {Group: "Windows", Name: "Pi Web", Installed: web, Running: live, Latest: latestWeb, Source: "npm"}, {Group: "Windows", Name: "WinPilot", Installed: appVersion, Running: appVersion, Latest: latestApp, Source: "GitHub"}}
	if cfg.Distro != "" {
		g := "WSL · " + cfg.Distro
		rows = append(rows, Software{Group: g, Name: "Pi CLI", Installed: guestCLI, Latest: latestCLI, Source: "npm"}, Software{Group: g, Name: "Pi Web", Installed: guestWeb, Running: guestLive, Latest: latestWeb, Source: "npm"})
	}
	for i := range rows {
		rows[i].classify()
	}
	return append(rows, scoop...), notice
}
func (m *Manager) OpenReleases() error { return mygo.Shell.OpenExternal(releasesURL) }
func validatePolicy(p VersionPolicy) error {
	if !slices.Contains([]string{"idle", "check", "scheduled"}, p.Mode) || !slices.Contains([]int{0, 1, 6, 12, 24}, p.Hours) {
		return errors.New("无效的更新策略或检查间隔")
	}
	if p.Distro != "" && (!distroName.MatchString(p.Distro) || strings.HasPrefix(strings.ToLower(p.Distro), "docker-desktop")) {
		return errors.New("请选择普通 WSL 发行版")
	}
	for _, port := range []string{p.WindowsPort, p.WSLPort} {
		if port != "" {
			if _, web, err := endpoint(port); err != nil || web != "" {
				return errors.New("请填写有效的本机端口号")
			}
		}
	}
	return nil
}
