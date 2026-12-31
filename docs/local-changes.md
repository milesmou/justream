# JuStream 功能与架构记录

这里按模块记录当前产品行为、关键路径和核对方法。每次修改行为或撤销功能时，在同一次提交中更新对应条目，只保留仍生效的实现说明。

## 路径约定

下文 Kotlin 文件相对于 `tv/android/app/src/main/java/dev/margbug/mydouyin/tv/`，测试文件在对应的 `src/test/java/` 目录。应用 ID 与 Kotlin 包路径分别维护。

## 品牌、平台与发布

### 品牌与应用图标

产品中文名为「聚合视频」，英文品牌为 JuStream。Windows 可执行文件为 `JuStream.exe`。桌面、托盘、Android TV 图标和电视横幅使用 JuStream 资源，各内容频道可保留自己的频道图标。桌面界面固定使用简体中文，应用程序名、托盘提示和诊断反馈均使用 JuStream 品牌。用 `TestBrandLogoPerMode` 与 `TestJuStreamPolicy` 核对图标和品牌约定，并检查 `internal/app/applog.go` 与 `ui/DiagnosticsDialog.kt` 的反馈链接都指向 `milesmou/JuStream`。

主要文件有 `main.go`、`mygo.json`、`resources/icon.svg`、`resources/icon.png`、`internal/app/logo.go`、`internal/app/tray.png`、`docs/app-icon.png`、`tv/android/app/src/main/res/`。

### 发布目标与工作流

- 当前客户端范围是桌面端与 Android TV / 手机，不包含独立浏览器客户端；发布产物为 Windows、macOS 和 Android，不再维护独立伴侣或同步 Docker 镜像。

正式发布只构建 Windows x64 单文件、macOS arm64 和 Android TV arm64-v8a 单包。由 GitHub Actions 手动触发并发布至 GitHub Releases，每次正式发布后自动清理旧的 Release 与对应标签，只保留最新 5 个版本。TV 本地构建可调用 Go 核心构建逻辑，PowerShell 脚本提供测试、离线和可选安装流程。Windows 跳过安装器，不另发 ZIP。macOS 在 Ubuntu 上交叉编译，跳过 DMG，并用 `rcodesign` 做临时签名。CI 用 `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build ./...` 校验 macOS 交叉编译，平台专属帧计数通过可选接口读取。

主要文件有 `.github/workflows/release.yml`、`mygo.json`、`scripts/build-release.sh`、`scripts/build-windows.ps1`、`scripts/build-tv-debug.ps1`、`scripts/build-android-tv.sh`、`scripts/build-android-tv-core.sh`、`tv/android/app/build.gradle.kts`、`tv/android/app/go-core.gradle.kts`。

- 使用 JuStream 统一版本和更新源。核对 `internal/core/update.go`、`internal/netproxy/mirror.go` 和 Android Gradle 版本仍对应本仓库发布。桌面设置的 GitHub 主页指向本仓库，用 `internal/app/settings_github_test.go` 核对。

### 应用更新

Windows 与 Android TV 从 `milesmou/JuStream` Releases 检查并下载更新，依次尝试 `gh-proxy.com`、`ghproxy.net` 与 GitHub 直连。每条线路等待响应头最多 3 秒。保留 `mygo.json` 的本地更新公钥、`justream` 文件名前缀和独立版本号。电视设置仅显示版本号。Android 包名 `com.tv.justream`，版本名从 `0.1.0` 起。正式工作流以 `100000 + github.run_number` 递增 `versionCode`，本地构建可通过 `-PversionCode=<数字>` 指定。`tv/android/.gitignore` 排除本地签名文件和版本计数文件，`tv/android/gradle.properties` 启用配置缓存（`go-core.gradle.kts` 使用 `ProcessBuilder` 校验 ELF 以保持配置缓存兼容）。Android 更新页在下载前重新检查失败时沿用上次已发现的版本继续下载，并把检查失败写入核心日志。已提交的安装会话 8 秒内没有任何状态时放弃该会话并回退 `ACTION_VIEW`；每次安装前先清理遗留会话，已放弃会话迟到的 `ABORTED` 不作为用户取消。Android 10+ 在应用处于后台时不直接拉起系统安装确认，而是等 `MainActivity.onStart` 回到前台后打开一次；Android 14+ / HyperOS 2 在前台时经由存活的 `Activity` 发起安装确认与权限页，`AndroidManifest.xml` 声明 APK 安装器 `<queries>`，`ACTION_VIEW` 回退在 Android 10+（分区存储环境）优先将 APK 暂存至 `externalCacheDir/update/`（由 `update_paths.xml` 暴露 `ext_update`，Android 9 及以下保持私有 `cacheDir` 避免外置缓存被同机应用篡改）、附加 `ClipData` 并向匹配安装器包显式授予读取权限，且未弹出系统确认即返回 `STATUS_FAILURE_INVALID` / `STATUS_FAILURE_ABORTED` 等拒绝状态时自动回退 `ACTION_VIEW`；Android 8 之前读取全局 `INSTALL_NON_MARKET_APPS`，关闭时先引导到安全设置中的未知来源开关，同时仍保留直接尝试安装。`ApkInstallReceiver` 的确认页与 `ACTION_VIEW` 回退共用这套延迟与前台宿主逻辑。安装失败时在更新卡片、logcat 与诊断信息中保留被拒 APK 文件名、`STATUS` 与系统原因（`ACTION_VIEW` 回退也失败时不掩盖会话拒绝原因），`core/RunningAbi.kt` 仅在确定为 64 位进程时选择 64 位包。核对 `RunningAbiTest`、`UpdatePaneRobolectricTest`、`AppUpdateTest`、`AppUpdateRobolectricTest`、`AppUpdateHyperOs1260Test` 与 `internal/core/update.go`。

主要文件有 `internal/app/update.go`、`internal/core/update.go`、`internal/netproxy/github_release.go`、`internal/netproxy/mirror.go`、`tv/android/app/build.gradle.kts`、`ui/AppUpdate.kt`、`.github/workflows/release.yml`。

### 官方依赖与外部基础设施隔离

- `go.mod` 使用官方仓库 `github.com/beilunyang/openhongguo`（`v0.4.1`）与 `github.com/egoist/mygo`（`v0.11.1`）。`internal/hg/hgsign` 的来源注释指向官方仓库。
- 运行时不会隐式访问旧项目基础设施：红果 `DefaultPlaybackConfigURL` 置空并使用内置配置，可通过 `JUSTREAM_HG_PLAYBACK_CONFIG_URL` 与 `JUSTREAM_HG_PLAYBACK_CONFIG_PUBLIC_KEY` 启用自建签名配置；TVBox T3 爬虫引擎与站点插件市场、通用 JS 运行时均已移除，不再访问任何插件索引、引擎清单或外部远程解析源；镜像与更新只走本项目 GitHub Releases。
- 正式发布由 `.github/workflows/release.yml` 直接发布至 `milesmou/JuStream` GitHub Releases；已删除不再使用的上游 R2/Pages/引擎发布与诊断脚本（`scripts/publish-*.sh`、`scripts/build-tvbox-engine.sh`、`scripts/tvbox-engine-unidbg.sh`、`scripts/test-tvbox-engine-unidbg.sh`、`scripts/check-hg-playback.sh`）以及 `cmd/hevcdiag`、`cmd/hgdiag`、`cmd/linesearch`。
- `docs/index.html` 重写为 JuStream 页面，只链接 `milesmou/JuStream` 与 Releases，保留明暗主题；旧 MyDouyin 截图、YouTube/TikTok 图标、旧 `sitemap.xml` 与硬编码 Pages 域名已删除，`docs/robots.txt` 不再声明旧站点。
- 内置源远程覆盖使用 `JUSTREAM_CINEFLOW_SITES_URL`，JSON 最多 64 个源、64 KiB，成功后原子写入配置目录的 `builtin-cineflow.json`；拉取或校验失败时回退缓存，再回退嵌入列表。未设置环境变量时不发起远程请求。核对 `internal/tvbox/builtin_override.go` 与 `TestBuiltinCineFlowRemoteOverrideCachesAndFallsBack`。
- 核对方法：`rg -n -i 'margbug01|imclawd|mydouyin\.pages|r2\.dev|workers\.dev' internal cmd scripts .github` 应无命中；对打包脚本运行 `bash -n` 与 `bash scripts/test-build-release.sh`；运行 `go test -short . ./internal/...`，并构建 Android 调试包确认设置页没有插件市场或在线安装入口。

### 上游选择性同步

最近一次选择性吸收（2026-12-26）比较 `margbug01/MyDouyin` 的 `c1f0c718` 至 `188f77b6a5d63576bb593d9987473c4340b8876e`（覆盖 `v0.3.40` / `mobile-v0.4.19` 及同期提交），保持官方 `mygo v0.11.1` / `openhongguo v0.4.1` 依赖与本地界面设计，选择性适配以下改动。

- 媒体与播放层（`internal/media`）。合入 Windows 分离音轨 1× 同步与音频格式切换（`split_sync.go`、`split_windows.go`）、MKV PCM 转 FLAC fMP4 与 FLV HE-AAC（`mkv_pcm_flac.go`、`flv_fmp4.go`）、AAC 响度参考剥离（`aac_level.go`）、系统关闭动画时静音起播画质（`mf_windows.go`）、Source Reader NV12（`source_reader_windows.go`）、分片 MP4 预读/定位/内存流接口（`mp4_split.go`、`mp4_split_stream_windows.go`）、代理 206 等待与大范围/MP4 索引复用（`proxy.go`）、无 HEVC 标记（`client_hevc.go`）、B 站 DASH 重寻址（`dash_readdress.go`）、Xtream 纯 Go 直播 TS 复制（`ts_live.go`，不再要求 FFmpeg），以及适配官方 `mygo v0.11.1` 的 `Live.DrainUnseen()`。
- 数据源与核心（`internal/bili`、`internal/hg`、`internal/dongpian`、`internal/live/huya`、`internal/tvbox`、`internal/core`）。合入 B 站 Android 9.25.0 App 信息流、红果 `FinishedEpisodes`/`SeriesDone`/`Rewatching`/`KeepFinished` 回看状态保留与未追剧单季展示、懂片帝 `HomeFeed` `mode=page` 分页修正、虎牙登录/弹幕稳健性、TVBox 搜索占位过滤、MyTV 片头片尾跳过规则，以及本地优先的两阶段历史拉取（`remote=false` 先返回本地记录，随后合并远端历史）。
- 桌面端（`internal/app`、`main.go`、`exit_*.go`）。合入窗口拖拽最小尺寸保护、系统全屏状态同步（保留本地 `fullScreenMaximized` 最大化行为）、弹幕主题字体与等宽数字特性、红果首帧出图前保留封面（`PictureReady()`）、旧 Intel/AMD Vega 单解码引擎回退与「单解码引擎」设置、基于 `streamPictureCount` 的冻结帧检测（`frozen_picture.go`）、人人本地记录、聚合直播 `DrainUnseen` 以及 `nowplaying.go` 静默上报。
- Android TV 与触屏（`tv/android`）。合入 HiSilicon 切集重建解码器（`HisiliconVideoRenderer.kt`）、旧 MStar 电视全模式 `SurfaceView`（`MstarHevcRenderer.kt`、`TvVideoSurface.kt`）、无 HEVC 解码器检测与直播缓冲卡死软解回退、硬解中途崩溃自动软解与连跳 3 条上限、单标题画质降档与 4K→2K 阶梯、TV 长播放器 MKV 内嵌 SRT/ASS/PGS 字幕、电视拒绝音频焦点与连播夺焦点重试（`TvAudioFocus.kt`）、铺满裁剪仅裁竖屏、横屏弹幕区域与统一字号、手机端「红果隐藏进度条」、作者页翻页错误提示与关注保页、MyTV 剧集片头片尾跳过，以及更新失败 APK/STATUS 诊断和 `RunningAbi.kt` 64 位进程校验。
- 跳过与后续本地精简：跳过海外代理直播平台（Kick/SOOP）、iOS、Linux 桌面端、退役平台（抖音、TikTok、YouTube、番茄、喜马拉雅、小红书、知乎）、插件与阅读器、分屏/投屏/通用代理、桌面英文界面、顶栏「已看完 N 部共 M 集」汇总文案、液态玻璃/浅色外观/独立设置子页/TV 直播弹幕侧栏/TV 画面比例抽屉、`margbug01/mygo` 私有替换，以及上游品牌与发布更新配置；此外，本地已整体精简 Android TV 手机网页遥控器、全端离线下载、B 站进阶扩展（空降助手/推荐流屏蔽/CDN 测速优选/听视频听直播）、MyTV 进阶能力（Movy 4K/TMDB、T3 爬虫引擎、网盘扫码）、桌面独立弹出窗口与办公摸鱼功能、聚合直播多画面网格与醒目留言（SC），完整保留 Android 手机/平板触控整套 UI。

- 既有数据源、红果与桌面修复（此前至 `c1f0c718`）仍全部有效：虎牙桌面扫码与弹幕（`internal/app/live_hub_auth.go`、`internal/live/huya/`）、斗鱼 `Set-Cookie` 续期与 24 小时保活（`internal/live/douyu/`）、B 站分段弹幕 WBI/XML 回退与动态封面兜底（`internal/bili/`、`internal/core/mode_bili.go`）、红果 `Unfollowed` 取消追剧持久化与云端合并补全（`internal/hg/`、`internal/app/hg_sync.go`）、桌面已缓存封面不再重复淡入（`internal/app/images.go`），以及本地 Windows 长 MP4 索引预读与代理断点续传（`internal/media/proxy.go`）。

