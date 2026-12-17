# JuStream 客厅伴侣服务 Docker 与 NAS 部署指南

`mydouyin-companion`（JuStream 客厅伴侣服务）是面向 Linux 服务器、家庭 NAS 与软路由的无头服务端，同时支持 `linux/amd64`（x86_64 NAS / 软路由）与 `linux/arm64`（ARM64 NAS / 树莓派 / 电视盒子）。部署后无需保持 macOS 或 Windows 桌面客户端开机，Android TV 即可 24 小时同步配置、账号登录态、观看历史并调用 TVBox T3 源引擎。二进制、镜像、容器名和环境变量沿用兼容名称，无需因 JuStream 品牌迁移。

## 功能范围与边界

服务端由纯 Go 静态编译二进制与 Eclipse Temurin JRE 21 运行时组成，具体能力边界如下：

- 配置与订阅源同步：集中管理弹幕屏蔽词、TVBox 订阅源列表、当前激活源与 TMDB API Key，配对后自动同步至 Android TV；支持在管理台一键测试订阅源存活延迟与跨站关键词检索命中。
- 多网卡与移动/PC 自适应管理台：自动识别并置顶物理局域网网卡，折叠 Docker / 网桥 / VPN 等虚拟网卡地址；手机端打开管理台优先置顶 6 位电视配对码。
- 动态插件扩展管理：支持在管理台「片源与扩展」页直接通过 `.mdp` / `.zip` / GitHub 地址安装、更新、检测可用性及卸载动态插件，并同步给已配对电视。
- 本地备份与 WebDAV 云端同步：支持导出/导入本地 JSON 备份包，以及配置与 PC 桌面端共用同一目录的 WebDAV 双向同步（合并恢复收藏、书架与订阅源，保留本机管理口令与监听端口）。
- 全平台账号导入与扫码登录：支持哔哩哔哩、喜马拉雅、虎牙直播、斗鱼直播、抖音、番茄小说、红果短剧、人人视频共 8 个平台的 Cookie 或会话导入；哔哩哔哩、喜马拉雅、虎牙直播、斗鱼直播支持网页端直接生成高清二维码扫码登录，可由手机 A 打开管理网页亮出二维码、手机 B 对应 App 扫码完成双手机配合登录。
- 观看历史跨端同步：集中持久化播放记录（`/data/hub.json`），多台 Android TV 之间双向合并续播进度。
- 内置 JRE 21 运行 TVBox T3 源引擎：Docker 镜像预装 Java 21，可启停由本机或管理员预先放置的无头 `companion-service.jar`，供 Android TV 远程调用 Jar 爬虫源。伴侣服务端不提供在线安装，也不回退到任何公共下载源；需要时请从本项目 Release 或自备来源获取引擎包并解压到数据目录。
- OpenAI 兼容 TTS 参数同步：统一维护番茄小说听书的 OpenAI 兼容语音合成接口地址、API Key、模型与音色参数，支持对接 NAS / Docker 自建开源 TTS（如 `edge-tts` OpenAI 代理、`kokoro-fastapi` 等，填写 `http://<NAS-IP>:<端口>/v1`）。
- 浏览器签名能力边界：为保持镜像轻量稳定，容器不捆绑 Chromium 或 WebView 等重型浏览器组件，桌面端的浏览器辅助签名与在线播放平台已移除。Android TV 端使用本机签名与直连解析流程，不影响现有频道播放。

## 快速部署

在 NAS 或 Linux 主机上，从 JuStream 源码目录部署。先创建数据目录并赋权给容器用户，再构建和启动服务：

```bash
mkdir -p data
chown 10001:10001 data
docker compose up -d --build
curl -fsS http://127.0.0.1:43221/healthz
```

更新源码后，再次运行 `docker compose up -d --build`。配置与历史记录保存在 `./data` 中。

如需使用 Go 和 APT 镜像，取消 `docker-compose.yml` 中构建参数的注释，或直接构建镜像：

```bash
docker build \
  --build-arg GOPROXY=https://goproxy.cn,direct \
  --build-arg APT_MIRROR=mirrors.tuna.tsinghua.edu.cn \
  -t mydouyin-companion:latest .
```

