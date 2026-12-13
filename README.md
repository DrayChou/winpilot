# WinPilot

简体中文 · [English](README.en.md)

在 Windows 系统托盘管理登录启动项、后台服务和 WSL。查看本机服务是否在线，离线时可通过已有计划任务唤醒。

**[下载 Windows x64 版](https://github.com/DrayChou/winpilot/releases/latest)** · [安装与升级](DEPLOY.md) · [使用指南](GUIDE.md)

![WinPilot 系统概览，展示服务状态、健康检查和唤醒操作（演示数据）](assets/overview.png)

## 你想做什么？

| 需求 | 在「添加任务」里选择 |
| --- | --- |
| 登录后打开常用程序 | **打开应用**，选择 EXE，勾选「随 WinPilot 启动」 |
| 看本机服务是否在线 | **监测已有服务**，填端口或 HTTP 地址。需要自动唤醒时再选计划任务 |
| 运行脚本，查看输出 | **运行脚本或命令**，选择运行一次、交互终端或后台持续运行 |
| 让 Linux 发行版保持运行 | **启动 WSL**，选发行版和「保持运行」 |

在 **软件更新** 里对比 Windows 和 WSL 的 Pi 版本，查看会话忙闲、最早重试时间、WinPilot 新版和 Scoop 本地清单。[检测与安装策略](GUIDE.md#软件版本与更新策略)

## 第一次使用

1. 下载以 `-setup.exe` 结尾的安装程序，或解压 ZIP 到固定目录，启动 `WinPilot.exe`。需要 [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)。
2. 把一个信任的程序拖进窗口，保存后手动启动，确认运行正常。
3. 想让 WinPilot 每次登录后都在托盘待命，勾选右上角的「登录 Windows 后启动 WinPilot」。

**关闭窗口**会保留托盘运行。**从托盘退出**会停止 WinPilot 直接托管的进程，不会停止仅监测的外部服务。

[配置与恢复](GUIDE.md#编辑与恢复) · [开发与验证](GUIDE.md#开发与验证) · [版本记录](https://github.com/DrayChou/winpilot/releases) · [路线图](https://github.com/DrayChou/winpilot/blob/main/ROADMAP.md)