同步时先比较最近一次参考提交与目标任务标签或提交，仅吸收符合 JuStream 平台取舍的数据源新增、更新和修复，以及经核实影响现有功能的必要缺陷修复和优化。跳过插件运行时与插件市场、微信读书、小红书、番茄、喜马拉雅、YouTube、TikTok、SABR、Twitch/Kick/SOOP 海外代理直播、iOS 与 Web 客户端、NAS 转码、无关重构和未按本地设计吸收的 UI 改版；已退役的抖音能力同样跳过。保留 JuStream 品牌、版本号、发布与更新配置，只带入所需依赖、翻译与测试。每次同步在同一次提交中更新 `README.md` 的「上游参考与选择性同步」和本节，记录参考标签或提交、日期、当前仍生效的合入内容、跳过范围，并运行受影响平台的构建与测试。核对方法：`go test -short . -run TestJuStreamPolicy`。

## 内容模式与桌面交互

### 移除多端同步与高级扩展精简

局域网客厅伴侣（`cmd/mydouyin-companion`、`internal/companion`、`internal/companiond`、桌面伴侣服务端/客户端及 Android 伴侣配对/扫码 UI）、WebDAV 云同步（`internal/davsync`、桌面 WebDAV 云备份、Android `WebDavSync`）以及独立多端同步服务均已整体移除。桌面端设置同步移除已清空的「网络与互联」页签，旧设置文件中的退役字段由 `retiredSettingsJSONKeys` 与 `internal/settingscompat` 在下次保存时自动清理；Android 端同步移除仅用于伴侣扫码的 CameraX 依赖和 `CAMERA`/`CHANGE_WIFI_MULTICAST_STATE` 权限。

同时完成以下二类扩展功能的整体精简（保留 Android 手机/平板触控整套 UI，即 `ui/phone/`、`TabletSidebarShell.kt`、`TouchPlayback.kt`、`PhoneFeedPlayerPool.kt`）：
- **Android TV 手机网页遥控器**：删除 `internal/core/remote.go`、`remote.html`、`diagnostics.go`、`diagnostics.html`、`bridge.go`、`internal/netproxy/lan.go`、`core/NativeReverseBridge.kt` 及 `PhoneRemoteTest.kt`，移除 TV 遥控器二维码/Web 助手入口与 `/api/v1/remote` 路由。
- **B 站进阶扩展**：删除空降助手（`internal/bili/sponsorblock*.go`、`internal/app/bili_sponsor*.go`、`player/SponsorBlock.kt`、`internal/core/mode_bili_sponsor_1140_test.go`）、推荐流屏蔽管理（`internal/app/bili_filter.go`）与 CDN 测速优选缓存（`internal/app/bili_cdn_cache*.go`、`bili_cdn_settings.go`）。
- **MyTV 进阶能力**：删除 Movy 4K / TMDB（`internal/tvbox/movy*.go`、`mvm1.go`）、T3 爬虫引擎（桌面 JVM `internal/tvbox/companion*.go`、`android_spider*.go` 与 Android `:tvbox_dex` `LocalSpider.kt`、`SpiderService.kt`、`SpiderProxy.kt`、`SpiderJar.kt`、`com/github/catvod/*`）与网盘扫码登录（`internal/tvbox/quark_auth.go`、`internal/app/tv_quark.go`）。
- **全端离线下载**：删除桌面与 Android 核心视频离线下载（`internal/app/downloads*.go`、`dy_download*.go`、`hg_download*.go`、`bili_download*.go`、`internal/core/downloads*.go`、`internal/media/dash_download*.go`、`ui/phone/DownloadsStore.kt`、`PhoneDownloadsTab.kt`）；保留「下载封面」功能（`internal/app/cover_download.go`）。
- **桌面端附加窗口与办公摸鱼功能**：删除 B 站/直播/通用独立弹出窗口（`internal/app/bili_window*.go`、`live_window*.go`、`player_window*.go`）、隐身模式与老板键（`internal/app/stealth*.go`）、便携模式与数据迁移（`internal/app/portable*.go`）、CLI 命令行遥控（`internal/app/cli*.go`）及 B 站听视频/听直播独立音频模式（`internal/app/bili_listen*.go`、`audio_source.go`、`internal/bili/live_audio*.go`、`internal/media/music_*.go`）；保留主窗口单实例激活、小窗 PiP、系统托盘最小化与全局播放/暂停快捷键。
- **聚合直播多画面网格与醒目留言（SC）**：删除 `MultiLivePlayerPool.kt`、`MultiLivePoolTest.kt`、`internal/app/live_superchat*.go`、`internal/live/superchat*.go`、`internal/live/huya/superchat*.go` 及桌面 1x2/2x1/1+2/2x2 多画面分屏、独听、网格拖拽与 Android 多路直播切换；保留单画面聚合直播、画质/线路/延迟调节、弹幕与互动聊天室。
- **Android 手机端社区减重与作者页统一（Phase 1）**：删除动态图文弹窗与全屏图片画廊（`DynamicPostDialog.kt`、`PhoneDynamicPostSheet.kt`、`PhoneImageGallery.kt`、`BiliDynamicPostUiTest.kt`、`PhoneImageGalleryTest.kt` 及 `internal/core` 中的 `Detail.PostBody` / 非视频动态映射）；手机端评论区精简为轻量只读热评视图（`CommentsController.kt`、`PhoneComments.kt` 去除评论发表、点赞、表情包面板与多级回复展开，同时移除 `internal/core` 中不再使用的 `POST /comments`、`POST /comments/like`、`GET /emotes`）；TV、平板与手机端作者主页统一合并至单一自适应 `CreatorScreen.kt`（删除独立 `PhoneCreatorScreen.kt`）。
- **Android 领域状态分层与共享播放控制层（Phase 2）**：将单体 `ui/AppViewModel.kt` 拆分为纯状态/辅助模型 `ui/AppUiModels.kt` 与 5 个独立领域 Store（`state/BrowseStore.kt`、`state/AccountAndSourceStore.kt`、`state/LibraryStore.kt`、`state/DetailAndCreatorStore.kt`、`state/UpdateStore.kt`），`AppViewModel` 保留核心生命周期、遥控状态机与播放协调作为薄门面；同步抽取 TV 与触屏播放器共享的 `player/PlayerActions.kt` 命令接口与 `player/PlayerHudModel.kt` 只读 HUD 视图模型，并由 `state/DomainStoresTest.kt` 提供独立 JVM 单元测试。
- **Android 设计系统与三档 UI 统一（Phase 3）**：将分散在 `ui/theme/TvIcons.kt`（原 307 行）、`ui/theme/Glyph.kt`（原内联 `GlyphPaths`）与 `ui/designsystem/PhoneIcons.kt` 的三套矢量图标收敛为单一 `AppIcons` 目录（保留 `TvIcons`/`PhoneIcons`/`Glyph` 轻量门面与 `OldTvGlyphsTest` 校验）；精简 `ui/designsystem/MyDouyinTokens.kt` 移除残留浅色分支与冗余 `CinemaColors`/`detailMoodCanvasFor`，统一固定深色 Token（`BlackHoleDarkTokens` / `JuColors`）；修正 `PhoneModeDeckSheet.kt` 过期「6 组内置频道」文案并与 `AppRoot.kt` 共享 `canonicalModeOrder()` / `modeStatusText()`；统一 TV/手机的二维码登录状态投影（`qrLoginPresentation`）、MyTV 订阅源校验与 CineFlow 快捷入口（`TvboxPanes.kt` / `PhoneSourcesSheet.kt` 同步支持可选 User-Agent）及详情页死分支清理，并补充 `ui/UnifiedDesignAndUiTest.kt` 单元测试。

各平台官方账号登录与自身云端记录（红果、B 站、人人）、桌面本地设置文件导出/导入（`internal/app/settings_backup.go`）、MyTV 原生 CMS/JSON 订阅与 CineFlow/懂片帝内置源、全端弹幕与片源/内嵌字幕均继续保留。

核对方法：运行 `go test -short . ./internal/...` 与 Android 的 `ContractJsonTest`、`CoreClientTest`、`PhoneRedesignUiTest`、`TvNavigationAndModalTest`，确认桌面设置与 Android 设置/片源页均无伴侣、WebDAV、多端同步、离线下载、T3 引擎、空降助手或手机遥控器入口。

### 内容模式和代理取舍

2026-12-18 起，桌面、Android 手机、平板、TV 和伴侣服务移除番茄小说与喜马拉雅，旧书架、订阅和登录文件保留在原位置，不再参与同步。桌面、Android 手机、平板、TV、共享核心、直播入口和伴侣服务现已同时移除抖音模块及其专属数据、消息、互动、直播和登录功能。旧频道无法打开，旧抖音历史只作为升级数据保留，不再进入同步、聚合搜索、续看或平台选择。

桌面通过 `internal/settingscompat` 过滤已退役的频道、抖音设置与快捷键、旧阅读器、朗读服务（含密钥）和章节服务。读取旧设置或恢复备份时即过滤，下次保存时从设置文件移除，保留无关扩展字段。Android 核心读取旧设置时同样清理退役频道，恢复后的默认频道不会落在已移除平台。运行 `go test -short ./internal/app ./internal/core ./internal/settingscompat -run "TestRetired|TestClean"` 核对旧文件导出和备份恢复。

JuStream 固定保留 5 个频道：红果、B 站、人人、MyTV/TVBox 与聚合直播。桌面端、共享核心与 Android 继续移除动态频道，不提供站点插件市场、插件安装或卸载、远程插件图标、AI 找片或插件管理入口。旧配置与旧事件中的已下线频道只做升级兼容解析，打开时拒绝并回退到首个可见频道。`internal/plugin/`、`internal/app/plugin_*.go`、`internal/core/mode_plugin.go`、`internal/core/plugin_market.go`、`internal/tvbox/plugin_site.go` 以及 Android 的插件市场与 AI 搜索页面均已删除。通用 JS 运行时已随 `moejs`、`moego` 依赖一并移除，`go.mod`、`go.sum` 与 `NOTICE` 不再包含相关条目。

Windows、Android 手机、平板与 TV 固定保留上述 5 个频道；懂片帝不再作为独立频道，改为 MyTV 原生 Go 内置站点。默认打开首个频道（红果），Android 冷启动使用已配置的默认频道，已下线或未注册的频道回退至首个可见频道。用 `StartupModeTest` 和 `PlaybackNavigationTest` 核对。桌面、Android TV、手机端设置（`ui/Panes.kt`）及底层网络层移除通用代理配置、系统代理读取和代理回退，网络请求直连。TV 与手机端均不接入 `proxyUrl`、`tvboxUseProxy`、`saveProxyUrl`、`ModeInfo.needsProxy`，也不展示已退役平台的画质或布局设置。保留 GitHub Releases 更新镜像与本地媒体流转发。

- 频道入口见 `internal/app/mode.go`、`internal/core/mode.go`、`ui/AppRoot.kt` 和 `core/Models.kt`。
- 直连设置与连接池见 `internal/netproxy/proxy.go`（`SharedTransport` / `SharedClient` 供 B 站、聚合直播认证与客户端、Windows Source Reader 回退及媒体短请求复用直连连接池，核对 `internal/netproxy/proxy_test.go`）、`internal/netproxy/direct.go`（支持非可重放请求体直连尝试、singleflight 合并的 30 秒 fake-IP 探测缓存、15 秒物理网卡缓存、`IsVirtualInterface` 统一过滤与有界 DoH 缓存，跳过回环/IPv6 字面量并避免同次请求重复旁路，排除 Windows 常见 `vEthernet`/`VMware`/`VirtualBox`/`ZeroTier` 虚拟网卡，并允许 `internal/tvbox/client.go` 为 fake-IP 旁路同步挂载带 90 天过期宽限上限的 `tolerantDialTLSWith`）、`internal/atomicfile`（统一原子的临时文件落盘与替换）、`internal/app/settings.go`、`internal/core/settings.go`。`internal/live/types.go` 与 `internal/live/input.go` 已移除已退役的 Twitch 平台识别与命令解析。

海外网页代理随平台一起跳过。2026-12-17 已彻底移除 YouTube、TikTok 与 SABR 链路：`internal/yt`、`internal/tiktok`、`internal/media/sabr*.go` 及 Android 对应页面、图标均已删除；历史配置键（如 `tiktokRegion`）只在保存时清理，旧链接在打开时直接拒绝，YouTube/TikTok 仅作为退役来源出现在兼容校验中。搜索、快捷键、配置备份和伴侣管理页都不再提供这些入口。

### 退役抖音模块与兼容边界

桌面端、Android 手机和平板、TV 与共享核心不再提供抖音频道。桌面端的抖音推荐、账号、私信、通知、评论发布、扫码或验证网页、签名、过滤器与专属直播页面均已删除；共享核心不再注册抖音适配器。Android 不再显示抖音模式入口、精选分类、账号、私信、验证、登录或专属直播功能，旧事件中的抖音 ID 仍可被模型解析，但不能成为可选频道。`internal/dy/`、`internal/sign/`、`internal/core/mode_douyin.go` 与对应测试已删除，不得为兼容旧功能恢复这些包。

红果与 B 站的播放、历史、弹幕等共用能力继续保留；B 站搜索的 `v_voucher` 风控、首页刷新游标和翻页去重继续保留。

以下名称和路径属于升级兼容接口，移除抖音功能时刻意保留：配置根目录 `Douyin/`，`MYDOUYIN_*` 环境变量，Go module 路径 `douyin/internal/...`，Android 源码包及 JVM 命名空间 `dev.margbug.mydouyin.tv`，原生库 `libmydouyin_core.so` 与既有媒体路径。Android application ID 仍以 `com.tv.justream` 发布，兼容命名不表示恢复抖音频道或品牌文案。

