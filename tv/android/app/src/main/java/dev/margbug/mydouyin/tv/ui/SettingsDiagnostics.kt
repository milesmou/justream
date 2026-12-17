package dev.margbug.mydouyin.tv.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.os.Build
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.BuildConfig
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.Health
import dev.margbug.mydouyin.tv.image.CoverImages
import dev.margbug.mydouyin.tv.player.PlaybackController
import java.net.URI
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

private fun formatMb(bytes: Long): String = "%.1f MB".format(bytes / 1048576.0)

internal fun formatCacheSize(bytes: Long): String = when {
    bytes <= 0L -> "0 KB"
    bytes < 1024L * 1024L -> "${(bytes + 1023L) / 1024L} KB"
    else -> formatMb(bytes)
}

internal class SettingsMaintenance(private val context: Context) {
    var health by mutableStateOf<Health?>(null)
    var probed by mutableStateOf(false)
    var resetting by mutableStateOf(false)
    var cacheBytes by mutableStateOf<Long?>(null)
    var clearing by mutableStateOf(false)

    suspend fun probe(client: CoreClient?) {
        health = client?.let { runCatching { it.health() }.getOrNull() }
        probed = true
    }

    suspend fun measureCache() {
        cacheBytes = withContext(Dispatchers.IO) {
            runCatching { CoverImages.diskCacheSizeBytes(context) }.getOrDefault(0L)
        }
    }

    suspend fun clearCache() {
        clearing = true
        withContext(Dispatchers.IO) { runCatching { CoverImages.clearCache(context) } }
        measureCache()
        clearing = false
    }

    val cacheLabel: String
        get() = when {
            clearing -> "清理中…"
            cacheBytes == null -> "计算中…"
            else -> formatCacheSize(cacheBytes ?: 0L)
        }
}

internal fun coreBridgeSummary(
    core: CoreUi,
    apiBaseUrl: String?,
    health: Health?,
    probed: Boolean,
): String = when (core) {
    CoreUi.Ready -> {
        val host = apiBaseUrl?.let { runCatching { URI(it) }.getOrNull() }?.let { "${it.host}:${it.port}" } ?: "本机"
        when {
            health == null && !probed -> "检测中… · $host"
            health?.ok == true -> "运行中 · $host" + health.version.takeIf { it.isNotEmpty() }?.let { " · v$it" }.orEmpty()
            else -> "无响应 · $host"
        }
    }
    CoreUi.Starting -> "启动中…"
    is CoreUi.Missing -> "未找到内核：${core.reason}"
    is CoreUi.Failed -> "启动失败：${core.message}"
    is CoreUi.Crashed -> "上次启动崩溃"
}

internal fun copyToClipboard(context: Context, text: String): Boolean = runCatching {
    val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    clipboard.setPrimaryClip(ClipData.newPlainText("JuStream 诊断信息", text))
}.isSuccess

private fun onOff(value: Boolean) = if (value) "开" else "关"

private fun formatPct(value: Float) = "${(value * 100).toInt()}%"

private fun playbackSpeedLabel(speed: Float) = "${PlaybackController.normalizeDefaultSpeed(speed)}x"

internal fun settingsDiagnosticsReport(
    vm: AppViewModel,
    coreSummary: String,
    health: Health?,
    cacheLabel: String,
): String {
    val settings = vm.settings
    val all = ModeGroup.allModes()
    val visible = all.count { it !in vm.hiddenModes }
    val signedIn = vm.modes.filter { vm.isSignedIn(it.id) }.joinToString(", ") { it.id.id }.ifEmpty { "无" }
    val companion = vm.companion
    val peer = when {
        companion.paired -> {
            "${companion.peerName} (${companion.host}:${companion.port}, " +
                "${if (companion.online) "在线" else "离线"}, ${companion.lastSyncAt.ifEmpty { "未同步" }})"
        }
        else -> "未配对"
    }
    return """
        [JuStream 诊断信息]
        版本: ${BuildConfig.VERSION_NAME}
        内核桥接: $coreSummary
        内核接口: ${vm.client?.endpoint?.apiBaseUrl ?: "无"} | 伴侣在线: ${if (health?.companionOnline == true) "是" else "否"}
        图片缓存: $cacheLabel
        运行环境: Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT}) · ${Build.MANUFACTURER} ${Build.MODEL}
        竖屏氛围光: ${onOff(!settings.oledPureBlack)} | 屏幕方向: ${vm.touchOrientation.label}
        当前平台: ${vm.modeInfo().label} (${vm.mode.id}) | 默认启动: ${vm.modeInfo(settings.defaultMode).label}
        平台可见: $visible/${all.size} | 新增默认隐藏: ${if (settings.newModesDisabled) "是" else "否"}
        播放偏好: ${playbackSpeedLabel(settings.defaultSpeed)} | 连播:${onOff(settings.autoplayNext)} | 跳片头:${onOff(settings.skipIntroOutro)} | 响度均衡:${onOff(settings.loudnessNorm)}
        弹幕字幕: 弹幕${onOff(settings.danmakuEnabled)}(密度${formatPct(settings.danmakuDensity)}/字号${formatPct(settings.danmakuFontScale)}/透明${formatPct(settings.danmakuOpacity)}/区域${formatPct(settings.danmakuArea)}/屏蔽${settings.danmakuBlock.size}) | 字幕${onOff(settings.subtitlesEnabled)}(双语:${onOff(settings.subtitlesBilingual)})
        网络: 直连 | T3 DEX:${onOff(settings.tvboxLocalT3)}
        已登录平台: $signedIn
        活跃伴侣: $peer
    """.trimIndent()
}
