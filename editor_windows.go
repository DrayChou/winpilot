package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
	"gopkg.in/yaml.v3"
)

const maxConfig = 2 << 20

var bom = []byte{0xef, 0xbb, 0xbf}
var versionPattern = regexp.MustCompile(`^\d{8}-\d{6}\.\d{9}\.dpapi$`)
var replaceFile = kernel32.NewProc("ReplaceFileW")

type Document struct {
	Text     string   `json:"text"`
	Revision string   `json:"revision"`
	ReadOnly bool     `json:"readOnly"`
	Versions []string `json:"versions"`
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (m *Manager) allowedConfig(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	list, err := m.catalog()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(c ConfigLink) bool { return c.Path == path && c.Group != "WinPilot" }) {
		return errors.New("文件未关联或由 WinPilot 管理")
	}
	if rel, err := filepath.Rel(m.root, path); err == nil && filepath.IsLocal(rel) {
		return errors.New("不能直接编辑 WinPilot 的运行数据")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json", ".yaml", ".yml", ".xml", ".toml", ".ini", ".conf", ".service", ".socket", ".ps1", ".cmd", ".bat", ".vbs", ".txt", ".wslconfig", ".cjs":
	default:
		return errors.New("暂不支持此文件类型")
	}
	if strings.EqualFold(filepath.Base(path), "auth.json") {
		return errors.New("不在编辑器中打开登录凭据文件")
	}
	return nil
}
func readText(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("仅支持普通文件，不编辑符号链接")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxConfig+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxConfig || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, errors.New("仅支持不超过 2 MiB 的 UTF-8 文本")
	}
	return b, nil
}
func (m *Manager) backupDir(path string) string {
	return filepath.Join(m.root, "backups", digest([]byte(path)))
}
func protect(path string, data []byte, decrypt bool) ([]byte, error) {
	entropy := sha256.Sum256([]byte(path))
	salt := windows.DataBlob{Size: 32, Data: &entropy[0]}
	var in, out windows.DataBlob
	if len(data) > 0 {
		in = windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	}
	var err error
	if decrypt {
		err = windows.CryptUnprotectData(&in, nil, &salt, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptProtectData(&in, nil, &salt, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return bytes.Clone(unsafe.Slice(out.Data, int(out.Size))), nil
}
func (m *Manager) versions(path string) ([]string, error) {
	names := []string{}
	files, err := os.ReadDir(m.backupDir(path))
	if os.IsNotExist(err) {
		return names, nil
	}
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if versionPattern.MatchString(f.Name()) {
			names = append(names, f.Name())
		}
	}
	slices.Reverse(names)
	return names, nil
}
func (m *Manager) snapshot(path string, data []byte) error {
	dir := m.backupDir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	encrypted, err := protect(path, data, false)
	if err != nil {
		return err
	}
	name := time.Now().UTC().Format("20060102-150405.000000000") + ".dpapi"
	dst := filepath.Join(dir, name)
	if err = writeTempAndReplace(dst, encrypted, false); err != nil {
		return err
	}
	names, err := m.versions(path)
	if err != nil {
		return err
	}
	for _, v := range names[min(20, len(names)):] {
		if err = os.Remove(filepath.Join(dir, v)); err != nil {
			return err
		}
	}
	return nil
}
func writeTempAndReplace(path string, data []byte, existing bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".winpilot-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if !existing {
		return os.Rename(tmp, path)
	}
	// ReplaceFileW preserves destination security descriptors and named streams.
	dest, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	src, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	if ok, _, err := replaceFile.Call(uintptr(unsafe.Pointer(dest)), uintptr(unsafe.Pointer(src)), 0, 0, 0, 0); ok == 0 {
		return err
	}
	return nil
}
func (m *Manager) ReadConfig(path, version string) (Document, error) {
	m.editorMu.Lock()
	defer m.editorMu.Unlock()
	var d Document
	if err := m.allowedConfig(path); err != nil {
		return d, err
	}
	b, err := readText(path)
	if err != nil {
		return d, err
	}
	d.Revision = digest(b)
	d.ReadOnly = strings.HasPrefix(path, `\\`)
	d.Versions, err = m.versions(path)
	if err != nil {
		return d, err
	}
	if version != "" {
		if !slices.Contains(d.Versions, version) {
			return d, errors.New("备份不存在")
		}
		enc, err := os.ReadFile(filepath.Join(m.backupDir(path), version))
		if err != nil {
			return d, err
		}
		b, err = protect(path, enc, true)
		if err != nil {
			return d, err
		}
	}
	d.Text = strings.ReplaceAll(string(bytes.TrimPrefix(b, bom)), "\r\n", "\n")
	return d, nil
}
func checkSyntax(path, text string) error {
	if len(text) > maxConfig || strings.ContainsRune(text, 0) {
		return errors.New("内容过大或包含空字符")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		var v json.RawMessage
		return json.Unmarshal([]byte(text), &v)
	case ".yaml", ".yml":
		dec := yaml.NewDecoder(strings.NewReader(text))
		for {
			var n yaml.Node
			err := dec.Decode(&n)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return errors.New("YAML 语法错误，请检查缩进和引号")
			}
		}
	case ".xml":
		dec := xml.NewDecoder(strings.NewReader(text))
		roots, depth := 0, 0
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			switch v := tok.(type) {
			case xml.StartElement:
				if depth == 0 {
					roots++
				}
				depth++
			case xml.EndElement:
				depth--
			case xml.CharData:
				if depth == 0 && len(bytes.TrimSpace(v)) > 0 {
					return errors.New("XML 根元素外存在文本")
				}
			}
		}
		if roots != 1 {
			return errors.New("XML 需要一个根元素")
		}
	}
	return nil
}
func (m *Manager) CheckConfig(path, text string) error {
	if err := m.allowedConfig(path); err != nil {
		return err
	}
	return checkSyntax(path, text)
}
func (m *Manager) SaveConfig(path, revision, text string, backupOnly bool) error {
	m.editorMu.Lock()
	defer m.editorMu.Unlock()
	if err := m.allowedConfig(path); err != nil {
		return err
	}
	if strings.HasPrefix(path, `\\`) {
		return errors.New("WSL 文件仅供预览，避免改变 Linux 权限")
	}
	old, err := readText(path)
	if err != nil {
		return err
	}
	conflict := errors.New("原文件已被其他程序修改，请重新打开并合并改动")
	if digest(old) != revision {
		return conflict
	}
	if backupOnly {
		return m.snapshot(path, old)
	}
	if err = checkSyntax(path, text); err != nil {
		return err
	}
	if bytes.Contains(old, []byte("\r\n")) {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	}
	data := []byte(text)
	if bytes.HasPrefix(old, bom) {
		data = append(bytes.Clone(bom), data...)
	}
	if len(data) > maxConfig {
		return errors.New("文件超过 2 MiB")
	}
	if bytes.Equal(old, data) {
		return nil
	}
	if err = m.snapshot(path, old); err != nil {
		return fmt.Errorf("备份失败，未保存：%w", err)
	}
	current, err := readText(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(old, current) {
		return conflict
	}
	return writeTempAndReplace(path, data, true)
}