读取旧数据时，`internal/settingscompat` 删除退役频道与设置，`internal/hub` 保留旧日志文件但不把退役来源送入续看或搜索。旧文件不会为了清理而强制删除，只有被正常设置保存或历史重写等流程写出后才更新。移动平台入口见 `internal/app/mode.go`、`internal/core/mode.go`、`ui/AppViewModel.kt` 与 `core/Models.kt`。

核对方法：运行 `go test -short ./internal/app ./internal/core ./internal/settingscompat ./internal/hub -run "TestRetired|TestClean|TestSourcesAreFixed|TestHubRejectsRemovedPlatformItem"`，并运行 Android 的 `ContractJsonTest.retiredSourcesCannotBeSelected`。检查各平台频道选择器只剩 5 个频道，旧抖音历史不会出现在续看或搜索，旧设置经保存后不再含抖音字段。

### 人人画质与 B 站列表修复

人人片源返回的画质若当前账号未登录或没有 VIP 权限，画质选项会明确标记「登录/VIP」；用户仍选择该档时，`internal/core/mode_renren.go` 返回对应的登录或会员错误，不会静默改用 SD 播放。用 `TestRenrenQualityNeedsLoginOrVIP` 核对不可播放档位的标记与拒绝路径，可播放档位保持原顺序。

B 站合集正在播放时，合集与普通分 P 是两个独立选择入口。Android 手机长播放器的选集页在合集激活时读取非合集 route 的分 P 列表，并按当前条目的 `ref` 定位分 P；点击分 P 走 `playRouteEpisode`，不会把合集选集索引误当成视频分 P。核心回归由 `internal/core/mode_bili_1128_test.go` 核对，手机入口由 `BiliCollectionSplitTest.activeCollectionStillUsesTheInactivePartsRouteForThePhonePicker` 核对。Android 端同时恢复 B 站视频简介可选中复制（`BiliDescription811Test`）以及 B 站首页刷新保留卡片与重置（`BiliPhoneGroup24Test`、`PhoneBrowseUiTest`）；B 站动态流仅返回可播放视频条目（`internal/core/mode_bili_dynamic_test.go`），手机评论区为只读热评视图（`PhoneCommentsTest`）。桌面端 B 站折叠长评支持拖拽划选（`internal/app/bili_comments.go`、`bili_test.go`）。

### Windows 媒体回环代理绕过

`internal/media/wininet_windows.go` 在系统开启手动代理时为进程内 WinINet 补齐 `localhost;127.*;[::1];<local>` 回环绕过，不写系统代理注册表，也不在设置页恢复通用代理入口。Windows 11 26H2 上 `INTERNET_OPTION_REFRESH` 不能清除进程级代理覆盖，因此清除覆盖时读取系统 `INTERNET_PER_CONN_OPTION_LIST` 并通过当前非空会话写回；`SyncLoopbackProxy` 将系统代理快照纳入变更判断，使运行期切换代理后能重新同步。`internal/media/wininet_windows_test.go` 使用 `InternetQueryOptionA` 读取 `INTERNET_OPTION_PROXY` 结果，兼容该构建上 `InternetQueryOptionW` 返回 ANSI 字符串的行为。运行 `go test -short ./internal/media -run 'TestWinINet|TestLoopbackProxy'` 核对。

### 窗口边界、小窗与 TVBox 订阅安全

桌面主窗口只把普通状态下的尺寸记作普通窗口大小，最大化、全屏和网页全屏不会覆盖或恢复它；离开网页全屏或全屏时超屏的旧窗口边界会按当前显示器修正，Windows 启动前会修复被保存成普通边界的最大化窗口。小窗切换用代次计数防止在创建回调中重入后遗留第二个不可见黑窗口。

TVBox 订阅只在 HTTPS 下加载并拒绝重定向到非 HTTPS，错误返回前脱敏。

主要文件有 `internal/app/window_bounds.go`、`internal/app/app.go`、`internal/app/settings.go`、`internal/tvbox/decoder.go`。核对 `TestWindowSize1007*`、`TestPipToggleLeavesOneWindow977`、`TestPipReopenBeforeClosedReport977`、`TestPipClosedWhileOpening977`、`TestSubscriptionNeverDowngradesHTTPS` 和 `TestSubscriptionErrorMessage`。

### Windows 导航栏与频道切换

左侧导航嵌入页面并固定为窄栏，图标下显示菜单名称。B 站侧栏的显隐、排序与恢复默认使用 `BiliDockOrder` / `HiddenBiliDock`。红果移除「引力场」入口并默认进入发现页。视频网格滚动后，回顶按钮固定在侧栏底部并为菜单留出空间。首页、搜索页和播放页均不启用左缘频道浮窗。核对 `internal/app/mode.go` 和 `internal/app/ui.go`，鼠标停在左缘不会弹出跨频道菜单。左上角模式菜单为每频道一张卡片、每行三张，不合并分组。窗口标题、主页模式菜单和频道设置统一使用频道短名，顺序为红果、B站、人人、TV、聚合直播（懂片帝作为 MyTV 内置站点，不再单独占频道）。

主要文件有 `internal/app/ui.go`、`internal/app/mode.go`、`internal/app/dock_layout.go`、`internal/app/hub_ui.go`、`internal/app/hub_providers.go` 和 `internal/app/mode_test.go`。

### 桌面设置与固定简体中文

桌面设置左侧的「频道与账号」统一更名为「平台与账号」。该页不再渲染「频道顺序与显示」、频道上下移、显示开关或恢复默认入口；旧配置与内部导航所需的顺序、显隐存储继续兼容，但桌面没有修改入口。启动与快捷切换设置、平台账号和独立搜索历史仍保留。相关路径为 `internal/app/settings.go` 与 `internal/app/mode.go`。

桌面界面固定使用简体中文。`internal/app/i18n.go` 将 MyGo 内置控件、菜单与对话框锁定为 `zh-Hans`，`tl` 保持为显示文本边界并原样返回中文；英文翻译表、语言切换状态和设置项均已删除，外观与窗口页不再显示「界面语言 · Language」。旧 `settings.json` 含 `lang: "en"` 以及已清理的无效旧键（`keepOverlay`、`revealOnSwitch`、`keepIdleCaption`、`liveQuality`、`hgOrbitSource`）时均在下次保存时移除。桌面端 `internal/app/settings.go` 使用零分配 `settingsMatchSaved` 快路径跳过无变更落盘，`ui.go` / `mode.go` / `sysinfo_windows.go` 缓存字体解析、可见模式分组与 Windows GPU 注册表查询，`logo.go` 改为直接嵌入预渲染 `live_logo.png`，`changelog_ui.go` 按需延迟解析更新日志，五大播放器共用 `internal/app/player_common.go`（含进度条、倍速菜单与带滚轮调节的音量按钮，人人与 MyTV 同步支持音量滚轮）。用 `TestSettingsFixedChineseAndPlatformAccounts`、`TestTextInputContextMenuLocalization` 和 `internal/app/player_common_test.go` 核对。

### 桌面播放布局与选季

桌面点播短按左右方向键跳转 10 秒。按住 300 毫秒后显示目标时间和进度，每 200 毫秒更新一次，步长与电视端一致，按 10、30、60 秒逐级加速。松开才执行一次跳转，切换播放对象后取消预览。主窗口与小窗共用 `internal/app/arrow_seek.go`，A/D 等单次前进、后退快捷键同样每次 10 秒。默认长按 D 仍为临时倍速。Windows 上按住音量或倍速快捷键会持续步进，临时倍速上限为 3×；分片 MP4 仅在 `moov` 于 32 MiB 内可读时启用拆分优化。用 `TestArrowSeekTiers`、`TestArrowSeekRelease`、`TestArrowSeekCancelledOnPlayerChange`、`TestShortcutRepeat1042HeldVolumeAndSpeed`、`TestSpeed1043FastestPerPlatform` 和 `TestMP4SplitSkipsMoovTheLinkCannotBringInTime` 核对。

全屏和网页全屏时，进度条与右上角本地时间随操作显示，正常播放静置 2.5 秒后淡出，底部不留迷你进度条。窗口播放仍保留迷你进度条。全屏短视频自动连播不唤起控件，即使勾选了「切换视频时显示文案」。核对 `internal/app/shortcuts.go`、`internal/app/seek_preview.go`、`internal/app/app.go` 和各播放器顶部控件，运行 `TestFullscreenControlsFollowSeek`、`TestBiliMiniProgressWhenControlsHide` 和 `TestImmersiveVideoSwitchKeepsHUDHidden`。

按住前进或倍速时主窗口失去焦点，会立即清除仍处于按下状态的播放器按键，避免切到其他应用后倍速继续生效；主窗和托盘共用 `clearHeldPlayerKey`。用 `TestShortcut1090BlurClearsHeldForward` 核对失焦后倍速恢复且再次按键仍可临时加速。

macOS 分段 MP4 不再使用 `MTAudioProcessingTap` 做音量均衡，避免按住倍速或切换播放速率时卡住画面。服务未给出响度时，`internal/media/mp4_loudness_darwin.go` 异步读取快速启动 MP4 的前段 AAC，测量响度后只在播放器音量上应用增益；读取或解码失败保持原音量。核对 `internal/media/live_darwin.go` 与 `internal/media/warm_darwin.go`，在 macOS 运行 `TestMeasureMP4Loudness`、`TestLoudnessSplitMP4LevelsWithoutTap` 和 `TestLiveSplitMP4LevelledRateChangesKeepPictures`，并用 `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build ./internal/media` 做交叉编译回归。

红果登录后，`internal/hg/playback_fallback.go` 仅向官方固定域名的内置播放路径附加当前会话，禁止携带凭据跟随重定向。自定义路径、其他域名和退出登录后的请求不带账号凭据。相邻集批量签名解析、线路恢复与匿名设备冷却重试继续遵守该边界。`internal/hg/errors.go` 将网关空响应提示为可重试的网络错误，保留日志编号和手动重置入口。运行 `go test -short ./internal/hg -run "PlaybackAccountSession|PlaybackGatewayError"` 核对。

红果、B站、人人、TVBox 播放页隐藏左侧栏目且保持画面居中，返回列表恢复侧栏。红果选季每组最多 10 季，季按钮与集按钮一致。播放页选集抽屉采用固定格宽（`56×36`）、固定间距（`8px`）与固定左右边距（`13px`），5 列恰好填满 `340px` 抽屉（含 `2px` 边框），左右边距完全对称，分隔横线撑满内容区宽度。红果播放页和详情页的已看集与未看集样式一致，保留当前播放高亮和续播记录。核对 `internal/app/hg_player.go` 和 `internal/app/hg_ui.go`，用 `TestHGPlayerSeasonPreview` 与 `TestHGEpisodeDrawerMarksPlayedThrough` 确认不显示已看标记但保留底层已看与续播记录。

主要文件有 `internal/app/ui.go`、`internal/app/bili_ui.go`、`internal/app/hg_player.go`、`internal/app/hg_ui.go`、`internal/app/tv_ui.go`、`internal/app/bili_watch_layout_test.go`、`internal/app/hg_player_test.go`。

### 桌面系统媒体卡片与红果音量均衡

`internal/app/nowplaying.go` 通过 MyGo NowPlaying 向 Windows SMTC、macOS 正在播放和 Linux MPRIS 同步主播放器的标题、作者、封面、状态、倍速、时长和进度。封面复用 `images.go` 的播放器图片缓存，异步缩放时先显示文字，过期回调不覆盖新卡片。点播支持进度跳转，直播不提供拖动。播放、暂停、停止、上一项和下一项按当前播放对象生效，B 站支持分 P、番剧、播放列表和合集。最小化或缩到托盘时由 `app.go` 的后台跟播逻辑刷新已注册会话。核对 `TestNowPlayingHongguoEpisodes`、`TestNowPlayingArtworkFollowsCurrentVideo`、`TestBiliHomeCoversOutliveAVideo`，并用系统媒体控件核对暂停、拖动、换集和停止后释放卡片。

Windows 红果通过 `internal/app/hg_player.go` 的 `LevelDialogue` 选择对白均衡，普通 MP4 保留系统一体播放优先。开启「音量均衡」且无响度元数据时，`internal/media/loudness_windows.go` 每 20 毫秒读取会话原始峰值，不除以已应用的音量。三点中值滤波后按 30 毫秒时间常数平滑能量，用约 3 秒的非静音场景电平区分突发响声和持续对白。基础压缩从 −6.5 dBFS 起算，超过场景参考 2 dB 的部分加强压缩。原生只衰减，最多 4.5 dB，进入和恢复时间常数为 30 和 60 毫秒，每 20 毫秒最多调整 1.5 dB。每秒重查默认播放设备，仅使用本进程唯一的活动音频会话。多个流同时出声、会话不明确或读数失效时平滑回到用户音量。跳转、关闭均衡和更换会话时清除检测状态，原生与分轨交接只允许沿用当前衰减作为起点。核对 `TestNativeDialogueAdaptiveAttack`、`TestDialogueMeterIsolationAndRecovery`、`TestDialogueHandoffUsesOnlyOutgoingCut` 和 `TestWindowsNativeMP4AfterPreload`，播放中切换默认输出检查能否恢复计量。

Windows 红果回退后的分轨 MP4、DASH 和 Source Reader 使用独立音轨时，`dialogueAudio` 在解码后、变速和用户音量之前处理 PCM，并停用原生会话计量。`dialogueEnvelope` 和 TV 的 `DialogueLeveler` 每块最多处理 20 毫秒，按 35 毫秒平滑能量。稳定对白的基础增益在 −19.5 到 −16.5 dBFS 之间为零。相对约 3 秒场景参考明显变弱或突然变响时加强补偿，最大提升 9 dB，最大衰减 3 dB，增益下降和上升时间常数分别为 35 和 120 毫秒。左右声道共用增益，当前块峰值和均方根限制提升幅度，底噪不触发提升。停顿前 100 毫秒保持增益，随后按 400 毫秒时间常数恢复。用 `TestDialogueAudioAtFullVolume` 和 `TestDialogueEnvelopeRange` 对照两端 5、10、20 毫秒分块输出。

