# JuStream 相对上游的改动

基线以 [README 的上游基线](../README.md#上游基线) 为准。这里按模块记录仍生效的本地行为和选择性跳过的内容。每次修改本地行为或同步上游时，同一提交更新对应条目。已采用上游实现的部分从清单移除。

## 合并时怎样对照

后续同步按 [AGENTS.md](../AGENTS.md) 筛选数据源改动和适用于本仓库的必要缺陷修复。逐项核对桌面与 Android 的界面差异，确保布局、样式、导航和交互沿用本地设计。混合提交只移植所需部分，核对时以本地交互测试为准。

在仓库根目录用 PowerShell 7 运行以下命令。先看本地有哪些差异，再输入目标上游标签，列出双方都改过的路径。基线和目标提交需在本地可用。

```powershell
$base = (Select-String -Path README.md -Pattern '对齐基线版本.*?/commit/([0-9a-f]{40})').Matches[0].Groups[1].Value
git diff -w --name-status --find-renames $base HEAD
$target = Read-Host '目标上游标签'
git diff -w --stat $base $target
$local = git diff -w --name-only --no-renames $base HEAD
git diff -w --name-only --no-renames $base $target | Where-Object { $_ -cin $local }
```

选择性同步可能没有对应的合并提交，因此直接比较两个版本的文件树。重叠路径只是优先检查项，跨文件调用、翻译、资源和测试也要一起看。用 `git diff -w $base HEAD -- internal/hg` 查看本地实现，将 `HEAD` 换成 `$target` 查看上游改法。合并后提交前用 `git diff -w --name-status $target` 复核剩余差异，另用 `git status --short` 检查未跟踪文件。

下文 Kotlin 文件相对于 `tv/android/app/src/main/java/dev/margbug/mydouyin/tv/`，测试文件在对应的 `src/test/java/` 目录。应用 ID 与 Kotlin 包路径分别维护。

## 品牌、平台与发布

### 品牌与应用图标

产品中文名为「聚合视频」，英文品牌为 JuStream。Windows 可执行文件为 `JuStream.exe`。桌面、托盘、Android TV 图标和电视横幅使用 JuStream 资源，各内容模式仍可保留各自图标。私信未读和清零后的托盘提示使用「聚合视频」，英文覆盖表在 `internal/app/i18n_en_justream.go`。核对 `TestDMNotificationTray`，并检查 `internal/app/applog.go`、`internal/core/diagnostics.html` 与 `ui/DiagnosticsDialog.kt` 的反馈链接都指向 `milesmou/JuStream`。

主要文件有 `main.go`、`mygo.json`、`resources/icon.svg`、`resources/icon.png`、`internal/app/logo.go`、`internal/app/tray.png`、`internal/companion/firewall_script.go`、`docs/app-icon.png`、`tv/android/app/src/main/res/`。

### 发布目标与工作流

- 独立浏览器客户端与镜像发布超出当前客户端范围，未引入 `cmd/mydouyin-web/`、`internal/webclient/`、`internal/media/platform_web_linux.go` 和配套的 `mydouyin_web` 构建条件、`Dockerfile.web`、`docker-compose.web.yml`、`deploy/web*` 和 `.github/workflows/web-docker.yml`。核对发布产物仍为 Windows、macOS 和 Android，伴侣服务保留原部署方式。

正式发布只构建 Windows x64 单文件、macOS arm64 和 Android TV arm64-v8a 单包。由 GitHub Actions 手动触发并发布至 GitHub Releases，每次正式发布后自动清理旧的 Release 与对应标签，只保留最新 5 个版本。TV 本地构建可调用 Go 核心构建逻辑，PowerShell 脚本提供测试、离线和可选安装流程。Windows 跳过安装器，不另发 ZIP。macOS 在 Ubuntu 上交叉编译，跳过 DMG，并用 `rcodesign` 做临时签名。

主要文件有 `.github/workflows/release.yml`、`mygo.json`、`scripts/build-release.sh`、`scripts/build-windows.ps1`、`scripts/build-tv-debug.ps1`、`scripts/build-android-tv.sh`、`scripts/build-android-tv-core.sh`、`scripts/publish-release.sh`、`tv/android/app/build.gradle.kts`、`tv/android/app/go-core.gradle.kts`。

- 沿用 JuStream 统一版本和更新源，未采用上游 `mobile-version.txt`、`scripts/release-{desktop,mobile}.sh`、`scripts/merge-sha256sums.py` 与移动清单分流。核对 `internal/core/update.go`、`internal/netproxy/mirror.go` 和 Android Gradle 版本仍对应本仓库发布。桌面设置的 GitHub 主页指向本仓库，用 `internal/app/settings_github_test.go` 核对。

### 应用更新

Windows 与 Android TV 从 `milesmou/JuStream` Releases 检查并下载更新，依次尝试 `gh-proxy.com`、`ghproxy.net` 与 GitHub 直连。每条线路等待响应头最多 3 秒。保留 `mygo.json` 的本地更新公钥、`justream` 文件名前缀和独立版本号。电视设置仅显示版本号。Android 包名 `com.tv.justream`，版本名从 `0.1.0` 起。正式工作流以 `100000 + github.run_number` 递增 `versionCode`，本地构建可通过 `-PversionCode=<数字>` 指定。`tv/android/.gitignore` 排除本地签名文件和版本计数文件，`tv/android/gradle.properties` 关闭配置缓存。

主要文件有 `internal/app/update.go`、`internal/core/update.go`、`internal/netproxy/github_release.go`、`internal/netproxy/mirror.go`、`tv/android/app/build.gradle.kts`、`ui/AppUpdate.kt`、`.github/workflows/release.yml`。

### 官方依赖与上游基础设施切断

- `go.mod` 的依赖改用官方仓库 `github.com/beilunyang/openhongguo`（`v0.4.1`）与 `github.com/egoist/mygo`（`v0.11.1`），不再依赖 `margbug01` fork。`internal/hg/hgsign` 的移植来源注释同步指向官方仓库。
- 运行时不再回退上游基础设施：红果 `DefaultPlaybackConfigURL` 置空并使用内置配置；TVBox 引擎清单仅由显式 `JUSTREAM_TVBOX_ENGINE_MANIFEST_URL` 启用，设置页和伴侣管理页不再提供在线安装引擎或下载链接，只保留从本地 `.zip` 或自备 HTTP(S) 地址安装；插件市场没有默认远程索引，由用户自行添加来源；镜像与更新只走本项目 GitHub Releases。
- 发布脚本 `scripts/publish-release.sh`、`scripts/publish-site.sh`、`scripts/publish-hg-config.sh`、`scripts/publish-tvbox-engine.sh` 的 R2 与 Pages 配置必须显式传入，不再带有上游默认 bucket、项目名或域名；TVBox 引擎发布脚本的默认上游改为 `qfw66/xiugou-tv`，默认 GitHub 仓库为本项目。
- `docs/index.html` 重写为 JuStream 页面，只链接 `milesmou/JuStream` 与 Releases，保留明暗主题；旧 MyDouyin 截图、YouTube/TikTok 图标、旧 `sitemap.xml` 与硬编码 Pages 域名已删除，`docs/robots.txt` 不再声明旧站点。
- 核对方法：`rg -n -i 'margbug01|imclawd|mydouyin\.pages|r2\.dev|workers\.dev' internal cmd scripts .github` 应无命中（历史文档除外）；对发布脚本运行 `bash -n` 与 `bash scripts/test-build-release.sh`；运行 `go test -short . ./internal/...`，并构建 Android 调试包确认 WebUI 与设置页没有在线安装入口。

## 内容模式与桌面交互

### 内容模式和代理取舍

共享核心插件市场在 `internal/core/plugin_market.go` 中使用空代理地址创建客户端。运行 `go test -short ./internal/core -run Market` 核对市场列表、安装接口及重装懂片帝后仍隐藏独立频道。

Windows 与 Android TV 下线 YouTube、TikTok 并移除独立「懂片帝」频道（懂片帝已整合为 MyTV 全订阅通用内置站点），默认打开首个频道（红果）。Android 冷启动使用已配置的默认频道，已下线或隐藏的频道回退至首个可见频道。用 `StartupModeTest` 和 `PlaybackNavigationTest` 核对。桌面、Android TV、手机端设置（`ui/phone/PhoneSettingsScreen.kt`、`PhoneSettingsSubpages.kt`）、扫码助手、伴侣服务端及底层网络层移除通用代理配置、系统代理读取和代理回退，网络请求直连。TV 与手机端均不接入 `proxyUrl`、`tvboxUseProxy`、`saveProxyUrl`、`ModeInfo.needsProxy` 和 `NativeReverseBridge.kt` 的代理转发，也不展示 YouTube 画质/布局设置。保留 GitHub Releases 更新镜像与本地媒体流转发。

- 频道入口见 `internal/app/mode.go`、`internal/core/mode.go`、`ui/AppRoot.kt` 和 `core/Models.kt`。
- 直连设置见 `internal/netproxy/proxy.go`、`internal/app/settings.go`、`internal/core/settings.go`、`internal/core/remote.go` 和 `internal/companiond/settings.go`。

海外网页代理随平台一起跳过。2026-12-17 已彻底移除 YouTube、TikTok 与 SABR 链路：`internal/yt`、`internal/tiktok`、`internal/media/sabr*.go` 及 Android 对应页面、图标均已删除；历史配置键（如 `tiktokRegion`）只在保存时清理，旧链接在打开时直接拒绝，YouTube/TikTok 仅作为退役来源出现在兼容校验中。合并时也要核对搜索、快捷键、配置备份、插件 HTTP 请求和伴侣管理页。

### Windows 媒体回环代理绕过

`internal/media/wininet_windows.go` 按上游 #772 在系统开启手动代理时为进程内 WinINet 补齐 `localhost;127.*;[::1];<local>` 回环绕过，不写系统代理注册表，也不在设置页恢复通用代理入口。Windows 11 26H2 上 `INTERNET_OPTION_REFRESH` 不能清除进程级代理覆盖，因此本地清除覆盖时改为读取系统 `INTERNET_PER_CONN_OPTION_LIST` 并通过当前非空会话写回；`SyncLoopbackProxy` 将系统代理快照纳入变更判断，使运行期切换代理后能重新同步。`internal/media/wininet_windows_test.go` 使用 `InternetQueryOptionA` 读取 `INTERNET_OPTION_PROXY` 结果，兼容该构建上 `InternetQueryOptionW` 返回 ANSI 字符串的行为。运行 `go test -short ./internal/media -run 'TestWinINet|TestLoopbackProxy'` 核对。

### Windows 导航栏与频道切换

左侧导航嵌入页面并固定为窄栏，图标下显示菜单名称。「下载列表」简写为「下载」。B 站侧栏的显隐、排序与恢复默认采用上游 `BiliDockOrder` / `HiddenBiliDock`，在 `internal/app/bili_ui.go` 核对「稍后再看」下方仍显示「下载」，点击可打开下载列表。抖音精选页签的显隐与恢复默认采用上游「精选分类管理」（`HiddenDouyinPickTabs`）；红果、抖音仍移除「引力场」入口，分别默认进入「发现」「精选」。视频网格滚动后，回顶按钮固定在侧栏底部并为菜单留出空间。首页、搜索页和播放页均不启用左缘频道浮窗。核对 `internal/app/mode.go` 和 `internal/app/ui.go`，鼠标停在左缘不会弹出跨频道菜单。左上角模式菜单为每频道一张卡片、每行三张，不合并分组。窗口标题、主页模式菜单和频道设置统一使用频道短名，顺序为红果、B站、人人、TV、抖音、番茄、聚合直播、喜马拉雅（懂片帝作为 MyTV 内置站点，不再单独占频道）。

主要文件有 `internal/app/ui.go`、`internal/app/mode.go`、`internal/app/dy_dock.go`、`internal/app/dock_back_to_top_test.go`、`internal/app/dock_away_test.go`、`internal/app/hub_ui.go`、`internal/app/hub_providers.go`、`internal/app/mode_test.go`。

### 桌面播放布局与选季

桌面点播短按左右方向键跳转 5 秒。按住 300 毫秒后显示目标时间和进度，每 200 毫秒更新一次，步长与电视端一致，按 5、30、60 秒逐级加速。松开才执行一次跳转，切换播放对象后取消预览。主窗口、小窗和 B 站独立窗口共用 `internal/app/arrow_seek.go`。默认长按 D 仍为临时倍速。用 `TestArrowSeekTiers`、`TestArrowSeekRelease`、`TestArrowSeekCancelledOnPlayerChange` 和 `TestBiliMultiWindowSideBySideOpenCloseAndIsolation` 核对。

全屏和网页全屏时，进度条与右上角本地时间随操作显示，正常播放静置 2.5 秒后淡出，底部不留迷你进度条。窗口播放仍保留迷你进度条。全屏短视频自动连播不唤起控件，即使勾选了「切换视频时显示文案」。核对 `internal/app/shortcuts.go`、`internal/app/seek_preview.go`、`internal/app/app.go` 和各播放器顶部控件，运行 `TestFullscreenControlsFollowSeek`、`TestBiliMiniProgressWhenControlsHide` 和 `TestImmersiveVideoSwitchKeepsHUDHidden`。

红果登录后，`internal/hg/playback_fallback.go` 仅向官方固定域名的内置播放路径附加当前会话，禁止携带凭据跟随重定向。自定义路径、其他域名和退出登录后的请求不带账号凭据。采用上游相邻集批量签名解析、线路恢复与匿名设备冷却重试时继续遵守该边界。`internal/hg/errors.go` 将网关空响应提示为可重试的网络错误，保留日志编号和手动重置入口。运行 `go test -short ./internal/hg -run "PlaybackAccountSession|PlaybackGatewayError"` 核对。

红果、B站、人人、TVBox 和插件播放页隐藏左侧栏目且保持画面居中，返回列表恢复侧栏。红果选季每组最多 10 季，季按钮与集按钮一致。播放页选集抽屉采用固定格宽（`56×36`）、固定间距（`8px`）与固定左右边距（`13px`），5 列恰好填满 `340px` 抽屉（含 `2px` 边框），左右边距完全对称，分隔横线撑满内容区宽度。红果播放页和详情页的已看集与未看集样式一致，保留当前播放高亮、下载状态和续播记录。核对 `internal/app/hg_player.go` 和 `internal/app/hg_ui.go`，用 `TestHGPlayerSeasonPreview` 与 `TestHGEpisodeDrawerMarksPlayedThrough` 确认不显示已看标记但保留底层已看与续播记录。

主要文件有 `internal/app/ui.go`、`internal/app/bili_ui.go`、`internal/app/hg_player.go`、`internal/app/hg_ui.go`、`internal/app/plugin_player.go`、`internal/app/tv_ui.go`、`internal/app/bili_watch_layout_test.go`、`internal/app/hg_player_test.go`。

### 桌面端外部播放器

桌面端已整体移除外部播放器接入，不再检测、调用或展示 PotPlayer、mpv、VLC、IINA 等程序，也不提供外部播放按钮、设置项、启动参数、默认外部打开、失败回退、状态字段、配置备份/同步字段或相关文案。媒体层保留 `ErrNeedsExternalPlayer` 作为内置播放器无法处理片源时的内部错误哨兵，只用于生成应用内提示，不再交给外部程序；内置播放所需的本机流转发继续保留。

主要文件有 `internal/app/tv_player.go`、`internal/app/hg_player.go`、`internal/app/bili_player.go`、`internal/app/rr_player.go`、`internal/app/plugin_player.go`、`internal/app/settings.go`、`internal/app/settings_backup.go`、`internal/tvbox` 与 `internal/app/i18n_en_*.go`；原 `internal/app/ext_player*.go` 和 `internal/tvbox/extplayer*.go` 已删除。核对各播放栏、设置页和备份配置均无外部播放入口或字段，并运行 `go test -short ./internal/app ./internal/tvbox`。

### 桌面端分屏

桌面端已整体移除分屏、侧栏播放和独立副窗口：不再创建第二播放区域，分屏按钮、分屏快捷键、拖拽换栏、侧栏模式切换、分屏状态与配置字段，以及 `--new-window` / `--secondary` 启动参数均已删除。B 站自身独立多窗口继续保留，用于 B 站的新窗口播放；MyLive 多画面网格的 `1x2` / `2x1` / `1+2` / `2x2` 布局和网格拖拽属于直播页自身功能，不属于桌面分屏。

主要文件有 `internal/app/desktop_layout.go`、`internal/app/app.go`、`internal/app/ui.go`、`internal/app/mode.go`、`internal/app/shortcuts.go`、`internal/app/cli.go`、`internal/app/live_hub.go`、`internal/app/live_hub_grid.go` 和 `internal/app/bili_window.go`；原 `internal/app/split*.go` 已删除。核对播放栏和模式菜单无分屏入口、旧 CLI 参数会被拒绝，同时 B 站独立多窗口与 MyLive 多画面仍可用，并运行 `go test -short ./internal/app`。

### 桌面端 AI 字幕

桌面端已整体移除 AI 实时字幕。红果、B 站直播、人人、MyTV、插件播放器和 MyLive 网格不再显示字幕能力中原本仅由 AI 提供的入口，普通字幕菜单继续保留；设置页移除 AI 字幕接口、本地模型、GPU 组件与自动启用配置，旧 `aiSub` / `aiSubAuto` 字段不再读取且会在下次保存时清理。原 `internal/aisub`、字幕音频提取/解码及模型安装代码已删除，代理中仅服务该功能的音频分流标头和行为也一并移除。

保留的字幕能力包括 B 站 CC 字幕、MyTV 片源自带字幕和 MKV 内嵌字幕、本地视频同目录字幕、字幕大小以及下载时保存字幕；自动翻译随 AI 字幕链路一并移除。主要文件有 `internal/app/subtitles.go`、`internal/app/settings.go`、`internal/app/settings_backup.go`、各播放器实现和 `internal/app/i18n_en_*.go`；原 `internal/aisub/`、`internal/app/aisub*.go`、`internal/app/live_aisub.go` 与 `internal/media/subtitle_audio*.go` 已删除。核对各播放器菜单及设置页无 AI 字幕入口，确认 B 站 CC 字幕和 MyTV 内嵌/外挂字幕仍可选择并显示，再运行 `go test -short ./internal/app -run 'TestSettings|TestEnglishHasEveryString|TestShownTextGoesThroughTl'`。

### MyTV 在线字幕搜索

MyTV 不再提供「在线搜索字幕」，字幕菜单只列当前片源返回的外挂字幕和容器内嵌字幕。原在线查询接口、公开字幕站解析与结果排序代码已删除，英文翻译中的对应提示也已清理；4K 海外源仍使用 TMDB / every.film 元数据。

主要文件有 `internal/app/tv_player.go`、`internal/app/tv_test.go`、`internal/tvbox/types.go`、`internal/tvbox/subtitles.go`、`internal/app/i18n_en_tvbox.go`；原 `internal/tvbox/online_subs.go` 与测试已删除。核对 MyTV 字幕菜单无「在线搜索字幕」，片源自带与 MKV 内嵌字幕仍可切换，并运行 `go test -short ./internal/app -run TestTV` 与 `go test -short ./internal/tvbox`。

### 桌面端投屏

桌面端 MyTV 不再提供 DLNA 投屏：播放栏「投屏」按钮、投屏菜单、局域网设备扫描、投屏会话与切集续投、UPnP/SSDP 后端及 `CastDevice` 类型均已删除。原供 DLNA 电视取流的 `ExposeLANProxy`、独立 LAN 监听和地址改写一并移除，本机回环代理继续服务内置播放。投屏菜单内的「发送到客厅电视」桌面入口及 `tvSendToLivingRoom` 也已移除，客厅伴侣的配对、配置和观看记录同步保持不变。

主要文件有 `internal/app/tv_player.go`、`internal/app/tv_state.go`、`internal/app/companion.go`、`internal/media/proxy.go`、`internal/tvbox/types.go`、`internal/app/i18n_en_tvbox.go`、`repo_invariants_test.go`；原 `internal/tvbox/cast.go`、`internal/tvbox/cast_test.go` 与 `internal/media/proxy_lan_test.go` 已删除。核对播放栏与菜单无投屏或发送到电视入口，并运行 `go test -short ./internal/app ./internal/media ./internal/tvbox` 与根目录的网络监听测试。

### 懂片帝线路选择

MyTV 在 `internal/tvbox/merge.go` 将「第4季」与「第四季」归为同一季。用带季号的片名搜索时，未命中目标季的 CMS 会用主标题补查，只追加目标季。打开合并结果时并发读取懂片帝和 CMS 详情，排除已知年份不同的条目。从懂片帝片库或历史直接进入时也会补查当前订阅中的可搜索 CMS。

`internal/tvbox/episode_grid.go` 为同片线路生成一份选集列表。电视剧按季号、集号匹配，综艺按日期、期号、上下篇、内容类型及环节名匹配。`internal/tvbox/variety.go` 在合并前只保留综艺正片和纯享，排除加更、花絮、预告、先导、回顾、彩蛋和直播回放等附加内容。仅标日期的条目须有其他线路的同日正片佐证。分期变化后按名称恢复历史位置。每条线路保留各集原始令牌或地址。相同采集站按来源 ID 和别名去重，优先使用可直连的独立 CMS 地址，逐集补缺。`internal/tvbox/collection.go` 按官方、MG、其他未分级直连、非凡、最大、电影天堂、猫眼、暴风、爱奇艺、360、1080、已允许的水印源排序。

桌面端 `internal/app/tv_player.go` 和 Android TV `internal/core/mode_tvbox*.go` 选择同一集时只列出收录该集的线路。懂片帝从首集建立候选，播放时按当前集返回的菜单过滤。切到 CMS 后查询对应的懂片帝菜单，无菜单时保留已有候选。原线路缺集时自动改用收录当前集的线路。Android TV 的 `AppViewModel.kt` 切换时传入当前线路与集位置，详情页只显示一份选集。桌面端片源与线路独立滚动，网盘和交互站点仍单独切换。线路名省略「懂片帝 · 」前缀，兼容旧历史。

综艺按期选播。`internal/tvbox/issues.go` 按期号、上下篇归组，日期可唯一对应期号时补齐缺失标记。桌面端 `internal/app/tv_issues.go` 和 Android TV `ui/IssuePicker.kt` 只显示每期一个入口，点击默认从本期首段正片开始。纯享按期展开，无法归期的片段放入「其他纯享」。连播和 Android TV 的 `ui/PlaybackQueue.kt` 预加载只沿正片顺序前进，末期或纯享播完停止。自动选源按优先级选可用线路，手动换源保留当前分段与进度。

运行 `go test -short ./internal/tvbox ./internal/plugin ./internal/core ./internal/app -run 'Issue|Collection|TestMatchEpisode|TestTVMergedSearchAndSwitchAltSource|TestTVLongRouteMenuScroll'`。双端搜索「现在就出发 第四季」，确认只显示 10 个期数入口，第 1 期上、下依次连播至第 2 期上，检查第 10 期下正片在懂片帝、暴风、非凡之间切换时保持同一期，确认同日的纯享片段保留，次日加更和其他附加内容不显示。

相同播放地址的线路合并，同名但地址不同的线路编号区分。自动选线并行探测多个候选，线路菜单集中于播放器控制栏。选线和加载视频分别呈现加载状态。

第三方直连源按实测结果分级处理：移除不可用源（`jinying`、`jszy`、`uku`、`liangzi`、`dbzy`、`wujin`）；桌面端与 Android TV 统一提供「允许含水印广告的源」（`allowAdSources`，默认关闭），关闭时隐藏硬编码博彩水印/片头赞助文字源（`hhzy`、`hongniu`、`subo`、`xinlang`、`ikun`、`mdzy`、`suoni`、`maotai`），开启时作为最末兜底；播放排序上官方线路优先，第三方源按「纯净源（`mgzy`）→ 未知源 → 可移除断点的插播源（`bfzy`、`iqiyi`、`zy360`、`yyzy1080` 等）→ 水印源」递减。MyTV 内置源（`internal/tvbox/builtin.go`）移除不可用的 `wujin`、`lzi`、`ruyi`，保留 8 个无硬编码水印的可用站。

桌面端 MyTV 在 `internal/app/tv_player.go` 不再提供标题栏或控制栏的外部播放入口，也不保留默认外部打开与失败回退；遇到内置播放器不支持的片源时只在应用内提示。打开点播或直播并展开控制栏，确认两处均无外部播放入口。

TV 端在 `internal/core/mode_tvbox.go` 启动时通过 `internal/tvbox/store.go` 恢复旧版已初始化但订阅为空的 CineFlow 配置。原选中项失效时优先选回已有的 CineFlow，保留有效的自选源。旧版无法区分主动删除与配置丢失，升级时可能恢复一次。新版通过 `builtinRemoved` 记录主动删除。运行 `go test -short ./internal/core -run CineFlow` 核对。

懂片帝内置插件版本升至 `0.1.4`，并通过 `internal/tvbox/plugin_site.go` 与 `internal/plugin/tvbox_bridge.go` 以 `SitePlugin`（「内置」协议）作为全局内置站点注入到所有 MyTV 订阅（含无订阅状态）；同时 MyTV 首次启动默认启用内置 `CineFlow 内置源`（桌面端 `Store.EnsureDefaultBuiltinSubscription`，TV 端 `Store.EnsureTVBuiltinSubscription`）。桌面端和 Android TV 共用 Go 层的线路规则（`internal/plugin/dongpian_lines.go`）。`internal/plugin/runtime.go` 对内置和商店安装的懂片帝插件统一检查剧集线路、单条解析结果和最终播放地址。按来源 ID 识别并移除同地址别名，命中屏蔽名单时改选可用直连，缺少可用直连时返回错误。桌面端关闭开关时清理当前菜单和线路缓存，保留正在播放的流。开启时水印线路不参加并行测速。

核对时运行 `go test -short ./internal/tvbox ./internal/plugin ./internal/app -run 'TestDongpian|TestJuStreamPolicy'`。`internal/plugin/tvbox_bridge_test.go` 核对懂片帝站点在 MyTV 中的首页、分类、搜索、详情与播放桥接；`internal/plugin/dongpian_lines_test.go` 模拟安装忽略开关的高版本插件，检查自动选线、历史偏好、单线解析和仅剩广告源的情况。重新打开剧集，确认关闭开关后菜单中没有「新浪资源」，开启后该源排在普通线路之后。

主要文件有 `internal/app/plugin_line_probe.go`、`internal/app/plugin_player.go`、`internal/app/plugin_state.go`、`internal/app/settings.go`、`internal/plugin/builtin/dongpian/plugin.ts`、`internal/plugin/runtime.go`、`internal/plugin/registry.go`、`internal/core/settings.go`、`tv/android/app/src/main/java/dev/margbug/mydouyin/tv/core/Models.kt`、`tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/Panes.kt`、`internal/plugin/dongpian_plugin_test.go`。

## 红果与共享核心

### 红果节点竞速与选择

`internal/hg` 传输层对栏目列表、筛选、搜索、详情等只读 GET 请求每轮最多并行竞速 3 个节点。首个健康响应返回后取消其他在途请求。结合失败后 90 秒冷却和 EWMA 耗时记忆动态优选节点。POST 注册请求仍按顺序故障切换。桌面与 Android TV 共用此传输层。

主要文件有 `internal/hg/api_hosts.go`、`internal/hg/client.go`、`internal/hg/api_hosts_test.go`、`internal/hg/hg_test.go`。

红果发现页部分频道优先走短剧筛选接口，分页游标带 `sf:` 前缀。桌面筛选面板和首屏列表并行加载。设备资料按文件状态缓存，传输层处理 gzip。核对 `internal/app/hg_state.go` 和 `internal/hg/client.go`。

### Windows 画面冻结与解码回退

播放时钟仍走但画面停止更新时，按绘制帧检测并尝试恢复。根据实际解码结果调整 Media Engine 与 Source Reader 的优先级，预加载切集也保留重试信息。另在分离音视频同步中防止分离状态为空时继续访问。

主要文件有 `internal/app/hg_player.go`、`internal/app/hg_picture_test.go`、`internal/media/split_windows.go` 和 `internal/media/split_ending_windows_test.go`。

### 红果预缓冲、会话与进度

红果详情在 `internal/core/mode_hongguo.go` 中使用顶层 `SeasonLabel` 和 `Seasons`，不重复生成 `Card.Extra["seasons"]`。核对 Android 多季抽屉的当前季与待上线标记。`CoreClient.kt` 使用上游 `legacyHevcDecoder`（覆盖全部 Android 7 以下旧款电视）传递 HEVC 标记时仍携带 `activeSession`，连续切集时检查会话复用。

桌面播放到 60% 时预先打开下一集解码器并暂停在首帧。Android TV 在 60% 通过 ExoPlayer 队列预缓冲下一集。详情页预解析结果可复用于手动选集。核心优先保留播放中的会话。红果按分集 ID 校验进度并在返回前落盘，沿用本地异步上传与完播标记，其他来源保留按标题排队的写入方式。Android 退出播放后刷新详情时合并刚看完的集数，避免旧响应覆盖已看标记。用 `TestHongguoFlushBeforeContinueWatching`、`HongguoResumeTest` 和 `HongguoWatchedEpisodesTest` 核对切集后立即续播与已看标记。在账号首页合并云端历史时，`internal/app/hub_providers.go` 仍过滤本地已删除的记录。删除历史后刷新并检查该剧不会重新出现。

主要文件有 `internal/app/hg_player.go`、`internal/app/hg_state.go`、`internal/core/mode_hongguo.go`、`internal/core/mode_hongguo_progress.go`、`internal/core/progress_queue.go`、`internal/core/core.go`、`player/PlaybackController.kt`、`ui/PlaybackQueue.kt`。

完播时一次写入末集进度和完成标记，避免留下片尾续播点。历史快照通过指针编码，规避 Android ARM64 转译环境下的反射复制崩溃。核对 `internal/hg/history.go`、`internal/hg/history_transition_test.go`、`internal/core/active_session_test.go` 和 `internal/core/progress_queue_test.go`。

## Android TV

### 手机和平板横竖屏导航

`ui/AppRoot.kt` 按可用宽度切换导航。宽度达到 600 dp 时，`ui/phone/TabletSidebarShell.kt` 复用 TV 的 `ui/Rail.kt` 和平台选择网格，搜索、续看、模式、频道和设置集中在 80 dp 左栏。高度不足 400 dp 时整栏可滚动。平板折叠按钮位于窄栏底部，折叠后从左侧展开，沿用上游折叠偏好。用 `TabletSidebar894Test` 核对内容宽度及恢复。窄屏保留手机底栏和顶部频道。旋转时复用内容区域，手机横屏保留紧凑详情页。用 `CompactTouchLayoutAndGridTest` 核对横屏侧栏滚动、切换平台和竖屏导航。

### 手机和平板浏览与全屏播放

`ui/AppRoot.kt`、`ui/phone/PhoneBrowseScreen.kt` 的网格、短视频和分栏频道复用 TV 的 `ui/BrowsePanes.kt`，保留触控菜单。红果推荐和抖音先显示封面，点击封面或标题进入独立播放器，长按打开卡片菜单。返回后恢复频道列表。不采用上游嵌入式滑动流的侧栏全屏按钮和对应测试场景。触控热区见 `ui/Components.kt`。

`ui/phone/PhoneLongPlayerScreen.kt` 的视频和直播默认全屏，返回键回到上一页，退出全屏按钮保留播放并显示简介及评论。手机根据视频宽高比和屏幕方向偏好旋转，平板原位全屏。`PhoneShortFeedScreen.kt` 隐藏系统栏，复用 `player/PlayerScreens.kt` 的 4 秒控件计时，自动切集不唤起进度条。用 `CompactTouchLayoutAndGridTest`、`PhoneLongPlayerTest`、`PhoneShortFeedTest`、`PhoneAudioSessionTest` 和 `ShortProgressUiTest` 核对。

### 手机和平板轮播

`ui/phone/PhoneMediaCards.kt` 在同一个 `BoxWithConstraints` 内更新轮播页数和卡片键，避免刷新时用新页码读取旧列表。用 `PhoneBrowseUiTest.heroRefreshShrinksToOneCardWhileOnSecondPage` 核对滑到第二页后，列表在 4 张、1 张和空列表之间切换时能正常展示，点击播放能选中刷新后的作品。

### 短视频播放菜单

电视短视频播放信息只在操作菜单展开且未清屏时显示。红果取消清屏开关，选集标题显示当前季和总集数；多季短剧在选集抽屉与详情页展示与桌面版一致的选季与选集布局（每组 10 季与每组 30 集的左对齐换行分组胶囊、左右边距一致的 5 列对齐季/集网格、同区滚动、高亮当前季并标注待上线季，支持直接切季）。季名先从关联季提取，再从标题回退。切集时区分封面和延迟加载提示，避免短暂切换时闪烁。舞台布局仍拆分在 `player/ShortStageLayout.kt`，不把重复定义放回 `PlayerScreens.kt`；合入上游滑动预览、简介页签、验证弹窗与三列封面时，将新增的 `SHORT_SLIDE_NEIGHBOR_TAG` 等常量补入该文件，`PlayerScreens.kt` 保留本地 MyTV 综艺自动选线按钮。`Models.kt` 不恢复 `ProxyUpdate`；`AppViewModel.kt` 保留 TVBox 站切换状态并合并上游抖音精选分类过滤。

主要文件有 `internal/core/model.go`、`internal/core/mode_hongguo.go`、`core/Models.kt`、`ui/AppViewModel.kt`、`ui/DetailScreen.kt`、`player/PlayerScreens.kt`、`player/ShortStageLayout.kt`、`ui/HongguoNextSeasonTest.kt` 和 `player/ShortProgressUiTest.kt`。

### MyTV 发现页、片源选择与模块精简

桌面端与 Android TV 的 MyTV 移除「直播」与「网盘」模块入口（桌面侧栏保留发现、片库、我的；Android TV 频道保留发现、片库、片源；片源管理仅保留 TVBox 订阅管理，移除网盘连接与扫码登录卡片）。双端 MyTV 搜索统一默认采用「同片归并」（桌面端移除「同片归并 / 按站查看」切换按钮，Android TV 核心搜索经 `tvbox.MergeSearchHits` 按片名合并并标注片源数量），且 `MergeSearchHits` 固定将懂片帝（`dongpian`）置顶为同片归并的首选默认片源。本机 T3 默认关闭。开启后沿用上游的 `:tvbox_dex` 独立进程隔离与脚本源区分，同时保留本地并发测速选站，解析失败时尝试备用站点。采用上游伴侣 15 秒心跳与 5 秒桌面引擎建连超时；已配对电脑离线且本机 T3 关闭时，核心返回 `need_local_t3` 并提示「已配对的电脑现在不在线」，文案保持本地品牌「聚合视频」。本地默认启用 CineFlow 内置源，离线回退测试需关闭 `enableTVBoxBuiltinDefaults` 初始化默认订阅。核对 `internal/app/tv_ui.go`、`internal/core/mode_tvbox.go`、`internal/core/mode_tvbox_select.go`、`ui/TvboxPanes.kt`、`core/LocalSpider.kt`、`core/SpiderService.kt`，运行 `TestTVBoxAutoSite` 和 `LocalSpiderTest`。

Android TV 通过 `filter=lazy%3D1` 先取本地历史和栏目清单，再独立请求屏幕附近的栏目并预取下一行。片源推荐和各分类互不等待，横向浏览到行尾时加载下一页，失败可在该行重试。未指定按需加载的客户端仍取得完整发现页。

主要文件有 `internal/core/mode_tvbox.go`、`ui/AppViewModel.kt` 和 `ui/BrowsePanes.kt`。用 `TestTVBoxLazyDiscover` 核对首屏清单不请求分类、按游标单独取数，用 `TvboxDiscoverTest` 核对并发返回、翻页去重和重试。真机核对慢片源不阻塞热门电影，向下浏览及横向翻页时焦点保持正常。

「发现」的片源推荐与「片库」共用站点选择结果。当前订阅有多个可见 CMS 站点时，自动选择会并发加载真实首页，最多同时请求 6 站，单站限时 3.5 秒，整轮限时 8 秒。首个返回影片或分类的站点胜出，取消剩余请求，复用首页 15 分钟。片库首个站点按钮显示实际站点和首页耗时。手选站点优先尝试 3 秒，失败时临时切换，不覆盖已保存的偏好。切站清空旧筛选，分类、目录、翻页和已有影片继续使用原站编号。自动测速不启动爬虫引擎，不跨订阅。

在 `internal/core/mode_tvbox_select.go` 核对选站逻辑，用 `TestTVBoxAutoSite` 检查慢站取消、空站跳过、偏好保留和切订阅后的缓存隔离。真机核对默认站超时时两个页面可从同一备用站加载，片库站点选中状态与影片来源一致。

### 播放恢复与诊断

在 `player/PlaybackController.kt` 中，红果解码失败仍走本地会话刷新和预加载恢复，其他点播重建播放器后再次解码失败时调用 `ui/AppViewModel.kt` 的上游降档逻辑。核对连续解码失败后能否从原进度切换画质，并检查红果下一集预加载。合并时保留本地队列、重试计数和分享范围。点播网络故障时最多等待 60 秒并从原进度继续。可尝试备用线路，每集最多自动恢复两次，之后可由确定键或点击重试。直播单独用 `player/LiveStallTracker.kt` 判断连续缓冲或短时间反复卡顿，并在触发后冷却。低内存设备限制封面解码尺寸和预加载数量，弹幕按播放窗口清理。在「设置 → 通用与播放 → 播放恢复与诊断」可分别开启默认关闭的自动降画质和诊断浮层。分享只导出最近采样的播放参数、性能计数和内存用量，不包含播放地址、标题、账号或请求头。

主要文件有 `player/VodRecovery.kt`、`player/PlaybackController.kt`、`player/PlaybackDiagnostics.kt`、`player/Danmaku.kt`、`ui/AppViewModel.kt`、`ui/AppRoot.kt`、`player/VodRecoveryTest.kt`。

### TV 播放器遥控器按键

长视频、短视频、短剧和直播在播放画面短按确定暂停或继续，长按确定或按菜单打开功能面板。播放报错时确定键重试。上下键、频道键和上一首或下一首键按内容切集、切视频或换台。返回键先关闭面板，在播放画面才退出。

点播左右键和短视频面板快退、快进按钮共用 5 秒步长。长按方向键时按遥控器重复次数加速预览，第 10 次重复起每步 30 秒，第 30 次重复起每步 60 秒。松开或按确定跳转，返回取消预览。独立快退和快进键每次跳转 30 秒。短视频的选集和评论移入功能面板，触屏长按倍速保留。直播左右键打开频道列表，不执行进度跳转。

正常播放静置 4 秒后隐藏进度条和右上角时钟。短视频与短剧自动切集、缓冲或恢复播放不重新显示已隐藏的控件，遥控器或指针操作可以唤起。播放时间显示可选「随操作显示」或「不显示」，旧版「始终显示」回退到「随操作显示」。用 `PlayerClockAndOrientationTest` 和 `ShortProgressUiTest` 核对时钟设置、自动连播和按键唤起。

触屏设备外接方向键仍按触控方向偏好显示，按菜单可打开短视频面板，手指触屏收起面板，鼠标点击不切换输入方式。用 `MainActivity.kt`、`FocusStyleTest` 和 `TouchImmersiveSystemBarsRobolectricTest` 核对。

主要文件有 `remote/RemoteMachine.kt`、`ui/AppViewModel.kt`、`player/PlayerScreens.kt`。用 `RemoteMachineTest` 核对各播放模式短按、长按、重复事件和返回路径，用 `ShortProgressUiTest`、`SleepTimerUiTest`、`TouchImmersiveSystemBarsRobolectricTest`、`PlayerWheelTest` 核对进度预览、选集、评论、定时、滚轮和触屏切换。

### 导航、焦点与模式选择

电视保留固定窄侧栏和遥控器焦点，`ui/AppRoot.kt` 的 `TvModePickerOverlay` 按本地频道顺序居中展示独立卡片。触控宽屏复用该选择器，窄屏用 `PhoneModeDeckSheet`。用 `CompactTouchLayoutAndGridTest` 核对短横屏滚动侧栏和平台切换。

### 触控设备的搜索、续看和设置

`ui/Panes.kt` 共用 TV 搜索结果、续看网格和设置分类。触控搜索通过 `ui/phone/PhoneSearchScreen.kt` 在宽屏左右分栏、窄屏上下排列，保留跨平台热搜和插件 AI 搜索。`PhoneLibraryScreen.kt` 在续看网格上方保留片库筛选、收藏、书架、影视源和离线下载。设置保留触屏方向和「更多设置」入口。用 `PhoneSearchAiTest`、`PhoneLibraryUiTest`、`PhoneRedesignUiTest` 和 `PhoneSettingsPickersTest` 核对。

`MainActivity.kt` 在触屏设备上把页面方向键和确认键交给 Compose，播放器继续接收快捷键。按方向键不再强制横屏或加入电视安全边距。用 `FocusStyleTest` 并在模拟器上交替输入方向键和触摸，检查侧栏位置及搜索输入光标。

TVBox 可一键添加内置 CineFlow 源。

主要文件有 `ui/Rail.kt`、`ui/Panes.kt`、`ui/ModeGroups.kt`、`ui/AppRoot.kt`、`ui/TvboxPanes.kt`、`ui/ModePickerTest.kt`、`ui/TvNavigationAndModalTest.kt`。

### 系统输入与本地构建

搜索和文本字段调用系统文本键盘。订阅与电脑地址使用 URI 键盘，配对码使用数字键盘，保留手机扫码输入。原 T9 输入面板移除，`ui/SearchInitials.kt` 保留首字母检索。

Gradle 按需编译 Go 核心，默认选择 SDK 最新 NDK，也可用 `ANDROID_NDK_HOME` 指定。单独运行 `:app:testDebugUnitTest` 不需编译原生库。Bash 打包和发布工作流仍使用各自预编译核心。

主要文件有 `ui/SystemInputField.kt`、`ui/CompanionManual.kt`、`tv/android/app/src/main/AndroidManifest.xml`、`tv/android/app/build.gradle.kts`、`tv/android/app/go-core.gradle.kts`、`scripts/build-tv-debug.ps1`、`scripts/build-android-tv.sh`。

## 部署、仓库文件与自动化

上游 `scripts/ops/`、`docs/DESIGN_INVARIANTS.md` 及配套议题分类和发布检查依赖原仓库流程，未同步。以下是基线中存在而本地未完整跟进的内容。合并时逐项判断是否适用。

- 未引入上游新增的 iOS / Mac Catalyst 客户端（`ios/`、`cmd/ioscore/`、`scripts/build-ios-core.sh`、`scripts/build-ios-icon.sh`）及 `internal/netproxy/proxy_*.go` 中的 `!ios` 平台拆分；发布范围以 Windows x64、macOS arm64 与 Android TV arm64-v8a 为准。
- 伴侣服务的 `docker-compose.yml` 从本地源码构建镜像，配套修改 `deploy/README.md` 和部署测试。未引入上游伴侣镜像发布工作流、`scripts/publish-companion-linux.sh`、`scripts/prune-r2.go` 及 TVBox 引擎发布脚本中的 R2 同步流程。
- `cmd/drama-preview/main.go` 明确嵌入 `clips/1.mp4` 和 `clips/2.mp4`，根目录 `.gitignore` 对这两个样片放行。
- README 和 `AGENTS.md` 维护本地构建、基线与合并规则。未保留上游 `README.en.md`、`guides/` 和部分频道图标。同步时 `mygo.json`、`CHANGELOG.md`、`PROGRESS.md` 以本地版本为准，不直接采用上游文件；`docs/index.html` 已重写为 JuStream 页面，`ROADMAP.md` 与上游有版本差异，发布范围以本仓库工作流为准。
- 未引入上游 `.github/workflows/anti-spam.yml`，`.github/ISSUE_TEMPLATE/bug.yml` 缺少上游的陌生脚本风险提示。
- `.github/workflows/pr-check.yml` 先检查监听和本地约定，再运行 Windows 测试、Android 单元与界面测试、调试包构建，并验证签名、ABI 和包内 Go 核心。

## 安全与验证工具

### 封面请求与直播延迟

`internal/core/image.go` 沿用上游地址校验、重定向检查和直连地址绑定，去掉海外代理分流及对应测试。用 `go test -short ./internal/core -run "Image|Cover"` 核对本地地址限制和 TVBox 局域网封面。直播延迟的 `Live.DelayBuffering` 单独放在 `internal/media/live_delay_desktop.go`，避免 Android 核心引用桌面播放器。用 `go test -short ./internal/media` 和 Android 调试包构建核对。

### 动态监听限制

Go 测试中的动态监听统一经 `internal/listener`，绑定前拒绝非回环地址和组播。静态检查覆盖间接调用的业务代码。不阻止客户端出站请求，也不更改防火墙。真实局域网测试需 `lanintegration` 构建标签。伴侣连通性测试还需明确设置自有设备的 `JUSTREAM_COMPANION_ADDR` 并在非短测试运行。

主要文件有 `internal/listener/listener.go`、`internal/listener/listener_test.go`、`internal/companion/lan_integration_test.go`、`scripts/test-safe.ps1`、`justream_policy_test.go`。

### 本地检查与同步回归

合并测试时保留以下环境差异。

- `internal/app/live_delay_test.go` 直接进入直播模式，不依赖上游频道序号。`hg_categories_test.go` 兼容红果已是默认模式的情况。Android 直播评论和 B 站详情测试先退出全屏，触控设置及下载测试按共享设置列表和触控菜单操作。

- `internal/app/settings_backup.go` 经本地无代理的伴侣接口恢复 WebDAV 账号。运行 `go test -short ./internal/app -run "NowPlaying|WebDAV"` 核对媒体控制和账号恢复。

- `internal/app/bili_515_517_test.go` 让弹幕与渲染使用同一测试时钟，并等到弹幕加载完成再断言位置。
- `internal/app/dm_hide_test.go` 在 `loadSettings` 后显式切到 `modeDouyin`（JuStream 默认频道为红果）。同样处理 `danmaku_mode_771_test.go`、`reveal_on_switch_765_test.go` 和 `dy_hot_753_test.go`，隐藏推荐后首个可见页为精选。`plugin_test.go` 检查懂片帝独立弹幕开关。`TvNavigationAndModalTest.kt` 通过焦点区分手动配对与 WebDAV 输入框。
- `internal/app/mode_search_test.go` 按本地频道分组快捷键映射测试 `Cmd+2`（B 站）与 `Cmd+4`（抖音）。
- `internal/app/dy_693_crop_test.go` 在缩放按钮点击后推进测试时钟清除底部居中 Toast，避免固定窄栏布局下遮挡「左」平移按钮。
- `internal/core/author_comments_test.go` 仅保留已启用模式的创作者主页与评论发表测试；`internal/core/mode_renren_test.go` 仅保留人人详情与评论回复测试；Android `ui/PhoneRedesignUiTest.kt` 断言代理设置项不显示，`ui/DouyinPicksUiTest.kt` 在打开设置分类后先等待 Compose 完成重组，再核对精选栏目目录的按需加载。
- `internal/app/live_hub_grid.go` 的 `liveTopBar` 不对左侧分组套用 `topLeftMax`，避免 Windows 窄窗英文界面下「Pop Out Window」与订阅栏开关按钮重叠。
- `internal/app/settings_backup_test.go` 和 `ui/AppUpdateTest.kt` 兼容 Windows 路径。`ui/AppUpdateRobolectricTest.kt` 在 Windows 主机上跳过 Android API 24 及以上无法处理宿主路径的 FileProvider 用例。
- `internal/app/companion_test.go` 的导出测试统一经 `useConfigHome(t)` 隔离 `HOME`、`AppData` 与 `XDG_CONFIG_HOME`；Windows 上只设 `HOME`/`XDG_CONFIG_HOME` 仍会读到真实的 `AppData` 配置，账号导出会误触发 WebView 读取。
- `internal/app/bili_dock_test.go` 按本地短标签点击「显示 下载」；`internal/app/dy_pick_tabs_test.go` 在两次 `loadSettings` 后显式切到 `modeDouyin`，避免默认首个可见频道为红果导致精选分类断言失败；`internal/app/skip_live_test.go` 用 `clickScrolled` 点击「跳过广告带货开关」，适应新增精选分类管理后变长的抖音设置页。
- `internal/core/mode_tvbox_local_test.go` 的配对电脑离线回退用例关闭 `enableTVBoxBuiltinDefaults`，避免本地默认 CineFlow 订阅掩盖无本机引擎场景。
- `internal/media/wininet_windows_test.go` 用 `InternetQueryOptionA` 读取代理并验证清除进程覆盖后恢复系统值，适配 Windows 11 26H2 的 WinINet 行为；对应实现在 `internal/media/wininet_windows.go` 恢复系统代理选项。

`scripts/test-safe.ps1` 先检查监听代码与 JuStream 约定，通过后执行 Go 短测试。`-CheckOnly` 只预检，`-Android` 继续离线运行 Android 测试并构建 ARM64 测试包。上游同步回归需确认品牌、更新仓库、发布目标、频道顺序及菜单行为。Android 核对红果 60% 预加载、连续切集和恢复。弹幕压力测试用 12 小时媒体时间检查保留条目数，真机内存需另行测量。

主要文件有 `scripts/test-safe.ps1`、`justream_policy_test.go`、`ui/HongguoPreloadTest.kt`、`player/DanmakuWindowTest.kt`。

### 懂片帝片源抽检工具

新增 `scripts/dongpian_source_audit.py`，用于离线抽样检测懂片帝各第三方直连源的 m3u8 可用性、SSL 状态、AES-128 加密、`#EXT-X-DISCONTINUITY` 插播断点，以及对正片时间点与断点切片进行抽帧拼图，辅助核验硬编码博彩水印、滚动跑马灯与切片插播广告。输出默认写入已被 `.gitignore` 忽略的 `build.noindex/dongpian-audit`。

核对方法：运行 `python -X utf8 scripts/dongpian_source_audit.py` 生成 `report.md`、`report.json` 与 `grid_*.png`。
