<div align="center">

<img src="docs/app-icon.png" width="96" height="96" alt="聚合视频 (JuStream) 应用图标">

# 聚合视频 · JuStream

![Upstream Baseline](https://img.shields.io/badge/Upstream%20Baseline-MyDouyin%20v0.3.18-6366f1?style=flat-square) ![Windows x64](https://img.shields.io/badge/Windows-x64%20Single--File-0078d4?style=flat-square) ![macOS arm64](https://img.shields.io/badge/macOS-arm64-111827?style=flat-square) ![Android TV arm64-v8a](https://img.shields.io/badge/Android%20TV-arm64--v8a%20APK-3ddc84?style=flat-square) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

</div>

## 上游基线

- **上游仓库**：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)
- **对齐基线版本**：`v0.3.18`（commit [`1b50d6d`](https://github.com/margbug01/MyDouyin/commit/1b50d6d1151692e212fcaa96b01f4cfddd02713b)，2026-12-15，选择性合入）
- **最近同步**：合入 [MyDouyin v0.3.18](https://github.com/margbug01/MyDouyin/releases/tag/v0.3.18) 的暂停态右方向键快进/倍速、抖音底栏收纳与评论通知直达、B 站侧栏及抖音精选分类管理、Windows 媒体回环代理绕过与窗口退出稳定性、红果相邻集批量解析与匿名恢复、评论自动翻页、MyLive 账号关注，以及 Android 手机简介复制、抖音多账号/跟手预览/三列封面/评论验证和 TV 伴侣心跳与离线回退。
- **同步范围**：仅发布 Windows x64、macOS arm64 与 Android TV arm64-v8a。选择性合入 MyDouyin v0.3.18 的兼容功能、依赖、翻译与测试，跳过上游 `CHANGELOG.md`、`PROGRESS.md` 和 `mygo.json`，不引入 iOS / Mac Catalyst 及已移除的上游指南。桌面端固定窄栏、左上角频道菜单和无左缘频道浮窗沿用本地交互（手机窄屏采用上游 `PhoneShell` / `PhoneModeDeckSheet`）；B 站侧栏保留「下载」短标签；红果多季沿用本地结构化字段，保留红果播放会话凭据限制和网关空响应提示；抖音保留无「引力场」入口并采用上游精选分类管理。保留本地品牌、版本、发布更新配置、直连网络、频道顺序、播放布局、懂片帝过滤、MyTV 选站与选期、默认 CineFlow、TV 按键和测试监听限制；Android TV 保留短剧舞台拆分文件与 MyTV 综艺自动选线，未恢复 TikTok、YouTube 入口及相关代理/YouTube UI。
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