跨集参考仅保存在当前播放器内存中。`internal/media/dialogue_windows.go` 的 `DialogueSeries.Activate` 在选中正片时绑定，预加载不写入。原生会话峰值与分轨 PCM 分开统计。同剧换集只继承平滑的电平参考，重新建立短时增益。有效片段按 −38 dBFS 门限筛选，累计 3 秒后用 2 秒渐入修正，幅度不超过 ±0.75 dB，仍受各自增益上限约束。换剧和关闭均衡时丢弃参考。用 `TestDialogueSeriesIsolation` 核对跨集、旧解码器延迟写入和换剧隔离。

### 桌面端外部播放器

桌面端已整体移除外部播放器接入，不再检测、调用或展示 PotPlayer、mpv、VLC、IINA 等程序，也不提供外部播放按钮、设置项、启动参数、默认外部打开、失败回退、状态字段、配置备份/同步字段或相关文案。媒体层保留 `ErrNeedsExternalPlayer` 作为内置播放器无法处理片源时的内部错误哨兵，只用于生成应用内提示，不再交给外部程序；内置播放所需的本机流转发继续保留。

主要文件有 `internal/app/tv_player.go`、`internal/app/hg_player.go`、`internal/app/bili_player.go`、`internal/app/rr_player.go`、`internal/app/settings.go`、`internal/app/settings_backup.go` 与 `internal/tvbox`；原 `internal/app/ext_player*.go`、`internal/tvbox/extplayer*.go` 和 `internal/app/plugin_player.go` 已删除。核对各播放栏、设置页和备份配置均无外部播放入口或字段，并运行 `go test -short ./internal/app ./internal/tvbox`。

### 桌面端分屏、独立弹出窗口与单画面直播

桌面端已整体移除分屏、侧栏播放、B 站/直播/通用独立弹出副窗口以及聚合直播多画面网格（`1x2`/`2x1`/`1+2`/`2x2`、独听、网格拖拽与醒目留言 SC）：主窗口固定单区域播放，小窗 PiP 仍保留；聚合直播以单画面播放并保留画质/线路/延迟/弹幕/互动聊天室与账号登录。CLI 遥控参数与独立副窗口文件（`internal/app/split*.go`、`bili_window*.go`、`live_window*.go`、`player_window*.go`、`cli*.go`）均已删除。

主要文件有 `internal/app/desktop_layout.go`、`internal/app/app.go`、`internal/app/ui.go`、`internal/app/mode.go`、`internal/app/shortcuts.go`、`internal/app/live_hub.go` 和 `internal/app/live_hub_grid.go`。核对播放栏、设置页和聚合直播顶栏无分屏、多窗口或网格布局入口，并运行 `go test -short ./internal/app`。

### 桌面端 AI 字幕

桌面端已整体移除 AI 实时字幕。红果、B 站直播、人人、MyTV 和聚合直播不再显示字幕能力中原本仅由 AI 提供的入口，普通字幕菜单继续保留；设置页移除 AI 字幕接口、本地模型、GPU 组件与自动启用配置，旧 `aiSub` / `aiSubAuto` 字段不再读取且会在下次保存时清理。原 `internal/aisub`、字幕音频提取/解码及模型安装代码已删除，代理中仅服务该功能的音频分流标头和行为也一并移除。

保留的字幕能力包括 B 站 CC 字幕、MyTV 片源自带字幕和 MKV 内嵌字幕、本地视频同目录字幕以及字幕大小；自动翻译随 AI 字幕链路一并移除。主要文件有 `internal/app/subtitles.go`、`internal/app/settings.go`、`internal/app/settings_backup.go` 与各播放器实现；原 `internal/aisub/`、`internal/app/aisub*.go`、`internal/app/live_aisub.go` 与 `internal/media/subtitle_audio*.go` 已删除。核对各播放器菜单及设置页无 AI 字幕入口，确认 B 站 CC 字幕和 MyTV 内嵌/外挂字幕仍可选择并显示，再运行 `go test -short ./internal/app -run 'TestSettings|TestTV'`。

### MyTV 在线字幕搜索

MyTV 不再提供「在线搜索字幕」，字幕菜单只列当前片源返回的外挂字幕和容器内嵌字幕。原在线查询接口、公开字幕站解析与结果排序代码已删除；Movy 4K / TMDB 模块亦已移除。

主要文件有 `internal/app/tv_player.go`、`internal/app/tv_test.go`、`internal/tvbox/types.go` 与 `internal/tvbox/subtitles.go`；原 `internal/tvbox/online_subs.go` 与测试已删除。核对 MyTV 字幕菜单无「在线搜索字幕」，片源自带与 MKV 内嵌字幕仍可切换，并运行 `go test -short ./internal/app -run TestTV` 与 `go test -short ./internal/tvbox`。

### 桌面端投屏

桌面端 MyTV 不再提供 DLNA 投屏：播放栏「投屏」按钮、投屏菜单、局域网设备扫描、投屏会话与切集续投、UPnP/SSDP 后端及 `CastDevice` 类型均已删除。原供 DLNA 电视取流的 `ExposeLANProxy`、独立 LAN 监听和地址改写一并移除，本机回环代理继续服务内置播放。投屏菜单内的「发送到客厅电视」桌面入口及 `tvSendToLivingRoom` 也已移除。

主要文件有 `internal/app/tv_player.go`、`internal/app/tv_state.go`、`internal/media/proxy.go`、`internal/tvbox/types.go` 与 `repo_invariants_test.go`；原 `internal/tvbox/cast.go`、`internal/tvbox/cast_test.go` 与 `internal/media/proxy_lan_test.go` 已删除。核对播放栏与菜单无投屏或发送到电视入口，并运行 `go test -short ./internal/app ./internal/media ./internal/tvbox` 与根目录的网络监听测试。

### 懂片帝线路选择

MyTV 在 `internal/tvbox/merge.go` 将「第4季」与「第四季」归为同一季。用带季号的片名搜索时，未命中目标季的 CMS 会用主标题补查，只追加目标季。打开合并结果时并发读取懂片帝和 CMS 详情，排除已知年份不同的条目。从懂片帝片库或历史直接进入时也会补查当前订阅中的可搜索 CMS。

`internal/tvbox/episode_grid.go` 为同片线路生成一份选集列表。电视剧按季号、集号匹配，综艺按日期、期号、上下篇、内容类型及环节名匹配。`internal/tvbox/variety.go` 在合并前只保留综艺正片和纯享，排除加更、花絮、预告、先导、回顾、彩蛋和直播回放等附加内容。仅标日期的条目须有其他线路的同日正片佐证。分期变化后按名称恢复历史位置。每条线路保留各集原始令牌或地址。相同采集站按来源 ID 和别名去重，优先使用可直连的独立 CMS 地址，逐集补缺。`internal/tvbox/collection.go` 按官方、MG、其他未分级直连、非凡、最大、电影天堂、猫眼、暴风、爱奇艺、360、1080、已允许的水印源排序。

桌面端 `internal/app/tv_player.go` 和 Android TV `internal/core/mode_tvbox*.go` 选择同一集时只列出收录该集的线路。懂片帝从首集建立候选，播放时按当前集返回的菜单过滤。切到 CMS 后查询对应的懂片帝菜单，无菜单时保留已有候选。原线路缺集时自动改用收录当前集的线路。Android TV 的 `AppViewModel.kt` 切换时传入当前线路与集位置，详情页只显示一份选集。桌面端片源与线路独立滚动。线路名省略「懂片帝 · 」前缀，兼容旧历史。

Android 手机和平板点击没有集数信息的懂片帝搜索或信息流卡片时，先读取详情再按历史续播到上次的线路、集数和位置，而不是从第一集零秒开始；关闭播放器后等待最后一次进度上报落盘再刷新「继续观看」。核对 `DongpianResume979Test`。

综艺按期选播。`internal/tvbox/issues.go` 按期号、上下篇归组，日期可唯一对应期号时补齐缺失标记。桌面端 `internal/app/tv_issues.go` 和 Android TV `ui/IssuePicker.kt` 只显示每期一个入口，点击默认从本期首段正片开始。纯享按期展开，无法归期的片段放入「其他纯享」。连播和 Android TV 的 `ui/PlaybackQueue.kt` 预加载只沿正片顺序前进，末期或纯享播完停止。自动选源按优先级选可用线路，手动换源保留当前分段与进度。

运行 `go test -short ./internal/tvbox ./internal/dongpian ./internal/core ./internal/app -run 'Issue|Collection|TestHMAC|TestCatalog|TestTVBoxBackend|TestMatchEpisode|TestTVMergedSearchAndSwitchAltSource|TestTVLongRouteMenuScroll'`。双端搜索「现在就出发 第四季」，确认只显示 10 个期数入口，第 1 期上、下依次连播至第 2 期上，检查第 10 期下正片在懂片帝、暴风、非凡之间切换时保持同一期，确认同日的纯享片段保留，次日加更和其他附加内容不显示。

相同播放地址的线路合并，同名但地址不同的线路编号区分。自动选线并行探测多个候选，线路菜单集中于播放器控制栏。选线和加载视频分别呈现加载状态。

第三方直连源按实测结果分级处理：移除不可用源（`jinying`、`jszy`、`uku`、`liangzi`、`dbzy`、`wujin`）；桌面端与 Android TV 统一提供「允许含水印广告的源」（`allowAdSources`，默认关闭），关闭时隐藏硬编码博彩水印/片头赞助文字源（`hhzy`、`hongniu`、`subo`、`xinlang`、`ikun`、`mdzy`、`suoni`、`maotai`），开启时作为最末兜底；播放排序上官方线路优先，第三方源按「纯净源（`mgzy`）→ 未知源 → 可移除断点的插播源（`bfzy`、`iqiyi`、`zy360`、`yyzy1080`、`ryzy`、`yzzy` 等）→ 水印源」递减。MyTV 内置源（`internal/tvbox/builtin.go`）在 2026-12-29 复测与抽帧核验后移除持续 HTTP 500 的猫眼资源（`myzy`），保留量子资源 `lzzy`，并补入实测直连可用且无硬编码博彩水印的如意资源（`ryzy`，`https://cj.rycjapi.com/api.php/provide/vod/`）与优质资源（`yzzy`，`https://api.yzzy-api.com/inc/apijson.php`），现保留 10 个无硬编码水印的可用站；同时实测抽帧确认光速（`gszy`）、极速（`jszy`）、金鹰（`jyzy`）存在硬编码博彩水印，继续排除不加入 CineFlow。

桌面端 MyTV 在 `internal/app/tv_player.go` 不再提供标题栏或控制栏的外部播放入口，也不保留默认外部打开与失败回退；遇到内置播放器不支持的片源时只在应用内提示。打开点播或直播并展开控制栏，确认两处均无外部播放入口。

TV 端在 `internal/core/mode_tvbox.go` 启动时通过 `internal/tvbox/store.go` 恢复旧版已初始化但订阅为空的 CineFlow 配置。原选中项失效时优先选回已有的 CineFlow，保留有效的自选源。旧版无法区分主动删除与配置丢失，升级时可能恢复一次。新版通过 `builtinRemoved` 记录主动删除。运行 `go test -short ./internal/core -run CineFlow` 核对。

MyTV 内置站点注册机制已由单后端升级为多内置站点注册表（`internal/tvbox/builtin_site.go` 的 `Client.RegisterBuiltinBackend` / `BuiltinSites` / `EnsureBuiltinSites` / `BuiltinOnlyConfig`，保留 `SetBuiltinBackend` 兼容包装），按站点 `Key` 与协议地址分发请求，并在无外部订阅时暴露全部已注册内置站点。当前桌面端（`internal/app/mode.go`）与 Android 核心（`internal/core/mode_tvbox.go`）统一注册两项纯 Go 原生内置站点：
- **懂片帝**（`builtin://dongpian`，兼容旧 `plugin://dongpian`）：由 `internal/dongpian` 提供签名、会话、首页、分类、搜索、详情、选集与线路解析；API 与 MyTV/TVBox 媒体请求默认走普通直连传输，遇到 `198.18.0.0/15` TUN fake-IP 或普通直连失败时由 `internal/netproxy/direct.go` 通过 DoH + 物理网卡直连兜底。
- **AcFun 官方免费片库**（`builtin://acfun`）：由 `internal/acfun` 纯 Go 直连解析 `/bangumilist`（全部/番剧/电视剧/真人短剧/漫剧及排序/状态/年份筛选）、`/rest/pc-direct/search/bgm` 免费搜索与 `/bangumi/aa<id>` 的 `window.bangumiData` / `window.bangumiList` / `ksPlayJson`，自动过滤付费条目与付费分集，输出按清晰度降序排列的多档无水印官方 HLS（最高 `2160P` / `1080P+`），并在 `collection.go` 同片归并中以 `Official: true` 排在第三方采集站之前。同批实测的 CCTV/CNTV（明文 `/asp/hls/` 限 480×270、高清为私有加密）、1905 电影网（主站 403 WAF + 播放前端动态盐签名）与搜狐视频 v4（`plat=17` 返回客户端升级占位图、`plat=6` 为加密 `isenc32`）因不符合免登录高清直连标准未合入。

