# WinPilot

[简体中文](README.md) · English

Manage startup apps, background services, and WSL from the Windows system tray. Check local services and use existing scheduled tasks to bring them back online.

**[Download for Windows x64](https://github.com/DrayChou/winpilot/releases/latest)** · [Installation and upgrades](DEPLOY.md#english) · [Full guide (Chinese)](GUIDE.md)

![WinPilot overview showing health checks and recovery actions with sample data](assets/overview.png)

## What do you want to do?

The app uses Chinese labels. Open **添加任务** (Add task) and choose one of these options:

| Goal | Choose |
| --- | --- |
| Launch an app at sign-in | **打开应用** (Open app). Select an EXE and enable **随 WinPilot 启动** (Start with WinPilot). |
| Check a local service | **监测已有服务** (Monitor service). Enter a port or HTTP URL. Optionally select an existing scheduled task to bring it back online. |
| Run a script and read its output | **运行脚本或命令** (Run script or command). Run once, open a terminal, or keep a process running in the background. |
| Keep a Linux distribution running | **启动 WSL** (Start WSL). Pick a distribution and choose **保持运行** (Keep running). |

Open **软件更新** (Software updates) to compare Pi versions on Windows and WSL, see session activity and retry times, check WinPilot releases, and inspect local Scoop manifests. [Update policies (Chinese)](GUIDE.md#软件版本与更新策略)

## First run

1. Run the installer or extract the ZIP to a permanent folder and open `WinPilot.exe`. You'll need the [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/).
2. Drag a trusted executable into the window, save it, and start it manually to check that it works.
3. To launch WinPilot in the tray at sign-in, enable **登录 Windows 后启动 WinPilot** in the top-right corner.

**Closing the window** leaves WinPilot in the tray. **Quitting from the tray** stops processes managed directly by WinPilot. Services that WinPilot only monitors keep running.

[Release notes](https://github.com/DrayChou/winpilot/releases) · [Build from source (Chinese)](GUIDE.md#开发与验证) · [Roadmap (Chinese)](https://github.com/DrayChou/winpilot/blob/main/ROADMAP.md)
