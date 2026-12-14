<div align="center">

<img src="docs/app-icon.png" width="96" height="96" alt="聚合视频 (JuStream) 应用图标">

# 聚合视频 · JuStream

![Upstream Baseline](https://img.shields.io/badge/Upstream%20Baseline-MyDouyin%20v0.3.14-6366f1?style=flat-square) ![Windows x64](https://img.shields.io/badge/Windows-x64%20Single--File-0078d4?style=flat-square) ![macOS arm64](https://img.shields.io/badge/macOS-arm64-111827?style=flat-square) ![Android TV arm64-v8a](https://img.shields.io/badge/Android%20TV-arm64--v8a%20APK-3ddc84?style=flat-square) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

</div>

## 上游基线

- **上游仓库**：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)
- **对齐基线版本**：`v0.3.14`（commit [`4a49a01`](https://github.com/margbug01/MyDouyin/commit/4a49a0193b35ca271840ecb4a5681820fbf96376)，2026-12-14，选择性合入）
- **最近同步**：选择性合入 [MyDouyin v0.3.14](https://github.com/margbug01/MyDouyin/releases/tag/v0.3.14)。抖音新增画面 100%～400% 缩放拖动与智能黑边/白边裁切、按日期分组的直播回放双轨播放、楼中楼分批展开、私信自动滚底与图片预览、网页群聊分享识别及预加载 MP4 拆轨修复；历史连播改为向更新记录推进。B 站新增搜索排序栏、历史关键词搜索、纯音频播放、动态完整长图文正文与新版分区榜 ID。红果支持 Windows HEVC 软解回退与解码流水线化；MyTV/人人/插件统一接入按剧集记忆的跳过片头片尾，修复网盘分块长度探测与番茄云进度解析；双端新增独立封面下载。Android 支持评论附图全屏浏览、B 站章节跳转与合集切集保持、抖音已验证 WebView 留存及 MyTV 本机 DEX 独立 `:tvbox_dex` 进程隔离。同步共享核心评论发表/创作者页/离线下载、搜索框 `Ctrl/Cmd+1..9` 切换及登录态持久化修复。
- **同步范围**：JuStream 仅发布 Windows x64、macOS arm64 与 Android TV arm64-v8a，跳过上游新增的 iOS / Mac Catalyst 客户端（`ios/`、`cmd/ioscore/`、`scripts/build-ios-core.sh`）；同时因已下线 TikTok 和 YouTube 且仅使用直连，继续跳过海外网页代理（`overseas_web*`）、YouTube 界面与测试（`yt_player.go`、`yt_ui.go`、`mode_youtube.go`、`mode_tiktok.go`）及 TV 端代理转发。保留本地品牌、版本、发布与更新配置、频道顺序、固定窄栏、播放布局、懂片帝源分级过滤、TV 遥控器按键映射、MyTV 并发测速选站与测试监听限制。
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