同时 MyTV 首次启动默认启用内置 `CineFlow 内置源`（桌面端 `Store.EnsureDefaultBuiltinSubscription`，TV 端 `Store.EnsureTVBuiltinSubscription`）。片库没有已选站点或旧版只保存了自动选中的懂片帝时，优先打开订阅自身的首个可见非内置站点（CineFlow 为非凡资源）；切换订阅会清除上一订阅的站点选择，懂片帝与 AcFun 仍保留在站点列表与同片归并搜索中。桌面端和 Android TV 共用 Go 层的线路选择、剧集网格与综艺归并逻辑；`internal/dongpian/lines.go` 按来源 ID 识别并移除同地址别名，命中屏蔽名单时改选可用直连，缺少可用直连时返回错误。关闭「允许含水印广告的源」时隐藏水印线路，开启时水印线路按最低优先级排在普通线路之后。量子资源的 `lzzy`、如意资源的 `ryzy` 与优质资源的 `yzzy` 均通过 `providerKey` 与懂片帝线路归并去重，TVBox 媒体客户端使用同一套 fake-IP 直连兜底。

核对时运行 `go test -short ./internal/netproxy ./internal/acfun ./internal/dongpian ./internal/tvbox ./internal/core ./internal/app -run 'TestDirectTransport|TestAcFun|TestMultiBuiltin|TestBuiltinCineFlow|TestDongpian|TestHMAC|TestCatalog|TestTVBoxBackend|TestJuStreamPolicy'`。`internal/acfun/client_test.go` 核对 AcFun 目录、筛选、免费过滤搜索、详情与多画质 HLS 解析；`internal/tvbox/builtin_site_test.go` 核对多内置站点注册分发与同片归并；`internal/dongpian/client_test.go` 核对懂片帝签名、会话、目录、播放与 TVBox 桥接；`internal/netproxy/direct_test.go` 核对物理网卡直连兜底；`internal/tvbox/episode_grid_test.go`、`collection_test.go` 与 `internal/app/tv_*_test.go` 核对线路合并、选集与切换。重新打开剧集，确认关闭开关后菜单中没有「新浪资源」，开启后该源排在普通线路之后。

主要文件有 `internal/acfun/`、`internal/dongpian/`、`internal/tvbox/builtin.go`、`internal/tvbox/builtin_site.go`、`internal/tvbox/merge.go`、`internal/tvbox/collection.go`、`internal/tvbox/episode_grid.go`、`internal/app/mode.go`、`internal/app/tv_player.go`、`internal/app/tv_state.go`、`internal/core/mode_tvbox.go`、`internal/app/settings.go`、`internal/core/settings.go`、`tv/android/app/src/main/java/dev/margbug/mydouyin/tv/core/Models.kt`、`tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/Panes.kt`。

## 红果与共享核心

### 红果节点竞速与选择

`internal/hg` 传输层对栏目列表、筛选、搜索、详情等只读 GET 请求在冷启动无历史健康节点时每轮最多并行竞速 3 个节点，首个健康响应返回后取消其他在途请求；在已测出健康快速主节点后改为阶梯对冲（先发主节点，仅当失败或超出动态对冲延迟后并发备选节点），并仅在上下文存在原始体捕获需求时解压响应体；结合失败后 90 秒冷却和 EWMA 耗时记忆动态优选节点，重配置时关闭旧 SDK 传输层的空闲连接。POST 注册请求仍按顺序故障切换。桌面与 Android TV 共用此传输层。

主要文件有 `internal/hg/api_hosts.go`、`internal/hg/client.go`、`internal/hg/api_hosts_test.go`、`internal/hg/hg_test.go`。

红果发现页部分频道优先走短剧筛选接口，分页游标带 `sf:` 前缀。桌面筛选面板和首屏列表并行加载。设备资料按文件状态缓存，传输层处理 gzip。核对 `internal/app/hg_state.go` 和 `internal/hg/client.go`。

### Windows 画面冻结与解码回退

Windows 普通 MP4 直接打开和预加载后播放均优先由 Media Foundation 的 Media Engine 一体播放。红果每集重新尝试原生播放，忽略旧设置中的 `hgSourceReader`。`internal/media/mp4_split_windows.go` 在代理支持分轨时保留索引，原生打开失败才启动独立音轨。播放中报错、`internal/app/stream.go` 检出长时间停滞或 `frozen_picture.go` 尝试恢复画面无效时，`internal/media/source_reader_windows.go` 异步尝试一次分轨，保留进度、暂停状态、循环、倍速和音量。分轨失败后，符合条件的解码错误仍可转到 Source Reader。DASH、HLS 沿用原有路径。用 `TestWindowsMP4LateRejection`、`TestHGPlayerRetriesMediaEnginePerEpisode` 和装有 ffmpeg 时的 `TestWindowsNativeMP4AfterPreload` 核对。

Windows 分轨 MP4 播放时，`internal/media/mp4_split.go` 对每个数据块的首次 Range 请求使用 1.5 秒无数据超时，收到数据就重新计时，超时从已收到的字节之后续传，重试仍允许 15 秒无数据。`mp4_split_windows.go` 记录音频读取起点。当画面正在等待声音，且同一次代理 MP4 音频读取和音频时钟都已停滞 3 秒，`split_windows.go` 异步切回带声音的原生流并恢复进度。后台仅播声音和其他未确认读取阻塞的情形保留 8 秒阈值。用 `go test ./internal/media -run "TestMP4SplitRetriesSilentRange|TestMP4SplitSlowStreamSurvivesPastIdleTimeout|TestSplitBlockedReadAfterResume|TestRestoreNativeDoesNotBlockSyncOnSlowUpstream"` 核对。设置 `MYDOUYIN_VIDEO_DIAG=1` 后查看临时目录的 `mydouyin-video-diag.log`，可区分请求重试、画面等待声音和原生回退。

播放时钟仍走但画面停止更新时，由 `internal/app/frozen_picture.go` 通过 `streamPictureCount` 检测并尝试恢复（适配官方 `mygo v0.11.1`，不依赖上游私有 `mfvideo.Unseen`）。老旧 Intel/AMD Vega 核显默认或开启「单解码引擎」时禁用预热双引擎并发解码，避免驱动花屏或死锁。预加载切集保留本集的 Source Reader（NV12）重试信息。Source Reader 仅保留 Windows Media Foundation 原生解码路径，已移除内置纯 Go HEVC 视频软解回退（`hevc_mp4.go`），缺失 HEVC 扩展时直接把原生 `0xc00d5212`/`0xc00d36b4` 交给系统 HEVC 视频扩展修复流程；分离音视频通过 `split_sync.go` 保持 1× 音画同步并响应音频格式变化，MKV 无损 PCM 转封装为 FLAC fMP4，AAC 剥离过低参考响度元数据。关闭播放时先停止并等待独立解码器、缩略图探测及 `MFStartup` 组内任务清空，再在配对线程执行 `MFShutdown`，避免异步任务在媒体基础卸载后仍访问旧对象。

主要文件有 `internal/app/hg_player.go`、`internal/app/frozen_picture.go`、`internal/app/frozen_picture_test.go`、`internal/media/split_sync.go`、`internal/media/split_windows.go`、`internal/media/mkv_pcm_flac.go`、`internal/media/aac_level.go`、`internal/media/mp4_split_stream_windows.go`、`internal/media/mf_windows.go`、`internal/media/shutdown_windows.go` 和 `internal/media/source_reader_windows.go`。用 `go test -short ./internal/media` 与 `TestWindowsShutdownWaitsForThumbnailReader`、`TestWindowsShutdownWaitsForStandaloneAudio`、`TestShutdownWaitsForStandaloneMediaJobs`、`TestFrozenPicture` 核对。

### 红果预缓冲、会话与进度

红果详情在 `internal/core/mode_hongguo.go` 中使用顶层 `SeasonLabel` 和 `Seasons`，不重复生成 `Card.Extra["seasons"]`。核对 Android 多季抽屉的当前季与待上线标记。`CoreClient.kt` 使用 `legacyHevcDecoder`（覆盖全部 Android 7 以下旧款电视）传递 HEVC 标记时仍携带 `activeSession`，连续切集时检查会话复用。

红果合集在 `internal/hg/album.go` 与 `internal/core/mode_hongguo.go` 提供合集搜索、详情与选集入口；历史与多端同步对同一剧有多条进度时取最靠前的一集，手动回看不会被远端更早进度覆盖，追剧按剧合并并统一状态。`internal/app/hg_state.go` 在推荐网格填满后按页顺序预取下一屏，刷新直接展示预取卡片并从其游标继续；推荐频道支持按 `category_dim_theme`、`category_dim_role`、`category_dim_epoch` 选题材并用游标翻页，无有效筛选项时静默隐藏。自动连播换集时「正在解析播放地址…」延迟 2 秒显示，手动换集和清晰度切换仍保留 450 毫秒；播放器重建会保留系列画面状态，避免自动连播时闪回剧集封面。红果弹幕抽屉在剧集显示有弹幕计数但所有窗口都已读完、本机仍未拿到可显示弹幕时，说明红果只向每台设备下发部分精选弹幕。通用播放进度在 `internal/core/server.go` 的请求中补齐 `resumeSec`；Android 上报按最后一次顺序发送，非直播关闭播放器时等待最后一次上报完成再刷新历史。

红果追剧状态以每一季自己的条目 ID 为准；同一剧的最新季和旧季不会因标题合并而互相误取消或误点亮，应用端追剧组同步与 core 的追剧/取消结果使用同一组季 ID。`internal/hg/history.go` 与 `internal/core/mode_hongguo.go` 持久化 `FinishedEpisodes` / `SeriesDone` / `Rewatching`，重看已看完剧集时仍保留完播状态并在追剧按钮上统一展示，未追剧的已看单季也会按进度出现在未看完列表中；桌面发现流与短剧起播在首帧出图前保留封面（`PictureReady()`），手机端设置与更多面板提供默认关闭的「红果隐藏进度条」。追剧列表的未看完计数只统计仍有未看完内容的季，展开时也只列出这些季；在选集抽屉里预览不同季时，“追剧”按钮跟随当前预览季，切走预览后恢复当前播放季的状态。相关路径为 `internal/app/hg_state.go`、`hg_feed.go`、`hg_sync.go`、`hg_track_group.go`、`hg_player.go`、`hg_ui.go`、`internal/hg/history.go` 与 `internal/core/mode_hongguo.go`。运行 `go test -short ./internal/hg ./internal/core ./internal/app -run "TestHongguoFollow|TestHGFollow|TestHGTrack|TestHGDrawerFollow|TestHGFeed.*1556|TestHGRewatch"` 核对；对应 Android 入口由 `HongguoNextSeasonTest`、`PhoneSettingsPickersTest` 保持。

桌面播放到 60% 时预先打开下一集解码器并暂停在首帧。Android TV 在 60% 通过 ExoPlayer 队列预缓冲下一集。详情页预解析结果可复用于手动选集。核心优先保留播放中的会话。红果按分集 ID 校验进度并在返回前落盘，沿用本地异步上传与完播标记，其他来源保留按标题排队的写入方式。Android 退出播放后刷新详情时合并刚看完的集数，避免旧响应覆盖已看标记。用 `TestHongguoFlushBeforeContinueWatching`、`HongguoResumeTest`、`HongguoWatchedEpisodesTest`、`TestHongguoDiscoverThemes`、`TestHongguoDiscoverRejectsInvalidTheme`、`TestHGDiscoverRefreshShowsCardsFetchedAhead`、`TestHGDesktopKeepsThePhonesFurtherEpisode`、`TestHGSeasonsFoldTogether978`、`TestHongguoPickedEarlierEpisodeIsTheOneRewind`、`TestHGDanmakuCountedButNotServed` 和 `internal/hg/album_test.go` 核对切集后立即续播、合集选集、进度合并、追剧状态与发现预取。在账号首页合并云端历史时，`internal/app/hub_providers.go` 仍过滤本地已删除的记录。删除历史后刷新并检查该剧不会重新出现。

主要文件有 `internal/app/hg_player.go`、`internal/app/hg_state.go`、`internal/app/hg_track_group.go`、`internal/hg/album.go`、`internal/hg/history.go`、`internal/core/mode_hongguo.go`、`internal/core/mode_hongguo_progress.go`、`internal/core/progress_queue.go`、`internal/core/core.go`、`internal/core/server.go`、`player/PlaybackController.kt`、`ui/PlaybackQueue.kt`。

完播时一次写入末集进度和完成标记，避免留下片尾续播点。历史快照通过指针编码，规避 Android ARM64 转译环境下的反射复制崩溃。核对 `internal/hg/history.go`、`internal/hg/history_transition_test.go`、`internal/core/active_session_test.go` 和 `internal/core/progress_queue_test.go`。

## Android TV

### 固定深色外观

手机、平板与 TV 统一使用固定深色 App 外观。`ui/theme/TvTheme.kt` 的 `MyDouyinTvTheme` 不再提供浅色切换，`MainActivity.kt` 固定黑色窗口背景和浅色系统栏图标，`ui/AppRoot.kt`、`ui/AppViewModel.kt`、`ui/Panes.kt` 与 `PhoneLongPlayerScreen.kt` 移除外观主题状态、持久化和设置入口，旧的 `themeMode` 偏好不再生效。用 `ThemeModeTest` 和 `PhoneRedesignUiTest` 核对设置页不再出现「外观主题」「浅色」「跟随系统」，系统切换浅色后 App 仍保持深色。

### 界面模式与模拟器调试