若 Linux 主机需要局域网自动发现，可在 `docker-compose.yml` 中启用 `network_mode: host` 并注释掉 `ports:` 段。Docker 桥接网络下也可以手动输入伴侣地址。

在 Linux 主机上直接运行时，可以用 `CGO_ENABLED=0 go build -o mydouyin-companion ./cmd/mydouyin-companion` 构建。启用 TVBox T3 引擎时需要安装 JRE 21，例如使用 `openjdk-21-jre-headless`。引擎默认有 60 秒启动就绪时间；低功耗 NAS 仍报「T3 引擎 … 内未就绪」时，可设置环境变量 `MYDOUYIN_TVBOX_READY_TIMEOUT=120`（秒，也可写 `2m`）。Linux 上引擎会改用 `/dev/urandom` 生成随机数，避免旧内核熵池不足导致 T3 启动卡住。

## 管理员口令获取与设置

Web 管理台（默认端口 `43221`）强制要求管理员口令鉴权，支持以下两种配置方式：

1. 环境变量固定口令（推荐）：在 `docker-compose.yml` 或 NAS 容器环境变量中设置高强度随机口令：

```yaml
environment:
  MYDOUYIN_ADMIN_TOKEN: "替换为你自己的高强度随机口令"
```

2. 自动生成与读取：当 `MYDOUYIN_ADMIN_TOKEN` 为空时，服务首次启动会自动生成 32 位随机十六进制口令，以 `0600` 权限持久化保存在 `/data/admin-token`，同时在启动日志中打印。可通过以下任一命令获取：

```bash
# Docker：查看容器启动日志中的口令提示
docker logs mydouyin-companion

# Docker：直接读取持久化目录中的口令文件
cat ./data/admin-token
# 使用命名卷时：
docker exec mydouyin-companion cat /data/admin-token

```

获取口令后，在同一局域网用电脑或手机浏览器访问 `http://NAS_IP:43221`，输入口令即可登录管理台。

## 端口分工与安全建议

服务将「电视伴侣通信端口」与「Web 管理后台端口」严格物理分离，请按以下规则规划网络与防火墙：

| 端口与协议 | 环境变量 | 用途 | 暴露范围建议 |
| :--- | :--- | :--- | :--- |
| `43220/tcp` | `MYDOUYIN_COMPANION_PORT` | Android TV 伴侣配对、同步与引擎代理（X25519 密钥协商 + HMAC 签名 + AES-GCM 加密） | 局域网开放；异地电视连接时可单独在路由器做端口转发 |
| `43219/udp` | 固定协议端口 | 局域网 UDP 广播与单播探测响应 | 仅限局域网，无需也不应转发至公网 |
| `43221/tcp` | `MYDOUYIN_ADMIN_ADDR` | Web 管理界面、`/admin/api/*` 管理接口与 `/healthz` 健康检查 | 仅限受信任局域网或本机回环，严禁直接暴露到公网 WAN |

安全加固准则：

- 异地访问只转 `43220/tcp`：如需在父母家或异地电视连接家中 NAS 伴侣，路由器端口映射**只转发 `43220/tcp`**，切勿将 `43221/tcp` 映射至公网。
- 反向代理回环绑定：若通过本机 Nginx / Caddy / Lucky 反向代理访问管理台，请将 `docker-compose.yml` 中的管理端口改为 `"127.0.0.1:43221:43221/tcp"`，避免局域网明文直连。
- 异地运维推荐组网：如需在外网管理账号或扫码更新 Cookie，建议通过 Tailscale、ZeroTier 或 WireGuard 虚拟局域网访问 `http://虚拟内网IP:43221`。

## Android TV 配对步骤

