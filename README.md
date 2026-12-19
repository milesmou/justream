<div align="center">

<img src="docs/app-icon.png" width="96" height="96" alt="聚合视频 (JuStream) 应用图标">

# 聚合视频 · JuStream

![Windows x64](https://img.shields.io/badge/Windows-x64%20Single--File-0078d4?style=flat-square) ![macOS arm64](https://img.shields.io/badge/macOS-arm64-111827?style=flat-square) ![Android TV arm64-v8a](https://img.shields.io/badge/Android%20TV-arm64--v8a%20APK-3ddc84?style=flat-square) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

</div>

## 功能概览

JuStream（聚合视频）是 Windows x64、macOS arm64 桌面端与 Android TV 客户端。当前频道包括红果、哔哩哔哩、人人、MyTV/TVBox、抖音与聚合直播；客厅伴侣、账号与观看记录同步、弹幕、片源自带字幕和本机媒体播放均保留。

桌面端不提供外部播放器、分屏、AI 字幕、在线字幕搜索、投屏或站点插件系统；固定保留红果、哔哩哔哩、人人、MyTV/TVBox、抖音与聚合直播 6 个频道，懂片帝作为 MyTV 原生 Go 内置站点提供。CineFlow 片源与播放参数可在不发布新版客户端的情况下更新，详见 [功能与架构记录](docs/local-changes.md)。

## 上游参考与选择性同步

- **参考上游**：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)。
- **最近一次选择性吸收**：`v0.3.24`（commit [`19cf411`](https://github.com/margbug01/MyDouyin/commit/19cf411524cc730941ebd0179a9d6c3584222daf)，2026-12-18）。本次合入红果合集搜索/详情/选集、多端进度最靠前优先与手动回看、追剧合并与统一状态、榜单与发现预取/刷新、自动切集延迟加载提示、弹幕抽屉计数但未下发说明、播放器重建保留系列画面、推荐题材筛选与游标分页、懂片帝搜索卡按进度续播；抖音直播匿名 `ttwid` 限流回退、扫码超时、验证后刷新隐藏页与楼中楼回复定位、手机搜索验证、分享/私信后台顺序投递与未确认状态、私信未读按会话持久化、隐藏群聊静默、作者作品导航、向上加载最新作品、图文首尾提示与返回重播；B 站 `v_voucher` 风控与首页刷新游标去重；通用进度上报顺序与历史刷新；Windows 分片 MP4 `moov` 上限、Media Foundation 关闭等待、倍速 3× 上限与长按连续音量/倍速、超屏最大化与普通窗口尺寸恢复、小窗残影修复、便携模式后台迁移；TVBox HTTPS 防降级、错误脱敏、容器可写 HOME 与 Linux unidbg 兼容脚本；Android 更新重检失败仍下载已发现版本、安装会话超时回退 `ACTION_VIEW`、旧 WebView 版本识别、竖屏 1080P 解码降档、悬浮窗/分屏方向修复、播放服务前台启动竞态、诊断日志保留 40 行、统一 2× 倍速徽标与电视竖屏弹幕全屏。
- **本次跳过**：插件运行时与插件市场、微信读书、小红书、番茄、喜马拉雅、YouTube/TikTok/SABR/Twitch 海外代理、iOS/Web 客户端、NAS 转码，以及上游新 UI 与功能（抖音三栏网格、网格比例、手势、音量增益、界面缩放、全局静音、自定义快捷键、评论查找/自动滚动、相关推荐过滤等）；未引入上游品牌、版本、发布与更新配置及基础设施，保留本地界面、品牌与发布配置。Android 手机页面只取数据逻辑并按本仓库现有布局做最小适配。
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
go run ./cmd/linesearch -q "片名" -episode 1 -discover -save-discovered
go run ./cmd/linesearch -discover-audit
go run ./cmd/linesearch -discover-audit -cineflow-add net-站点key
go run ./cmd/linesearch -apply-report build.noindex/source-discovery/source-discovery.json -cineflow-add net-站点key
```

第一条只检查全部 CineFlow 内置源的可用性、延迟、分类数和疑似广告提示；第二条同时执行懂片帝线路/断点检查，并把内置源结果合并进 `report.json` 和 `report.md`。第三条默认只读；`-discover` 会从 GitHub 公共仓库、Bing RSS 和候选页面提取并验证 TVBox 订阅，只把公网可达的 CMS/T4 站点加入本次搜索。`-save-discovered` 在上述基础上要求至少一条线路实际解析成功，重新确认 MyTV 能读取后把对应订阅写入「MyTV → 片源管理」，不切换当前活动订阅。可用 `-discover-providers` 选择入口、`-discover-query` 追加搜索词、`-discover-sites` 限制加入站点数；设置 `GITHUB_TOKEN` 可提高 GitHub 限额。其余参数包括 `-subscription`、`-include-hidden`、`-resolve=false`、`-json` 和 `-show-url`。

`-discover-audit` 不需要 `-q`：它搜索公开 TVBox 源，逐个验证首页、示例详情、播放线路和媒体响应，在 `build.noindex/source-discovery` 生成 JSON 与 Markdown 报告，默认不修改内置源。确认报告中的 key 后，使用 `-cineflow-add all` 或 `-cineflow-add key1,key2` 才把技术可用且未被屏蔽的站点并入当前 CineFlow 列表，同时生成可托管的完整 `cineflow-sites.json`；`-apply-report` 可复用已有报告，避免为选择同一批 key 重新抓取。站点请求头、已知水印源和视频帧广告需要按 [功能与架构记录](docs/local-changes.md) 的准入规则复核。设置 `JUSTREAM_CINEFLOW_SITES_URL` 时不会把本地写入误报为生效。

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