Android 设置「外观 → 界面模式」提供「自动 / 电视 / 移动端」，选择只写入本机 `browsing` SharedPreferences，不同步到核心、伴侣或账号。自动模式保留系统特征、触摸与遥控输入共同决定的现有 TV/触屏切换；电视模式固定使用横屏、电视安全边距、遥控焦点和全屏窗口；移动端固定使用触控布局并按屏幕方向偏好旋转。显式模式生效时，触摸和方向键不会改写选择；切回自动后沿用自动判定状态。`MainActivity.kt` 的方向、全屏与系统栏、画中画资格和 `LocalIsTv` 均读取同一解析结果，`ui/Panes.kt` 中的选择在设置页即时生效。主要文件有 `MainActivity.kt`、`ui/AppViewModel.kt` 和 `ui/Panes.kt`；用 `DeviceUiModeTest` 核对触屏模拟器强制电视时触摸不会退出电视布局、电视环境强制移动端时方向键不会切回电视，用 `PhoneSettingsPickersTest` 核对设置页切换与本地持久化。

### 模拟器原生 x86_64 内核

`tv/android/app/go-core.gradle.kts` 分别构建并校验 `arm64-v8a` 与 `x86_64` Go 核心的 ELF、16 KB 对齐和 JNI 导出；`tv/android/app/build.gradle.kts` 只在调试包中同时打包两套 ABI，发布包和预编译核心仍只保留 `arm64-v8a`。`scripts/build-tv-debug.ps1` 校验两套 `libmydouyin_core.so` 的存在与构建输出哈希，并输出 `arm64-v8a-x86_64` 调试包。x86_64 模拟器改用原生 Go 核心，不再经 Houdini 转译 ARM64 内核，避免持续高 CPU 与旋转后 `BLASTSyncEngine`、`AsyncRotation` 超时黑屏。用 `./scripts/build-tv-debug.ps1 -Test` 构建，并在模拟器冷启动后反复切换横竖屏，确认进程不重启、窗口保持 `HAS_DRAWN` 且无旋转超时。

### 手机和平板横竖屏导航

`ui/AppRoot.kt` 按可用宽度切换导航。宽度达到 600 dp 时，`ui/phone/TabletSidebarShell.kt` 复用 TV 的 `ui/Rail.kt` 和平台选择网格，搜索、续看、模式、频道和设置集中在 80 dp 左栏。高度不足 400 dp 时整栏可滚动。平板侧栏固定展开，不提供折叠按钮或边缘展开手柄。用 `TabletSidebar894Test` 核对导航项持续显示且不存在折叠、展开按钮。窄屏保留手机底栏和顶部频道。旋转时复用内容区域，手机横屏保留紧凑详情页。用 `CompactTouchLayoutAndGridTest` 核对横屏侧栏滚动、切换平台和竖屏导航。

### 手机和平板浏览与全屏播放

`ui/AppRoot.kt`、`ui/phone/PhoneBrowseScreen.kt` 的网格、短视频和分栏频道复用 TV 的 `ui/BrowsePanes.kt`，保留触控菜单。红果推荐先显示封面，点击封面或标题进入独立播放器，长按打开卡片菜单。返回后恢复频道列表。不提供嵌入式滑动流的侧栏全屏按钮。触控热区见 `ui/Components.kt`。

`ui/phone/PhoneLongPlayerScreen.kt` 的视频和直播默认全屏，返回键回到上一页，退出全屏按钮保留播放并显示简介及评论。横屏锁定时退出全屏保持横屏并在原位切换详情，AUTO 退出则回到竖屏。手机根据视频宽高比和屏幕方向偏好旋转，平板原位全屏。宽屏横屏退出全屏后，视频保持比例居中留在左侧，简介或评论以固定宽度侧栏显示在右侧；窄横屏仍是视频在上、信息在下。`ui/phone/PhoneLongOverviewTab.kt` 的线路和选集在可用宽度内自动换行，不再横向滚动。`PhoneShortFeedScreen.kt` 隐藏系统栏，复用 `player/PlayerScreens.kt` 的 4 秒控件计时，自动切集不唤起进度条。分屏或悬浮小窗中播放器不请求改变方向，横屏按钮改为窗口内原位全屏，退出共享窗口后才按方向偏好旋转或恢复；手机短视频和长视频在按住倍速时只显示一个统一的「▶▶ 2× 倍速中」徽标。触屏视频与单画面直播表面统一由 `player/TouchPlayback.kt` 的轻量 `VideoSurfaceFrame`（基于 `SurfaceView`）替代 Media3 `PlayerView` 实现精确 FIT/FILL 缩放与透明区刷新，退役的 `PhoneAudioManager` 与 `PhoneFeedGestures`、`EmbeddedPhoneShortFeed` 已删除（`StepSessionPlayer` 迁入 `player/MediaSessionSupport.kt`），全屏控件隐藏时暂停 4 Hz 进度轮询，点播暂停时所有 TV 与触屏弹幕层同步暂停。用 `CompactTouchLayoutAndGridTest`、`PhoneLongPlayerTest`、`PhoneShortFeedTest`、`ShortProgressUiTest`、`CropPortraitOnly1461Test`、`TouchShortVideoScaleUiTest` 和 `MultiWindowOrientation969Test` 核对。

手机横屏全屏短视频（包括红果短剧）由 `feedMeterAt` 划分舞台左侧 25% 上下滑调窗口亮度、右侧 25% 调媒体音量，并在舞台中央显示与本地长播放器相同的亮度/音量胶囊；中间 50% 仍切换下一集或下一条视频，顶部系统栏区域不启动上下滑。长播放器保持 `stageMeterAt` 的左右 40% 划分；触控手势只在第一次越过触摸阈值时决定横滑或竖滑，横滑继续拖动进度；竖屏、TV 和共享窗口仍按原行为切集，不接管侧边滑动。长播放器与短视频共用 `ui/phone/StageMeters.kt` 的灵敏度和亮度归还逻辑；离开短视频播放器时若侧滑改过亮度则恢复系统亮度。触屏短视频「铺满裁切」由 `PlaybackController` 统一管理并在每个新视频解码器首帧输入前设置缩放模式，避免切集首帧短暂未裁切跳变。核对 `player/TouchPlayback.kt`、`player/PlaybackController.kt`、`ui/phone/PhoneLongPlayerScreen.kt`、`ui/phone/PhoneShortFeedScreen.kt` 和 `ui/phone/StageMeters.kt`，运行 `HongguoLandscapeMeters1081Test`、`ShortFeedLandscapeSwipe1240Test`、`CropCodecScaling1204Test` 与 `TouchPlaybackTest`。

### 手机和平板轮播

`ui/phone/PhoneMediaCards.kt` 在同一个 `BoxWithConstraints` 内更新轮播页数和卡片键，避免刷新时用新页码读取旧列表。用 `PhoneBrowseUiTest.heroRefreshShrinksToOneCardWhileOnSecondPage` 核对滑到第二页后，列表在 4 张、1 张和空列表之间切换时能正常展示，点击播放能选中刷新后的作品。

### 播放器菜单

电视短视频播放信息只在操作菜单展开且未清屏时显示。长视频 `PlayerChrome` 将播放进度轮询隔离到 `LongProgressSection`，短视频 `ShortFeedPlayer` 在无进度条/菜单/预览显示时暂停轮询，降低老旧 Android TV 的 Compose 重组开销。操作菜单顶部保留进度文字与进度条，操作项保持胶囊按钮样式，不再提供快退、快进、下载封面、定时和切换平台按钮；`shortFeedButtons` 不再生成这些菜单项。长视频功能面板在解析中与已打开状态下也不再生成「切换平台」入口，所有播放器菜单都不承担平台切换；下载封面与定时仍保留在详情页、长视频抽屉等既有入口，平台切换从播放器外的导航或平台选择器进入。红果取消清屏开关，选集标题显示当前季和总集数；多季短剧在选集抽屉与详情页展示与桌面版一致的选季与选集布局（每组 10 季与每组 30 集的左对齐换行分组胶囊、左右边距一致的 5 列对齐季/集网格、同区滚动、高亮当前季并标注待上线季，支持直接切季）。季名先从关联季提取，再从标题回退。切集时区分封面和延迟加载提示，避免短暂切换时闪烁。电视上的短视频弹幕绘制在整屏顶层，仍受弹幕区域与行数设置约束，竖屏视频不再被限制在中间舞台宽度；手机弹幕留在舞台内并保留安全区边距。舞台布局拆分在 `player/ShortStageLayout.kt`，不把重复定义放回 `PlayerScreens.kt`；滑动预览、简介页签与三列封面使用的 `SHORT_SLIDE_NEIGHBOR_TAG` 等常量放在该文件，`PlayerScreens.kt` 保留 MyTV 综艺自动选线按钮。`Models.kt` 不使用 `ProxyUpdate`；`AppViewModel.kt` 保留 TVBox 站切换状态。

主要文件有 `internal/core/model.go`、`internal/core/mode_hongguo.go`、`core/Models.kt`、`ui/AppViewModel.kt`、`ui/DetailScreen.kt`、`player/PlayerScreens.kt`、`player/ShortStageLayout.kt`、`ui/HongguoNextSeasonTest.kt`、`player/ShortProgressUiTest.kt` 和 `player/TvPortraitDanmakuWidth1017Test.kt`。

### MyTV 发现页、片源选择与模块精简

桌面端与 Android TV 的 MyTV 已彻底移除「直播（IPTV）」、「网盘（OpenList/WebDAV/网盘扫码）」、「Movy 4K / TMDB」与「T3 爬虫引擎（桌面 JVM 与 Android `:tvbox_dex` JAR）」底层实现、核心 API 及全部界面入口：删除 `internal/tvbox/remote.go`、`live.go`、`backup.go`、`movy*.go`、`mvm1.go`、`quark_auth.go`、`companion*.go`、`android_spider*.go`、`internal/media/h5e_live.go`、`internal/app/cctv_h5e.go`、`tv_quark.go`、`Mp2AudioRenderer.kt`、`LocalSpider.kt`、`SpiderService.kt`、`SpiderProxy.kt`、`SpiderJar.kt`、`com/github/catvod/*` 以及相关 API（桌面侧栏保留发现、片库、我的；Android TV 频道保留发现、片库、片源；片源管理仅保留 TVBox 原生 CMS/JSON 订阅管理与内置源，旧配置中的 `libraries`/`lives` 静默忽略）。双端 MyTV 搜索统一默认采用「同片归并」（桌面端移除「同片归并 / 按站查看」切换按钮，Android TV 核心搜索经 `tvbox.MergeSearchHits` 按片名合并并标注片源数量），且 `MergeSearchHits` 固定将懂片帝（`dongpian`）置顶为同片归并的首选默认片源。本地默认启用 CineFlow 内置源，同时保留并发测速选站，解析失败时尝试备用站点。核对 `internal/app/tv_ui.go`、`internal/core/mode_tvbox.go`、`internal/core/mode_tvbox_sources.go`、`internal/core/mode_tvbox_select.go`、`ui/TvboxPanes.kt`、`ui/phone/PhoneSourcesSheet.kt`，运行 `TestTVBoxAutoSite`、`ContractJsonTest` 和 `PhoneLibraryUiTest`。

Android TV 通过 `filter=lazy%3D1` 先取本地历史和栏目清单，再独立请求屏幕附近的栏目并预取下一行。片源推荐和各分类互不等待，横向浏览到行尾时加载下一页，失败可在该行重试。未指定按需加载的客户端仍取得完整发现页。

主要文件有 `internal/core/mode_tvbox.go`、`ui/AppViewModel.kt` 和 `ui/BrowsePanes.kt`。用 `TestTVBoxLazyDiscover` 核对首屏清单不请求分类、按游标单独取数，用 `TvboxDiscoverTest` 核对并发返回、翻页去重和重试。真机核对慢片源不阻塞热门电影，向下浏览及横向翻页时焦点保持正常。

「发现」的片源推荐与「片库」共用站点选择结果。当前订阅有多个可见 CMS 站点时，自动选择会并发加载真实首页，最多同时请求 6 站，单站限时 3.5 秒，整轮限时 8 秒。首个返回影片或分类的站点胜出，取消剩余请求，复用首页 15 分钟。片库首个站点按钮显示实际站点和首页耗时。手选站点优先尝试 3 秒，失败时临时切换，不覆盖已保存的偏好。切站清空旧筛选，分类、目录、翻页和已有影片继续使用原站编号。自动测速不启动爬虫引擎，不跨订阅。

在 `internal/core/mode_tvbox_select.go` 核对选站逻辑，用 `TestTVBoxAutoSite` 检查慢站取消、空站跳过、偏好保留和切订阅后的缓存隔离。真机核对默认站超时时两个页面可从同一备用站加载，片库站点选中状态与影片来源一致。

桌面端与 Android TV 打开 MyTV 时会清理旧伴侣同步遗留的本机回环家庭影视源 `http://127.0.0.1:5049/config.json`（兼容 `localhost` 与末尾斜杠），只按地址匹配，不删除同名但地址不同的自定义订阅。由 `internal/tvbox/store.go` 的 `DropRetiredSubscriptions` 持久化清理旧 `tvbox-state.json`。其余订阅、激活状态（被删源原本激活时回退到首个剩余源）与 CineFlow 内置源保持不变，桌面端导出和备份不做此过滤。用 `go test -short ./internal/tvbox -run Retired` 和 `go test -short ./internal/core -run 'Retired|TVBox'` 核对，真机重启后确认列表中不再出现该源。

### 播放恢复与诊断

Android 系统媒体卡片使用当前播放会话标识区分不同集，缺少副标题时按多集列表补充集名和序号，播放器尚未探测出时长时用内核提供的点播时长。带索引的进度跳转只接受当前条目并复用应用的进度记录路径。系统控制器通过上一个、下一个切集，不能改写预加载队列。直播不提供时长及定位命令。核对 `StandardMediaSessionTest` 中独立 Media3 控制器的元数据、播放、暂停、切集，以及会话进度和后台移交测试。

