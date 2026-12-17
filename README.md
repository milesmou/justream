<div align="center">

<img src="docs/app-icon.png" width="96" height="96" alt="聚合视频 (JuStream) 应用图标">

# 聚合视频 · JuStream

![Windows x64](https://img.shields.io/badge/Windows-x64%20Single--File-0078d4?style=flat-square) ![macOS arm64](https://img.shields.io/badge/macOS-arm64-111827?style=flat-square) ![Android TV arm64-v8a](https://img.shields.io/badge/Android%20TV-arm64--v8a%20APK-3ddc84?style=flat-square) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

</div>

## 功能概览

JuStream（聚合视频）是 Windows x64、macOS arm64 桌面端与 Android TV 客户端。当前频道包括红果、哔哩哔哩、人人、MyTV/TVBox、抖音、番茄小说、聚合直播与喜马拉雅；客厅伴侣、账号与观看记录同步、弹幕、片源自带字幕和本机媒体播放均保留。

桌面端不提供外部播放器、分屏、AI 字幕、在线字幕搜索、投屏或站点插件系统；固定保留红果、哔哩哔哩、人人、MyTV/TVBox、抖音、番茄小说、聚合直播与喜马拉雅 8 个频道，懂片帝作为 MyTV 原生 Go 内置站点提供。CineFlow 片源与播放参数可在不发布新版客户端的情况下更新，详见 [功能与架构记录](docs/local-changes.md)。

## 上游参考与选择性同步

- **参考上游**：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)。
- **最近一次选择性吸收**：`v0.3.21`（commit [`0988d16`](https://github.com/margbug01/MyDouyin/commit/0988d16ef8d35924d35a4448853a668673f5e02a)，2026-12-17）。本次合入红果发现页分页上限、播放页搜索、已看判定与追剧排序修复；抖音增强广告过滤、清屏弹幕与直播登录修复；B 站 CDN 排名复用与空降助手后端区分；MyTV T3 引擎随机数修复；直播插件直开与节目单；Windows 保存与窗口边界修复；macOS AVPlayer 跳转优化；Android 解码降档、横屏全屏退出与分享修复。
- **本次跳过**：上游新 UI（抖音推荐网格、红果刷剧频道、字幕侧栏、评论查找、直播舞台缩放、远程插件管理）、微信读书与小红书、Twitch 海外代理、运行中 ABI 检测等不兼容功能和依赖，保留本地界面、品牌与发布配置。
- **同步范围**：先比较最近一次参考提交与目标任务标签或提交，仅选择性吸收符合 JuStream 平台取舍的数据源新增、更新和修复，以及经核实影响现有功能的必要缺陷修复和优化；只带入这些改动所需的依赖、翻译和测试。跳过无关新功能、无关重构、UI 改版、已退役功能（YouTube、TikTok、SABR、外部播放器、分屏、AI 字幕、在线字幕搜索、投屏等），以及上游品牌、基础设施、发布和更新配置。
- **本地约束**：保留 JuStream 品牌、版本号、发布与更新配置，沿用本仓库桌面、手机、平板和 TV 的 UI 设计、布局、导航与交互。无法拆分或必须改变本地设计的改动暂缓合入，并在同步说明中注明范围和原因。
- **合并记录**：每次选择性吸收时在同一次提交中更新本节和 [功能与架构记录](docs/local-changes.md)，写明参考标签或提交、日期、合入内容和跳过范围，并运行受影响平台的构建和测试。

## 远程配置与片源更新

- **CineFlow 内置源**：设置环境变量 `JUSTREAM_CINEFLOW_SITES_URL` 指向自建 JSON 列表即可替换程序内置源，格式为 `{"schemaVersion":1,"revision":1,"sites":[{"key":"ffzy","name":"非凡资源","api":"https://example.com/api"}]}`。远程列表最多 64 个源、64 KiB；拉取失败时回退本地缓存和内置列表，缓存文件为配置目录下的 `builtin-cineflow.json`。未设置环境变量时不访问远程地址。
- **红果播放配置**：设置 `JUSTREAM_HG_PLAYBACK_CONFIG_URL` 可启用自建签名配置，公钥使用 `JUSTREAM_HG_PLAYBACK_CONFIG_PUBLIC_KEY`；未设置时只使用内置配置，已签名结果缓存在 `hg-playback-config.json`，网络失败不会覆盖有效缓存。
- **TVBox 安卓源引擎**：默认不访问在线清单；仅在显式设置 `JUSTREAM_TVBOX_ENGINE_MANIFEST_URL` 时启用远程清单，设置页主要使用本地引擎包或自备下载地址。
- **懂片帝内置源**：懂片帝已改为 MyTV 的原生 Go 内置站点（`builtin://dongpian`，兼容旧配置 `plugin://dongpian`），不再占用独立频道，也不再依赖站点插件系统或通用 JS 运行时。

命令行巡检内置源并生成 JSON/Markdown 报告：

```powershell
go run ./cmd/sourceaudit
python -X utf8 scripts/dongpian_source_audit.py --no-frames
```

第一条只检查全部 CineFlow 内置源的可用性、延迟、分类数和疑似广告提示；第二条同时执行懂片帝线路/断点检查，并把内置源结果合并进 `report.json` 和 `report.md`。

## Android TV 本地构建

Windows 上安装 Go（版本见 `go.mod`）、JDK 17 或 21、Android SDK 和 NDK，设置 `JAVA_HOME` 和 `ANDROID_HOME`。在项目根目录用 PowerShell 7 运行以下命令。

```powershell
./scripts/build-tv-debug.ps1 -Test
```

脚本会运行 Android 单元测试，生成并校验签名、架构和 Go 核心，输出带版本号和提交号、同时包含 `arm64-v8a` 与 `x86_64` 原生内核的测试包到 `build.noindex/android-tv/`。省略 `-Test` 可单独打包。已缓存依赖时可加 `-Offline`。只有指定 `-Install` 才会通过 ADB 安装，多台设备用 `-Serial` 选择。

在 `tv/android` 目录直接运行 Gradle 的 `:app:assembleDebug` 或 `:app:assembleRelease` 也会按需编译 Go 核心：调试包包含 `arm64-v8a` 与 `x86_64`，发布包只保留 `arm64-v8a`。默认选择 SDK 中最新的 NDK，可用 `ANDROID_NDK_HOME` 指定版本。单独运行 `:app:testDebugUnitTest` 无需编译原生库。现有 Bash 打包脚本和发布工作流使用各自预先编译的核心。

## 本地测试

在 Windows 的 PowerShell 7 中运行 `./scripts/test-safe.ps1`。脚本先检查监听代码和 JuStream 本地约定，通过后运行完整 Go 短测试。日常迭代可用 `./scripts/test-safe.ps1 -Fast` 跳过慢速 UI 测试，发布前应运行默认完整集。加 `-CheckOnly` 只跑预检，加 `-Android` 继续离线运行 Android 测试并构建 ARM64 测试包。

Go 测试中的动态监听统一经过 `internal/listener`，绑定前拒绝非回环地址和组播。静态检查覆盖间接调用的业务代码。此限制不阻止客户端出站请求，也不修改防火墙。真实局域网测试使用 `lanintegration` 构建标签，默认不编译。伴侣连通性检查还需显式设置 `JUSTREAM_COMPANION_ADDR` 为自有设备的私网 IP 和端口，并在非短测试下运行。

`justream_policy_test.go` 核查品牌、更新仓库、发布目标、频道顺序及菜单交互；Android 测试核查红果 60% 预加载、连续切集和恢复行为。弹幕压力测试模拟 12 小时媒体时间，检查保留条目数量，真机内存仍需单独测量。
