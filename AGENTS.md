# WinPilot 维护约定

这是个人 Windows 登录启动和本机服务管理器，不是远程运维平台。先读 README、ROADMAP，再看对应模块。优先减少找到配置、诊断启动和撤销更改所需的步骤，不以页面数衡量进度。

- Go + MyGo，前端 TypeScript/Vite。`main.go` 管理单实例、登录启动和托盘；`manager.go` 是调度和状态机；`process_windows.go`、`lifecycle_windows.go` 管理 Job 和停止；`power.go` 管策略；`catalog_windows.go` 与 `editor_windows.go` 分别管索引和文件写入。`src/main.ts` 管任务，`src/center.ts` 管导航和配置，`src/config-editor.ts` 按需加载。`src/mygo.ts` 只能用 `bun run generate` 生成。
- 不将真实用户文件、设备路径、密钥、更新输出、日志、备份、截图、运行目录和构建产物提交到仓库。示例只用虚构值。脚本只作文本，打开配置不得执行脚本。导入不得自动运行。只检查明确配置的本机端口。
- 修改调度、配置或备份必须增加回归测试。`go test ./...`、`go vet ./...`、`bun run typecheck`、`bun run build` 在 Windows 执行。实机清单读取须自愿开启，所有写入和恢复测试用临时目录；不为测试中断现有服务或修改系统计划任务。
- 发布前检查 `git status -sb`、`git diff --cached --check` 和待发布内容。不要把开发目录注册为长期运行位置。发布、迁移和代码提交分别确认权限；未实际重启不要声称已通过登录验收。
- 修改功能边界时同步 README、CHANGELOG、ROADMAP。未遇到重复痛点前不要新增依赖、服务、数据库或顶级页面。