TV 界面下，开启「音量均衡」且红果点播没有提供响度增益时，`player/PlaybackController.kt` 为每个 Media3 音频输出创建独立的 `player/LoudnessAudioProcessor.kt`。其 `DialogueLeveler` 在 16 位和浮点 PCM 上使用与 Windows 分轨相同的自适应压缩和同剧跨集参考。按剧 ID、集索引和播放会话识别切换，跳转刷新缓冲或系统音频会话变化时重建短时增益，旧输出的延迟回调不能改写新一集的参考。关闭均衡后原样播放。直播、触屏模式及其他片源不启用这套动态处理。用 `dialogueRangeMatchesDesktopAcrossBufferSizes`、`dialogueReferenceIsBoundedAndIsolatedFromRetiredSinks` 和 `tvHongguoLevelsPcmWithoutClippingOrCarryingGainAcrossEpisodes` 核对。真机固定音量，比较同片段 1×、1.5× 的对白和停顿，并检查内置扬声器、HDMI、蓝牙切换及连续播放的音量。

TV 播放器使用 Media3 的语音内容焦点策略，系统请求临时让音时暂停，焦点归还后按原播放意图续播，期间主动暂停则保持暂停。触屏模式保留原电影内容策略。核对 `LoudnessAndDefaultSpeedTest`、`TvAudioFocus1490Test`、`AudioFocus1558Test`，真机可固定系统音量，对同一集相同时间段开关「音量均衡」比较，确认弱音改善且恢复时无爆音。

在 `player/PlaybackController.kt` 中，解码器初始化时按平台声明的能力核对视频宽高；对于仅声明横屏尺寸的旧解码器（如 rk3128 的 `OMX.rk.video_decoder.avc`），仅在原始尺寸与宽高互换后均返回不支持时才判定超出硬解能力，保留竖屏 720P/1080P 硬解。Android 7 以下旧款 MStar 电视（`legacyMstar`）全模式改用 `SurfaceView` 避免 `TextureView` 花屏或严重掉帧；Android 8（API 26）MStar 电视播放红果点播流时仍由 `player/MstarHevcRenderer.kt` 与 `player/HevcSurfaceTiming.kt` 将倍增时基私有于解码器并在 Media3 调度输出前还原源 PTS（核对 `MstarHevcRendererTest`、`TvVideoScaleAndApi23SurfaceTest`）；HiSilicon 电视经 `player/HisiliconVideoRenderer.kt` 在切集边界和 EOS 后释放重建解码器并在配置新解码器后复位重建标记（避免后续 seek 反复销毁解码器），且已成功出帧的画质格式在切集出错时先重建同画质再降档（核对 `HongguoHandoff1278Test`）；TV 与手机长播放器均支持读取并切换 MKV 内嵌 SRT/ASS/PGS 字幕并按标签记忆到下一集（`EmbeddedSubtitle`、`MkvEmbeddedSubtitles1610Test`）。`player/TvAudioFocus.kt` 在 TV 界面下遭遇系统拒绝或 3 秒内夺走音频焦点时改为无焦点续播，触屏端连播起播 3 秒内失焦时按 0.3/1/3 秒最多重试 3 次（核对 `TvAudioFocus1490Test`、`AudioFocus1558Test`）。只有电视上的 `OMX.MTK.VIDEO.DECODER.AVC` 会在竖屏且高度大于 1280 或宽度至少 1080 时被标记为旧的 TV 排版缺陷；HEVC 不在该缺陷范围。Android 全部视频播放器（`PlaybackController`、`PhoneFeedPlayerPool`）统一通过 `player/DecoderSizeSupport.kt` 的 `hardwareOnlyVideoCodecSelector` 仅保留视频硬件解码器，屏蔽 `softwareOnly` 与 `OMX.google.*`/`c2.android.*`/`c2.google.*` 视频软解器（音频解码器保持不变），并已移除软件解码优先回退与 `SoftwareDecodeLag`；`hevcDecoders()` 只统计硬件 HEVC 解码器，无硬件 HEVC 时向核心上报 `noHevc` 并在轨道不可硬解时停止黑屏出声。遇到尺寸不受支持、MTK TV 竖屏排版缺陷、硬解中途崩溃、画面冻结或直播缓冲卡死时，均在硬解路径内重建或按单标题画质阶梯降档（含 4K→2K 阶梯，不污染后续视频），不再回退视频软解；连续无法解码的卡片在自动连播下最多跳过 3 条。核对 `PlaybackStabilityAndDiagnosticsTest`、`TvVideoScaleAndApi23SurfaceTest`、`CropPortraitOnly1461Test`、`LandscapeDanmaku1458Test`、`LiveChatFollows1398Test` 与 `AuditRegressionTest`。

Android 5.1、Android 6 及低内存设备构建播放器时，把释放和分离 Surface 的超时提高到 4 秒，避免旧硬件解码器尚未释放就拖住下一集；所有页面的播放器统一先移除旧监听器、清空视频表面再等待释放，超时只写入诊断。当前会话的 `ERROR_CODE_TIMEOUT` 只重建一次，旧玩家的迟到回调不能重开房间或把新会话置错。媒体代理 `internal/media/proxy.go` 拒绝显式 `Content-Length: 0` 的成功响应并允许回退源站，并对中途断流的直连响应按已写字节断点续传（最多重试 `proxyResumeMax` 次）；已经出帧的 TVBox 流遇到坏状态、容器错误或连接中断（`ProtocolException` / `EOFException` / `SocketException` / 超时）时，在 2 分钟窗口内最多重新解析续播 3 次，超限后提示按确认键重试。相关回归为 `PlayerReleaseTimeout1054Test`、`PlaybackStabilityAndDiagnosticsTest`、`TestStreamProxyRejectsEmptyRangedUpstreamResponse1127` 与 `internal/media/proxy_1198_test.go`。

非低内存手机离开点播且未启用后台播放时，会暂停并保留播放器、缓冲和 core 会话 90 秒；回来后停留在原播放器直接继续，原本暂停则保持暂停。超时、收到 `TRIM_MEMORY_MODERATE` 或更严重的内存回调，或设备本来低内存时按旧路径释放，再由 `onStart` 从原进度重新解析。TV、直播、错误状态、睡眠暂停和正在切换的会话不进入保留状态，后台音频播放仍按原设置继续出声。核对 `BackgroundHold1067Test`、`VideoBackgroundPlaybackTest` 与 `PlaybackStabilityAndDiagnosticsTest`。

队列、重试计数和分享范围按当前实现保留。点播网络故障时最多等待 60 秒并从原进度继续。可尝试备用线路，每集最多自动恢复两次，之后可由确定键或点击重试。直播单独用 `player/LiveStallTracker.kt` 判断连续缓冲或短时间反复卡顿，并在触发后冷却。低内存设备限制封面解码尺寸和预加载数量，弹幕按播放窗口清理。在「设置 → 通用与播放 → 播放恢复与诊断」可分别开启默认关闭的自动降画质和诊断浮层。分享只导出最近采样的播放参数、性能计数和内存用量，不包含播放地址、标题、账号或请求头。

Android 手机、平板与 TV 主视频播放器均已接入标准 Media3 `MediaSession`：前台播放由 `player/PlaybackController.kt` 持有 `MediaSession`（通过 `PlaybackSessionPlayer` 转发播放/暂停/切集/快进快退，直播禁用进度条拖动并保留上下切台，经 `player/MediaSessionSupport.kt` 的 `playSessionMediaMetadata` 与走 `CoreClient.http` 鉴权并请求非 HEIC 格式的 `CoreBitmapLoader` 提供标题、作者与封面）；进入后台听视频时无冲突移交至 `player/AudioPlaybackService.kt` 托管 `MediaSession` 与 `MediaStyle` 系统媒体通知（点播显示动态步长 5 键、直播显示 3 键），返回前台再交回主播放器。后台音频服务在系统拒绝后台启动时改用前台启动，并在前台通知建立前延迟执行停止请求，新的启动会取消待执行的停止。诊断信息保留最近 40 行核心 stderr；核心对非 GET 失败响应记录方法、路径、状态、错误码和自身消息，不记录请求体与查询串。用 `PlaybackStabilityAndDiagnosticsTest`、`AudioPlaybackServiceStartTest`、`StandardMediaSessionTest`、`PlaybackDiagnosticsTest` 和 `internal/core/server_log_test.go` 核对。

主要文件有 `player/VodRecovery.kt`、`player/PlaybackController.kt`、`player/DecoderSizeSupport.kt`、`player/PlaybackDiagnostics.kt`、`player/AudioPlaybackService.kt`、`player/Danmaku.kt`、`internal/core/server.go`、`ui/AppViewModel.kt`、`ui/AppRoot.kt`、`player/VodRecoveryTest.kt`。

### 内核连接与更新请求

`CoreClient.defaultHttp()` 对同一个回环 host:port 允许 64 个普通请求，封面请求通过 `CoverImages.coverHttp()` 保留内核 token 和连接池但使用独立的 8 路 dispatcher，慢封面不会再占满浏览和播放 API 的队列。检查更新在独立的 IO 调用中执行，绕过 dispatcher 排队并使用 40 秒调用超时，从签署请求的 `CoreClient.http` 构建以携带 `Authorization: Bearer`。`resetConnections()` 取消仍在排队的回环调用并清空空闲连接池，已经在途的播放流继续到自己的超时。核对 `core/CoreClient.kt`、`image/CoverImages.kt` 和 `ui/Panes.kt`，运行 `CoreLoopbackStarvation1062Test`。

### TV 播放器遥控器按键

长视频、短视频、短剧和直播在播放画面短按确定暂停或继续，长按确定或按菜单打开功能面板。播放报错时确定键重试。上下键、频道键和上一首或下一首键按内容切集、切视频或换台。返回键先关闭面板，在播放画面才退出。

点播左右键基础步长为 10 秒。长按方向键时按遥控器重复次数加速预览，第 10 次重复起每步 30 秒，第 30 次重复起每步 60 秒。松开或按确定跳转，返回取消预览。独立快退和快进键每次跳转 10 秒。触屏长视频双击两侧快退、快进保持 10 秒。所有播放器菜单都不再提供切换平台；短视频操作菜单顶部保留进度显示与进度条，不提供快退、快进、下载封面和定时按钮。短视频的选集和评论移入功能面板，触屏长按倍速保留。直播左右键打开频道列表，不执行进度跳转。

正常播放静置 4 秒后隐藏进度条和右上角时钟。短视频与短剧自动切集、缓冲或恢复播放不重新显示已隐藏的控件，遥控器或指针操作可以唤起。播放时间显示可选「随操作显示」或「不显示」，旧版「始终显示」回退到「随操作显示」。用 `PlayerClockAndOrientationTest` 和 `ShortProgressUiTest` 核对时钟设置、自动连播和按键唤起。

TV 上打开红果选集抽屉后，当前集直接成为可移动的初始焦点。季选择器和集分组标头与剧集单元位于同一个 `LazyVerticalGrid`，初始可见项索引会计入这些全宽标头并定位到当前集，因此遗漏在屏幕外的当前集也能获得焦点，打开抽屉后直接按方向键即可移到相邻集，无需先按确定键。实现位于 `player/PlayerScreens.kt`，用 `ShortProgressUiTest.tvHongguoDrawerMovesFromCurrentEpisodeWithoutConfirm` 核对“当前集已聚焦，随即按右键切换到下一集”。

触屏设备外接方向键仍按触控方向偏好显示，按菜单可打开短视频面板，手指触屏收起面板，鼠标点击不切换输入方式。用 `MainActivity.kt`、`FocusStyleTest` 和 `TouchImmersiveSystemBarsRobolectricTest` 核对。

主要文件有 `remote/RemoteMachine.kt`、`ui/AppViewModel.kt`、`player/PlayerScreens.kt`。用 `RemoteMachineTest` 核对各播放模式短按、长按、重复事件和返回路径，用 `ShortProgressUiTest`、`SleepTimerUiTest`、`TouchImmersiveSystemBarsRobolectricTest`、`PlayerWheelTest` 核对进度预览、选集、评论、定时、滚轮和触屏切换。

### 导航、焦点与模式选择

电视保留固定窄侧栏和遥控器焦点，`ui/AppRoot.kt` 的 `TvModePickerOverlay` 按本地频道顺序居中展示独立卡片。触控宽屏复用该选择器，窄屏用 `PhoneModeDeckSheet`。用 `CompactTouchLayoutAndGridTest` 核对短横屏滚动侧栏和平台切换。

### 触控设备的搜索、续看和设置

`ui/Panes.kt` 共用 TV 搜索结果、续看网格和设置分类。触控搜索通过 `ui/phone/PhoneSearchScreen.kt` 在宽屏左右分栏、窄屏上下排列，保留跨平台热搜，不再提供插件 AI 搜索模式。`PhoneLibraryScreen.kt` 在续看网格上方保留片库筛选、收藏、书架和影视源。设置统一保留「通用与播放」「弹幕与字幕」「平台与账号」分类，不再提供重复的「更多设置」页面或「平台管理」页面，快捷菜单也不再提供平台显隐入口；触屏独有的流量时清晰度、暂停手势、后台播放、短视频封面大小、弹幕实时预览与屏蔽词、内核连接重置、图片缓存清理和诊断摘要复制均并入对应分类。用 `PhoneNavStackTest`、`PhoneLibraryUiTest`、`PhoneRedesignUiTest`、`PhoneSettingsPickersTest` 和 `SettingsPaneTest` 核对。

`MainActivity.kt` 在触屏设备上把页面方向键和确认键交给 Compose，播放器继续接收快捷键。按方向键不再强制横屏或加入电视安全边距。用 `FocusStyleTest` 并在模拟器上交替输入方向键和触摸，检查侧栏位置及搜索输入光标。

