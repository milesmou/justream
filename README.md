<div align="center">

<img src="docs/app-icon.png" width="96" height="96" alt="聚合视频 (JuStream) 应用图标">

# 聚合视频 · JuStream

![Upstream Baseline](https://img.shields.io/badge/Upstream%20Baseline-MyDouyin%20v0.3.12-6366f1?style=flat-square) ![Windows x64](https://img.shields.io/badge/Windows-x64%20Single--File-0078d4?style=flat-square) ![macOS arm64](https://img.shields.io/badge/macOS-arm64-111827?style=flat-square) ![Android TV arm64-v8a](https://img.shields.io/badge/Android%20TV-arm64--v8a%20APK-3ddc84?style=flat-square) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

</div>

## 上游基线

- **上游仓库**：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)
- **对齐基线版本**：`v0.3.12`（commit [`1beb0ff`](https://github.com/margbug01/MyDouyin/commit/1beb0ff84a6588213b4d0a1ac520aaf85f7692e8)，2026-12-13，选择性合入）
- **最近同步**：合入 [MyDouyin v0.3.12](https://github.com/margbug01/MyDouyin/releases/tag/v0.3.12) 的侧栏全局自动隐藏（`关闭 / 仅播放 / 始终`）与 B 站动态页独立卡片密度，MyBili 番剧影视排序筛选、默认最高音质上限与单视频音轨切换、桌面端「我的」收藏合集与订阅浏览连播、评论图片按窗口隔离与一键回到开头，MyLive 独立窗口无缝弹出/收回、账号切换同步刷新、首帧缓冲与解码降级、FLV 时钟跳变对齐、断流重连与 6 秒无分片诊断，Windows WebView2 配置目录冲突规避，核心红果分集评论、抖音关注入口与本机登录态修复。Android 合入触屏默认横竖屏偏好、TV 播放右上角时间显示、HEIF 解码实测与红果封面 JPEG 回退及取消更新下载协程取消异常修复。同步相关翻译与测试。
- **同步范围**：JuStream 已下线 TikTok 和 YouTube 且仅使用直连，跳过海外网页代理（`overseas_web*`）、YouTube 登录验证提示与签名恢复（`yt_*`）、YouTube 混音播放列表、YouTube BotGuard/SABR 签名与响度接入，以及 TV 设置中的代理入口。保留本地品牌、版本、发布与更新配置、频道顺序、固定窄栏、播放布局、懂片帝源分级过滤、TV 遥控器按键映射与测试监听限制。预取复用与解码恢复沿用本地队列和每集两次的恢复上限。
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
