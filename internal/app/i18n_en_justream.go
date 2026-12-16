package app

// enTextJuStream keeps JuStream's local wording and channel choices while the
// upstream tables stay split by domain.
var enTextJuStream = map[string]string{
	"%+d秒":    "%+d s",
	"播放时钟":    "Local time",
	"此平台已不支持": "This platform is no longer supported",
	"已在下载列表中": "Already in Downloads",
	"已在下载队列中": "Already in the download queue",
	"下载列表":    "Downloads",
	"%d-%d季":  "Seasons %d-%d",

	"聚合视频":      "JuStream",
	"聚合视频小窗":    "JuStream mini player",
	"打开聚合视频":    "Open JuStream",
	"退出聚合视频":    "Quit JuStream",
	"确定退出聚合视频？": "Quit JuStream?",
	"发送到客厅电视":   "Send to living room TV",
	"局域网同步订阅、登录与观看记录至电视版":                     "Sync subscriptions, logins, and watch history to JuStream on your TV over the local network",
	"让同一局域网的聚合视频电视版同步这台电脑的订阅、登录和观看记录，并代算抖音签名": "Lets TVs running JuStream on the same local network sync this computer's subscriptions, sign-ins and watch history, and computes Douyin signatures for them",

	"副":     "Side",
	"去看看双星": "Go to Twin stars",
	"搜剧":    "Find dramas",
	"顺序和显示用于左上角的模式菜单和「循环切换模式」快捷键，至少保留一个频道":                "Order and visibility apply to the mode menu at top left and the Cycle modes shortcut. Keep at least one channel",
	"切换红果短剧 / 视频社区 / 影视剧集 / 短视频 / 阅读听书 / 聚合直播（同组再按切换子频道）": "Switch Hongguo Dramas / Video / Movies & TV / Short Video / Read & Audio / Live (press again to cycle within group)",
	"切换抖音 / 红果短剧 / 哔哩哔哩 / 人人视频 / MyTV / 番茄小说 / 聚合直播":      "Switch to Douyin / Hongguo Dramas / Bilibili / Renren Video / MyTV / Fanqie Novel / MyLive",
	"切换到其他程序时的播放行为（小窗仅抖音、TikTok、红果与 B 站支持）":               "Playback behavior when switching to another app (mini player supported on Douyin, TikTok, Hongguo, and Bilibili)",
	"切换到其他程序时的播放行为（小窗仅抖音、红果与 B 站支持）":                      "Playback behavior when switching away (PiP for Douyin, Hongguo & Bilibili)",

	"允许含水印广告的源": "Allow watermark-ad sources",
	"片源与广告过滤":   "Sources and ad filtering",
	"关闭时隐藏已知带硬编码博彩水印的第三方线路；开启后作为最后兜底": "Hide third-party lines with hardcoded gambling watermarks when off; keep them as last-resort fallback when on",
	"允许含水印广告的源开关": "Allow watermark-ad sources toggle",
	"对方网站的防火墙拦截了当前网络出口（IP），请切换网络或联系片源站点": "The site's firewall blocked the network address you connect from. Try another network or contact the source site",

	"登录信息、密钥和这台电脑专属的设置不会变。":                             "Sign-in info, keys and settings specific to this computer won't change.",
	"登录信息、密钥和这台电脑专属的设置不会变；番茄书架与自定义书源会按合并方式恢复，不会清空本地记录。": "Sign-in info, keys and settings specific to this computer won't change. Fanqie bookshelf and custom sources are merged without clearing local items.",
	"跨平台导出或导入配置（不含登录信息与密钥）":                             "Export or import settings across platforms (excludes sign-in info and keys)",

	"打开或关闭 TA 的作品":                      "Show or hide their videos",
	"TikTok 与 YouTube 自动加载多语言字幕":        "Automatically load multilingual subtitles for TikTok and YouTube",
	"播放时显示可用的外语字幕":                      "Show available foreign-language subtitles during playback",
	"留空自动检测系统代理，支持 http:// 与 socks5://": "Leave blank to detect the system proxy. Supports http:// and socks5://",

	"语音识别可用，但内置免费翻译连接失败，请检查网络或改用自定义 AI 翻译": "Speech recognition works, but built-in free translation couldn't connect. Check your network or switch to custom AI translation",
	"无法连接%s接口，请检查地址、服务和网络":                 "Can't connect to the %s API. Check the URL, service and network",
}