TVBox 可一键添加内置 CineFlow 源。

主要文件有 `ui/Rail.kt`、`ui/Panes.kt`、`ui/ModeGroups.kt`、`ui/AppRoot.kt`、`ui/TvboxPanes.kt`、`ui/ModePickerTest.kt`、`ui/TvNavigationAndModalTest.kt`。

### 系统输入与本地构建

搜索和文本字段调用系统文本键盘；TV 搜索框按确认键唤起电视系统输入法、语音输入或外接蓝牙键盘输入中文，聚焦输入框时可打印按键直达输入框而非被快捷键截获（`MainActivity.kt`、`ui/Panes.kt`）。订阅地址使用 URI 键盘。原 T9 输入面板移除，`ui/SearchInitials.kt` 保留首字母检索。TV 界面所有按钮与状态图标统一由 `ui/theme/Glyph.kt` 矢量绘制或纯文本表达，避免老旧 Android TV 字体缺字方框，由 `OldTvGlyphsTest` 静态校验。TV 片库切换分类时保留筛选行和当前焦点，展开筛选后遥控器上下键按筛选行步进（`ui/BrowsePanes.kt`、`ui/AppViewModel.kt`）。

Gradle 按需编译 Go 核心，NDK 路径经 Gradle Provider 延迟解析并在实际执行 `buildTvCore*` 时校验，使纯 JVM 单测不依赖 NDK；`minSdk` 固定为 23 并移除 `-Papi22=true` 与 `armeabi-v7a` 旧构建分支，调试包默认生成 `arm64-v8a` 与 `x86_64` 内核，本地开发可传 `-PdevAbi=arm64-v8a`（或 `android.injected.build.abi`）单编目标架构，发布包只保留 `arm64-v8a`。`build.gradle.kts` 启用 `localeFilters`（`zh`/`zh-rCN`）并排除打包元数据（`DebugProbesKt.bin`、`META-INF/*.version`、`kotlin_builtins` 等），移除了旧伴侣扫码专用的 CameraX 依赖以及 `CAMERA`/`CHANGE_WIFI_MULTICAST_STATE` 权限，`res/` 位图图标与横幅转为无损 WebP 并移除空的 `values-en/`，`go-core.gradle.kts` 排除 `internal/app/**`。`tv/android/app/compose-stability.conf` 显式列出核心不可变数据模型与 `JsonObject` 的 Compose 稳定性（排除 `CoreClient` 等可变运行时对象）；`network_security_config.xml` 仅在 `<debug-overrides>` 信任用户安装证书，正式包只信任系统根证书；`DecoderSizeSupport.kt` 在真机缓存编解码器列表以减少主线程 Binder 查询，诊断弹窗在后台线程采集编解码器信息；`MainActivity.kt` 与 `ui/AppRoot.kt` 将窗口副作用、画中画参数更新（非 eligible 时跳过冗余 IPC）、Toast 与定时到期浮层拆入子可组合项隔离根重组，移除了冗余 `MyDouyinTvTheme` 嵌套与死浅色分支；`PhoneArtwork.kt` 缓存渐变 `Brush`、移除重复淡入状态并在低内存设备限制 `480×480` 解码；`PlaybackController` 与 `AudioPlaybackService` 共享同一 `CoreBitmapLoader` 缓存，`PhoneFeedPlayerPool` 复用 `buildMediaSource`，TV 端跳过不显示的 `liveChatItems` 列表维护，`PlaybackDiagnostics` 在采样时仅记录原始字段、导出报告时延迟格式化；睡眠定时器（`SleepTimer.kt`）、进度轮询、弹幕层（`PlayerScreens.kt`、`Danmaku.kt`）与卡片/列表均收敛了高频重组、空转帧循环和重复解析，低内存设备 ExoPlayer 严格执行 16 MiB 缓冲上限且预热池释放前显式解绑 Surface，`ApkInstall.start` 在 IO 线程预先暂存外置安装副本。Android 单元测试启用并发分叉（`maxParallelForks` 2–4、`forkEvery = 30`、`maxHeapSize = "1536m"`），并通过 `ui/ComposeTestFast.kt`（`runMain`/`idleMain`/`awaitMain`）、无副作用 `startRuntime` 与非 SDK 敏感测试单 SDK（`sdk = [35]`）统一，避免 Robolectric 空根 2 秒等待与多 SDK 沙箱开销。Bash 打包和发布工作流仍使用各自预编译核心。

主要文件有 `ui/SystemInputField.kt`、`tv/android/app/src/main/AndroidManifest.xml`、`tv/android/app/build.gradle.kts`、`tv/android/app/go-core.gradle.kts`、`scripts/build-tv-debug.ps1`、`scripts/build-android-tv.sh`。

## 部署、仓库文件与自动化

仓库只维护当前客户端和部署所需的文件，不包含独立 Linux 桌面端、iOS/Mac Catalyst 客户端、浏览器端、多端同步服务端或依赖历史仓库的社区流程。

- 发布范围以 Windows x64、macOS arm64 与 Android TV arm64-v8a 为准，正式发布由 `.github/workflows/release.yml` 直接推送至 GitHub Releases。桌面端 Linux GStreamer 播放后端（`internal/media/gst_linux.go` 等）、Linux KDE 窗口按钮补丁与 Linux unidbg 在线修复器均已删除，`internal/media/desktop_stub_linux.go` 提供最小编译桩以保障 `ubuntu-latest` CI 正常执行 `go vet` 与短测试。
- README 和 `AGENTS.md` 维护当前构建、行为与验证约定；`CHANGELOG.md` 仅保留 JuStream `0.1.0` 起的发布记录；`docs/index.html`、`ROADMAP.md` 和 `PROGRESS.md` 均以 JuStream 当前状态为准。
- `.github/workflows/pr-check.yml` 只执行产品验证：监听与品牌约定、`go vet ./...`、Go 短测试（含 `./cmd/sourceaudit`）、打包脚本检查、Windows 测试、Android 单元/界面测试和调试包双 ABI（`arm64-v8a` + `x86_64`）校验；`.github/workflows/release.yml` 锁定与 `pr-check.yml` 一致的 Android SDK/NDK 版本并在保留最新 5 个正式版本时排除预发布标签。旧仓库的 PR 模板配额、议题分类和贡献者规则已删除。
- 桌面端与 Android 的反馈按钮不再依赖已删除的议题模板，统一通过 GitHub `title` / `body` 参数预填问题描述、运行环境和经过长度限制的诊断信息。
- `.github/workflows/source-audit.yml` 每周及手动触发内置源与懂片帝线路体检，报告作为 Actions artifact 保存，不向公共站点发布。

## 安全与验证工具

### 封面请求与直播延迟

`internal/core/image.go` 使用地址校验、重定向检查和直连地址绑定，不包含海外代理分流，超限图片直接返回错误并附带 `X-Content-Type-Options: nosniff`，并对 HEIC→JPEG 软解施加并发上限（2 路）、同图 singleflight 合并（`defer` 保障异常释放）与有界内存缓存（Android 按 `GOMEMLIMIT=96MiB` 缩减并接入 `Core.Trim()`）。`internal/media/proxy_cache.go` 使用 `sync.Pool` 复用固定 256 KiB 分块缓冲实现原地合并并校验 206 响应的 `Content-Range`/`Content-Encoding`，`internal/media/cenc.go` 与 `sidx.go` 对 MP4/CENC 样本数施加安全上限、跳过 `styp` 解析分段 `moof` 并拆分 `scanMu` 避免网络 Range 拉取阻塞解密读锁，`internal/media/proxy.go` 与 `dash.go` 复用池化拷贝缓冲、阻止公网源经单行跳转、30x 重定向或 DASH `<BaseURL>` 访问私有地址并剥离跨站敏感头，音频子分片拉取采用脱离单请求取消的 singleflight 去重，`internal/media/ts_live.go` 与 `flv.go` 为直播 PES 与等待队列加上界并在路由关闭时中止扫描，`internal/bili/wbi.go` 对 `ensureBuvid`/`ensureWBI` 采用可响应 `ctx.Done()` 的单飞刷新。用 `go test -short ./internal/core -run "Image|Cover"`、`go test -short ./internal/media ./internal/bili` 和 Android 调试包构建核对。直播延迟的 `Live.DelayBuffering` 单独放在 `internal/media/live_delay_desktop.go`，避免 Android 核心引用桌面播放器。

### 动态监听限制

Go 测试中的动态监听统一经 `internal/listener`，绑定前拒绝非回环地址和组播。静态检查覆盖间接调用的业务代码。不阻止客户端出站请求，也不更改防火墙。

主要文件有 `internal/listener/listener.go`、`internal/listener/listener_test.go`、`scripts/test-safe.ps1`、`justream_policy_test.go`。

### 本地检查与回归注意事项

以下用例记录当前测试环境中的必要约定。

- `internal/app/live_delay_test.go` 直接进入直播模式，不依赖频道序号。`hg_categories_test.go` 兼容红果已是默认模式的情况。Android 直播评论和 B 站详情测试先退出全屏，触控设置测试按共享设置列表和触控菜单操作。

- `internal/app/bili_515_517_test.go` 让弹幕与渲染使用同一测试时钟，并等到弹幕加载完成再断言位置。
- `hg_discover_fill_test.go` 按本地按需加载行为先加载三个发现页签，再验证竞态刷新。`newHGTestApp` 从 B 站测试夹具开始，使测试切到红果时执行完整的进入流程；离开红果会取消延迟搜索联想并清空暂存结果。
- `internal/app/mode_search_test.go` 验证在搜索输入中按频道快捷键切到 B 站或人人时保留搜索文字；顶层分组快捷键只覆盖保留的 4 组频道。
- `internal/core/author_comments_test.go` 保留已启用模式的创作者主页测试；`internal/core/mode_renren_test.go` 仅保留人人详情与评论回复测试；Android `ui/PhoneRedesignUiTest.kt` 断言代理设置项不显示。
- `internal/app/live_hub_grid.go` 的 `liveTopBar` 不对左侧分组套用 `topLeftMax`，避免 Windows 窄窗下工具栏与订阅栏开关按钮重叠。
- `internal/app/settings_backup_test.go` 和 `ui/AppUpdateTest.kt` 兼容 Windows 路径。`ui/AppUpdateRobolectricTest.kt` 与 `ui/AppUpdateHyperOs1260Test.kt` 在 Windows 主机上跳过 Android API 24 及以上无法处理宿主路径的 FileProvider 用例。
- `internal/core` 的 `Start` 在 Windows 上同时把 `APPDATA` 与 `LOCALAPPDATA` 指向传入的 `dataDir` 与 `cacheDir`，避免核心端到端测试通过 `os.UserConfigDir` 写入真实用户配置；用 `TestStartRedirectsWindowsUserDirs` 核对。
- `internal/app/bili_dock_test.go` 核对 B 站侧栏显隐与排序；退役抖音相关设置与页签测试不恢复，保留的频道测试只断言当前 5 个频道及其可访问入口。
- `internal/media/wininet_windows_test.go` 用 `InternetQueryOptionA` 读取代理并验证清除进程覆盖后恢复系统值，适配 Windows 11 26H2 的 WinINet 行为；对应实现在 `internal/media/wininet_windows.go` 恢复系统代理选项。

`scripts/test-safe.ps1` 先检查监听代码与 JuStream 约定，通过后执行 Go 短测试。`-Fast` 跳过已标记的慢速 UI 测试，`-CheckOnly` 只预检，`-Android` 继续离线运行 Android 测试并构建双 ABI 调试包。发布前回归需确认品牌、更新仓库、发布目标、频道顺序及菜单行为。Android 核对红果 60% 预加载、连续切集和恢复。弹幕压力测试用 12 小时媒体时间检查保留条目数，真机内存需另行测量。

主要文件有 `scripts/test-safe.ps1`、`justream_policy_test.go`、`ui/HongguoPreloadTest.kt`、`player/DanmakuWindowTest.kt`。

### 片源体检与抽检工具

桌面端 MyTV 设置提供「片源体检」：可手动检测当前订阅全部可查询站点，也可开启启动时自动体检（默认关闭，至少间隔 6 小时）。体检记录可用性、延迟、分类数和首页元数据中的疑似广告提示；默认在至少一个站点可用时隐藏失效站点，隐藏项不参与自动搜索但仍在片源管理中可手动选择。所有失败时不会清空现有片源。启用「恢复隐藏片源」可一键清除隐藏列表；当前站点被隐藏且界面空闲时会切到最快可用站点，菜单、弹窗、设置或播放打开时延后处理。结果写入 `tvbox-state.json`，核对 `internal/app/tv_state.go`、`internal/app/tv_ui.go` 和 `internal/tvbox/probe.go`。

`cmd/sourceaudit` 复用同一体检逻辑检查全部 CineFlow 内置源（同时支持 `JUSTREAM_CINEFLOW_SITES_URL`），输出 `builtin-sources.json` 与 `builtin-sources.md`。`scripts/dongpian_source_audit.py` 默认先调用该命令，再抽样检测懂片帝各第三方直连源的 m3u8 可用性、SSL 状态、AES-128 加密、`#EXT-X-DISCONTINUITY` 插播断点及视频帧广告/水印；内置源结果会合并到 `report.json` 和 `report.md`。可用 `--skip-builtin` 只跑懂片帝，`--no-frames` 跳过本地视频抽帧和拼图。

核对方法：运行 `go run ./cmd/sourceaudit`，以及 `python -X utf8 scripts/dongpian_source_audit.py --no-frames`。默认输出位于 `.gitignore` 忽略的 `build.noindex/source-audit` 与 `build.noindex/dongpian-audit`。`.github/workflows/source-audit.yml` 每周自动运行 `--no-frames` 版本并保存 artifact。