1. 打开浏览器访问 `http://NAS_IP:43221` 并使用管理员口令登录。
2. 在默认打开的 **伴侣配对** 标签页中，确认当前 6 位数字配对码（单次有效，有效期 5 分钟；若已过期点击 **生成新配对码**）。
3. 根据你的网络模式，在 Android TV 端完成连接：
   - 同网段自动发现（适用于 Linux `network_mode: host`、二进制直装或无网桥隔离环境）：打开 Android TV 端应用，进入 **设置 -> 客厅伴侣**，在自动发现列表中选择 `JuStream NAS`（或你设置的 `MYDOUYIN_SERVER_NAME`），输入 6 位配对码完成绑定。
   - 跨网段或 Docker 默认桥接模式（推荐通用方式）：打开 Android TV 端应用，进入 **设置 -> 客厅伴侣 -> 手动输入地址**，地址栏填写 `NAS_IP:43220`（将 `NAS_IP` 替换为 NAS 的实际局域网 IP 或异地域名/公网 IP，注意端口是 `43220` 而非 `43221`），再输入管理台上的 6 位配对码即可完成配对。
4. 配对成功后，管理台 **伴侣配对** 页会显示已绑定电视设备名称与在线状态，后续在管理台导入的平台 Cookie、添加的 TVBox 订阅源与修改的TTS 配置都会自动同步至电视端。

### 局域网 IPTV 订阅

登录管理台，在「片源与扩展 → IPTV 直播订阅」选择列表，把完整链接粘贴到支持 M3U 的播放器。请用播放设备能访问的局域网地址打开管理台。订阅链接和频道链接各自带有访问签名，持有链接的人可以读取对应内容。每种列表使用独立签名。从旧的共用签名版本升级后，请重新复制所有订阅地址。签名密钥单独保存在数据目录的 `iptv-signing-key` 文件中。停止服务后删除此文件再启动可撤销所有旧链接。更换管理口令不会撤销链接。

直连时频道链接沿用请求协议。若 HTTPS 由反向代理终止，请设置 `MYDOUYIN_IPTV_BASE_URL=https://tv.example.org`（仅 HTTPS 源，可含端口），并将 /iptv/ 转发到伴侣。不会信任客户端提供的转发头。

- 全部直播包含自选频道、伴侣已同步的直播收藏、抖音、哔哩哔哩、虎牙和斗鱼的热门推荐。四个平台均可单独订阅。登录抖音或哔哩哔哩后还会加入对应账号正在直播的关注。虎牙和斗鱼暂不自动同步平台关注。
- 自选与关注列表省去热门推荐。自选频道每行填写平台、房间号和可选名称，例如 `douyin 123456 主播名称`。支持 `douyin`、`bilibili`、`huya` 和 `douyu`。
- 播放器刷新订阅时请求频道列表。伴侣按需缓存一分钟，保存自选频道会使缓存失效。自选房间下播时仍可出现在列表里。
- 切台时抖音和虎牙优先使用 HLS，播放器跟随 HTTP 302 访问上游。哔哩哔哩和斗鱼有 FLV 时由伴侣转发，不转码，会占用 NAS 的上下行带宽。哔哩哔哩回退到 HLS 时附带 VLC 来源选项。部分播放器不支持 FLV。需要特定请求头或已下播的房间可能无法播放。

### Xtream Codes 直播

在伴侣管理页「片源与扩展 → Xtream Server」启用并查看独立播放密码。选择播放器的 Xtream Codes 登录方式，填入管理页显示的服务器地址（含端口）、用户名和密码，选择 MPEG-TS。默认关闭，关闭或重置后旧密码失效。默认账号有权访问全部直播和已同步的关注，勿与他人共享。密码随播放路径或查询参数发送，请使用可信网络或 HTTPS，并避免记录带凭据的访问日志。

- 复用管理端口和频道源，直接调用直播解析与流复制，不依赖 Plex 或调谐器监听端口。需要在 PATH 中提供 FFmpeg，容器可将兼容的静态二进制文件只读挂载至 `/usr/local/bin/ffmpeg`。仅支持允许的 CDN 上的 FLV 和未加密的 MPEG-TS HLS 媒体列表。
- 提供 /player_api.php（认证、分类、直播列表、短节目单）、/xmltv.php、/get.php 和 /live/{用户名}/{播放密码}/{频道ID}.ts。仅提供直播，暂不支持回看、点播和剧集。
- 推荐分为 Douyin、Bilibili、Huya、Douyu，关注和自选单独归类。按房间标识生成频道 ID，刷新列表后仍可尝试打开过去 12 小时内列出的房间，服务重启后重新加载。过期、下播或上游拒绝时请刷新频道。最多两路并发。
