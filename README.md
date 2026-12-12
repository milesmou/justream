<div align="center">

<img src="docs/app-icon.png" width="96" height="96" alt="聚合视频 (JuStream) 应用图标">

# 聚合视频 · JuStream

![Upstream Baseline](https://img.shields.io/badge/Upstream%20Baseline-MyDouyin%20v0.3.9-6366f1?style=flat-square) ![Windows x64](https://img.shields.io/badge/Windows-x64%20Single--File-0078d4?style=flat-square) ![macOS arm64](https://img.shields.io/badge/macOS-arm64-111827?style=flat-square) ![Android TV arm64-v8a](https://img.shields.io/badge/Android%20TV-arm64--v8a%20APK-3ddc84?style=flat-square) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

</div>

## 上游基线

- **上游仓库**：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)
- **对齐基线版本**：`v0.3.9`（commit [`71d685c`](https://github.com/margbug01/MyDouyin/commit/71d685ce2ec0c1370d369e975d4aea34804e2f7e)，2026-12-12，选择性合入）
- **最近同步**：合入 [MyDouyin v0.3.9](https://github.com/margbug01/MyDouyin/releases/tag/v0.3.9) 的抖音私信文字、表情、图片、视频和文件发送及验证后重发，抖音历史连播与原生评论、回复、收藏夹，Windows 分轨音画同步、快进和倍速恢复，B 站直播选流与断线换线、动态追番和独立窗口尺寸记忆，番茄云进度与滚轮、点击、滑动翻页，MyTV 与红果外部播放器连播，TVBox 网盘原画回退，Android TV 搜索验证重试与公开作品，以及桌面回到顶部、画中画点击拖动和隐身修复。
- **同步范围**：TikTok 已从 JuStream 下线，省略其历史连播和平台入口改动；YouTube 随平台下线，相关回到顶部测试跳过。Windows 保留嵌入侧栏，回到顶部按钮适配到侧栏底部并预留空间。继续保留直连网络、品牌与更新配置、独立频道卡片、播放页侧栏规则、红果预缓冲、发行平台和版本配置。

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

## 本仓库改动记录

- **品牌与图标**：中文名改为 **聚合视频（JuStream）**，Windows 可执行文件命名为 `JuStream.exe`。重设计桌面端、托盘与 Android TV 应用图标及电视横幅，各内容模式保留独立图标。
- **打包目标精简**：仅打包发布 **Windows x64 单文件版**（`go tool mygo build -skip-installer`）、**macOS `arm64`**（`go tool mygo build -platform darwin/arm64 -skip-dmg`）与 **Android TV `arm64-v8a` 单包**，均通过 GitHub Actions 手动触发工作流（`.github/workflows/release.yml`）打包并发布到 GitHub Releases。
- **更新检测源切换**：Windows 与 Android TV 从本仓库 GitHub Releases（`milesmou/JuStream`）检查并下载更新，依次尝试 `gh-proxy.com`、`ghproxy.net` 和 GitHub 直连。每条线路最多等待响应头 3 秒。
- **内容模式**：Windows 与 Android TV 已下线 YouTube 和 TikTok，默认打开第一个频道（红果），旧的或已下线的启动模式设置会回退到首个可见频道。
- **移除代理功能**：移除桌面端、Android TV、手机扫码助手、伴侣服务端及底层 `netproxy` 的所有网络代理配置、系统代理读取与代理回退逻辑，全部网络请求改为直连（保留 GitHub Releases 更新镜像与本地媒体流转发）。
- **Windows 导航栏**：左侧导航嵌入页面，使用固定宽度的窄栏，图标下方显示菜单名称。「下载列表」统一简写为「下载」，移除红果与抖音的「引力场」入口（红果默认进入「发现」，抖音默认进入「精选」）。视频网格滚动后，回到顶部按钮固定显示在嵌入侧栏底部，并预留空间避免遮挡菜单。
- **Windows 频道切换**：移除播放时由鼠标停在窗口左边缘触发的频道浮窗。左上角模式菜单改为每频道一张独立卡片，按每行 3 张九宫格排布（不合并分组），主页模式菜单和频道设置统一使用短名，默认顺序为红果、B站、人人、懂片帝、TV、抖音、番茄、聚合直播、喜马拉雅。
- **Windows 红果选季与选集**：选季每组最多 10 季，季按钮与集按钮样式一致。播放页的选季、选集列表居中排列，中间的横线与列表等宽。
- **红果预缓冲**：桌面端播放至 60% 时提前打开下一集解码器并暂停在首帧，Android TV 在 60% 时通过 ExoPlayer 队列预缓冲下一集，详情页预解析、下一集预加载与手动选集复用同一请求。核心优先保留播放中的会话，红果历史按顺序写入本地，云端异步上传同一剧集的最新进度。
- **Android TV 播放恢复**：点播发生网络故障时最多等待 60 秒，恢复后从原进度继续。支持尝试备用线路和重建解码器，每集最多自动恢复两次，之后可按确定键或点击重试。低内存设备限制封面解码尺寸和预加载数量，弹幕按播放窗口清理。
- **Android TV 播放诊断**：在「设置 → 通用与播放 → 播放恢复与诊断」中可开启自动降画质和诊断浮层，两项默认关闭。诊断只分享最近一次采样的播放参数、性能计数和内存用量，不包含播放地址、标题、账号或请求头。
- **桌面播放布局**：红果、B 站、人人、TVBox 及插件等视频播放页隐藏左侧栏目并保持画面居中，返回列表页恢复侧栏。
- **桌面懂片帝线路**：合并播放地址相同的线路，给同名的不同线路编号。自动选线并行探测多个候选，线路菜单集中在播放器控制栏，选择线路和加载视频时显示各自的加载状态。
- **红果 API 多节点并发竞速与优选**：在 `internal/hg` 传输层为红果栏目列表、筛选、搜索、详情等只读 GET 请求启用每轮最多 3 个节点并行竞速，首个健康响应返回后立即取消其余在途请求，并结合失败 90 秒冷却与 EWMA 耗时记忆动态优选节点（POST 注册请求保持顺序故障切换）；桌面端与 Android TV 共享生效。
- **Android TV 导航与焦点**：侧栏固定为窄栏，通用菜单使用图标加文字，各频道栏目直接显示大字。修复触屏设备使用遥控器或方向键时的焦点显示，模式切换面板使用独立频道卡片（不合并分组）、按本仓库频道顺序展示、移除顶部标题文字并将卡片居中排布。TVBox 支持一键添加内置 CineFlow 源。
- **Android TV 输入**：搜索和文本字段使用系统文本键盘，订阅与电脑地址使用 URI 键盘，配对码使用数字键盘。保留手机扫码输入。
- **Android 版本**：包名为 `com.tv.justream`，版本名从 `0.1.0` 开始。GitHub Actions 正式打包使用 `100000 + github.run_number` 自动递增 `versionCode`（本地构建可通过 `-PversionCode=<数字>` 指定）。
