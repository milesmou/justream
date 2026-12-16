<div align="center">

<img src="docs/app-icon.png" width="96" height="96" alt="聚合视频 (JuStream) 应用图标">

# 聚合视频 · JuStream

![Upstream Baseline](https://img.shields.io/badge/Upstream%20Baseline-MyDouyin%20v0.3.19-6366f1?style=flat-square) ![Windows x64](https://img.shields.io/badge/Windows-x64%20Single--File-0078d4?style=flat-square) ![macOS arm64](https://img.shields.io/badge/macOS-arm64-111827?style=flat-square) ![Android TV arm64-v8a](https://img.shields.io/badge/Android%20TV-arm64--v8a%20APK-3ddc84?style=flat-square) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

</div>

## 上游基线

- **上游仓库**：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)
- **对齐基线版本**：`v0.3.19`（commit [`ea28bdb`](https://github.com/margbug01/MyDouyin/commit/ea28bdb3e90da0870531c3f0a4da50a057f6cc22)，2026-12-16，选择性合入）
- **最近同步**：合入 [MyDouyin v0.3.19](https://github.com/margbug01/MyDouyin/releases/tag/v0.3.19) 的番茄多音色朗读、Android 手机界面和默认启动平台修复、红果预约与进度同步、抖音清晰度和双击偏好、B 站悬停预览、Windows 拆轨续播修复、MyTV 选集滚动、Twitch 直播及插件图文相册。
- **同步范围**：仅发布 Windows x64、macOS arm64 与 Android TV arm64-v8a。选择性合入 MyDouyin v0.3.19 的兼容功能、依赖、翻译与测试，跳过上游 `CHANGELOG.md`、`PROGRESS.md` 和 `mygo.json`，不引入独立 Web 客户端及 Docker 发布链、iOS / Mac Catalyst 和已移除的上游指南。桌面端固定窄栏、左上角频道菜单和无左缘频道浮窗沿用本地交互（手机横竖屏采用上游 `PhoneShell` / `PhoneModeDeckSheet`）；B 站侧栏保留「下载」短标签；红果多季沿用本地结构化字段，保留红果播放会话凭据限制和网关空响应提示；抖音保留无「引力场」入口并采用上游精选分类管理。保留本地品牌、版本、发布更新配置、直连网络、频道顺序、播放布局、懂片帝过滤、MyTV 选站与选期、默认 CineFlow、TV 按键和测试监听限制；Android TV 保留短剧舞台拆分文件与 MyTV 综艺自动选线，未恢复 TikTok、YouTube 入口及相关代理/YouTube UI。
- **合并对照**：[本仓库改动记录](docs/local-changes.md) 按模块列出相对基线仍生效的差异、关键文件和核对方法。

## Android TV 本地构建

Windows 上安装 Go（版本见 `go.mod`）、JDK 17 或 21、Android SDK 和 NDK，设置 `JAVA_HOME` 和 `ANDROID_HOME`。在项目根目录用 PowerShell 7 运行以下命令。

```powershell
./scripts/build-tv-debug.ps1 -Test
```

脚本会运行 Android 单元测试，生成并校验签名、架构和 Go 核心，输出带版本号和提交号的 `arm64-v8a` 测试包到 `build.noindex/android-tv/`。省略 `-Test` 可单独打包。已缓存依赖时可加 `-Offline`。只有指定 `-Install` 才会通过 ADB 安装，多台设备用 `-Serial` 选择。

在 `tv/android` 目录直接运行 Gradle 的 `:app:assembleDebug` 或 `:app:assembleRelease` 也会按需编译 Go 核心。默认选择 SDK 中最新的 NDK，可用 `ANDROID_NDK_HOME` 指定版本。单独运行 `:app:testDebugUnitTest` 无需编译原生库。现有 Bash 打包脚本和发布工作流使用各自预先编译的核心。

## 本地测试与上游同步检查

在 Windows 的 PowerShell 7 中运行 `./scripts/test-safe.ps1`。脚本先检查监听代码和 JuStream 本地约定，通过后运行 Go 短测试。加 `-CheckOnly` 只跑预检，加 `-Android` 继续离线运行 Android 测试并构建 ARM64 测试包。

Go 测试中的动态监听统一经过 `internal/listener`，绑定前拒绝非回环地址和组播。静态检查覆盖间接调用的业务代码。此限制不阻止客户端出站请求，也不修改防火墙。真实局域网测试使用 `lanintegration` 构建标签，默认不编译。伴侣连通性检查还需显式设置 `JUSTREAM_COMPANION_ADDR` 为自有设备的私网 IP 和端口，并在非短测试下运行。

同步上游后，核对顶部徽章和基线记录，在 `justream_policy_test.go` 核查品牌、更新仓库、发布目标、频道顺序及菜单交互，在 Android 测试中核查红果 60% 预加载、连续切集和恢复行为。弹幕压力测试模拟 12 小时媒体时间，检查保留条目数量，真机内存仍需单独测量。
