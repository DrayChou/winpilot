# 安装与升级 · Installation

[简体中文](#简体中文) · [English](#english) · [Releases](https://github.com/DrayChou/winpilot/releases/latest)

## 简体中文

**系统要求：** Windows x64 和 [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)。无需安装 Go 或 Bun。

- **安装版**：下载以 `-setup.exe` 结尾的文件，运行安装程序。
- **免安装版**：将 ZIP 解压到固定目录，保留 `WinPilot.exe` 旁的 `icon.png`，双击 EXE。

两个版本任选其一。程序未签名，运行前可用 PowerShell 的 `Get-FileHash 文件路径 -Algorithm SHA256` 比对同一版本的 `SHA256SUMS.txt`。

### 升级或回退

1. 等待更新结束，保存工作。**从托盘退出会停止直接托管的进程。**
2. 退出后备份旧程序和 `%LOCALAPPDATA%\WinPilot`。备份留在本机，不要共享凭据或同步身份。
3. 安装新版或替换免安装文件。启动后核对侧栏版本和服务状态。回退时同时恢复旧程序及配套配置。

WinPilot 只管理本机。已有计划任务负责启动的服务，先选「监测已有服务」，确认地址和原计划无误后再开启自动唤醒。

## English

**Requirements:** Windows x64 and the [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/). You don't need Go or Bun.

- **Installer:** Download and run the file ending in `-setup.exe`.
- **Portable:** Extract the ZIP to a permanent folder. Keep `icon.png` next to `WinPilot.exe` and run the EXE.

Choose one package. The binaries are unsigned. Before running one, use `Get-FileHash <path> -Algorithm SHA256` in PowerShell and compare the result with `SHA256SUMS.txt` from the same release.

### Upgrade or roll back

1. Wait for updates to finish and save your work. **Quitting from the tray stops directly managed processes.**
2. Quit WinPilot, then back up the old program and `%LOCALAPPDATA%\WinPilot`. Keep the backup private. Don't share credentials or device identities.
3. Run the new installer or replace the portable files. Check the sidebar version and service status. To roll back, restore both the old program and its matching configuration.

WinPilot manages only this PC. If a scheduled task already starts a service, start with **监测已有服务** (Monitor service). Verify the local address and scheduled task before enabling automatic recovery.
