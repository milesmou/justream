# JuStream

Go desktop + Android TV client (`internal/core`, `tv/android`). Verify with `go test -short . ./internal/...`; desktop builds use `go build .`, and Android builds live in `tv/android`.

桌面、手机、平板和 TV 均沿用本仓库的 UI 设计，保留现有布局、视觉样式、导航和交互。改动 UI 或播放行为时同步更新对应测试，并运行受影响平台的构建与测试。

在 `docs/local-changes.md` 统一维护「功能与架构记录」，README 保留入口。新增、调整或撤销行为时，在同一次提交中更新对应模块的行为、关键路径和核对方法，只记录当前仍然生效的实现。

数据目录 `Douyin/`、`MYDOUYIN_*` 环境变量、`mydouyin-companion` 二进制/容器名、WebDAV 兼容文件名与既有媒体路径属于升级兼容接口，品牌文案调整不要顺手更名。发布、版本与更新源统一使用 `milesmou/JuStream`。
