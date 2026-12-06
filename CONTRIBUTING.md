# 开发说明

首版基于 Phosphene v1.11.4，使用 MyGO v0.9.0 管理端和 Swift 扩展。开发入口与工具链见 README。

修改播放、获取表面或 teardown 前，先读 `docs/ARCHITECTURE.md`；私有系统接入还应参照 `docs/upstream/` 里的 `REFERENCE.md` 和 `PLAYBACK-STATE.md`。每个远程表面必须使用独立 CAContext；同一显示器的持久进度只由播放控制器管理。

Go 写配置，扩展写运行进度。不能把读取器 EOF 当成展示结束，也不能用进程运行或日志“播放”替代真实画面的验收。UI 预览不推进桌面会话，运行时显示器数字编号不持久化为身份。

## 构建与检查

```sh
scripts/test.sh
go tool mygo native check internal/platform
swiftformat --lint .
swiftlint lint LoopwallExtension internal/platform/swift/Sources/Platform/Platform.swift tests/main.swift
scripts/build-local.sh
```

`Loopwall.xcodeproj` 只构建扩展，主程序由 MyGO 构建。先签扩展，再签宿主；不得同时保留多个已注册的同 Bundle ID 构建副本。脚本会注销 `dist` 中的副本，只注册安装目录。

原生模块规则位于 `internal/platform/AGENTS.md`。修改接口后通过 `go tool mygo native check internal/platform` 生成桥接，不能手改 `platform_native.go` 或 `Platform.mygo.swift`。这些生成文件和构建产品不参加格式检查。

## 本地化

新增文案时同时更新 `locales/zh-Hans.json` 与 `locales/en.json`。在源目录声明参数类型，再运行 `go tool mygo generate`。控件和菜单使用固定 Key 或 ID，展示时调用生成的文案函数。文件名、设备名与用户主题名仍来自数据。早期内置的「默认主题」只在显示时翻译。

`scripts/check-localizations.sh` 检查目录完整性和占位符。构建后传入 `dist/darwin-arm64/Loopwall.app`，可核验包内的双语权限说明和扩展资源。用 `MYGO_LOCALE=en-XA` 试跑伪语言，测试语言保存时移除这个环境变量。验证真实窗口可用独立 Bundle ID、独立资料库和数据目录的宿主测试包，移除扩展并停用注册、迁移和修复入口。

## 本机验收

真实观察两屏 4K、循环/切换、锁屏、主程序退出、显示器插拔、分辨率变化和睡眠唤醒。接电锁屏亮屏须在旧助手退出后单独测，确认新进程确实持有并释放电源请求。未具备的硬件和未执行的长测在 `docs/VALIDATION.md` 明确标记。

视频、私有配置、运行日志、原始墙纸索引与构建产物不要提交到 Git。
