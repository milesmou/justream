<div align="center">

<img src="docs/app-icon.png" width="96" height="96" alt="聚合视频 (JuStream) 应用图标">

# 聚合视频 · JuStream

![Upstream Baseline](https://img.shields.io/badge/Upstream%20Baseline-MyDouyin%20v0.3.16-6366f1?style=flat-square) ![Windows x64](https://img.shields.io/badge/Windows-x64%20Single--File-0078d4?style=flat-square) ![macOS arm64](https://img.shields.io/badge/macOS-arm64-111827?style=flat-square) ![Android TV arm64-v8a](https://img.shields.io/badge/Android%20TV-arm64--v8a%20APK-3ddc84?style=flat-square) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

</div>

## 上游基线

- **上游仓库**：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)
- **对齐基线版本**：`v0.3.16`（commit [`698cdfe`](https://github.com/margbug01/MyDouyin/commit/698cdfe9d3f4ac3f98bcb3f9ef21999c84c95554)，2026-12-15，选择性合入）
- **最近同步**：合入 [MyDouyin v0.3.16](https://github.com/margbug01/MyDouyin/releases/tag/v0.3.16) 的桌面端空闲简介/窄控制栏修复、弹幕动态车道、快进至末秒自动切集、红果已看尾差判定、Windows 失焦/最小化暂停与 Alt 滚轮修复及可选最大化全屏（升级 `mygo`）、B 站动态高清长图与富文本表情、抖音「TA的作品」连刷与 MyLive 抖音直播间发弹幕；Android 端合入手机触屏重设计、评论头像与二级回复分页、下拉刷新与横滑切栏、暂停手势与后台播放、B 站合集独立分页、图片/视频保存与分享、旧款 Android 7 以下电视 HEVC 降档与卡顿恢复、B 站账号同步防覆盖、弹幕最多行数及 2.5x/3.0x 倍速与音轨切换。
- **同步范围**：仅发布 Windows x64、macOS arm64 与 Android TV arm64-v8a。跳过 iOS / Mac Catalyst 客户端和图标脚本。桌面端固定窄栏与左上角频道菜单、TV 及宽屏模式切换沿用本地交互（手机窄屏采用上游 `PhoneShell` / `PhoneModeDeckSheet`），跳过桌面左缘频道浮窗及其测试。红果多季沿用本地结构化字段，不重复写入卡片扩展数据。保留本地品牌、版本、发布更新配置、直连网络、频道顺序、播放布局、懂片帝过滤、MyTV 选站与选期、TV 按键和测试监听限制，未恢复 TikTok、YouTube 入口及相关代理/YouTube UI。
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
