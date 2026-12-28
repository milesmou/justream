package dev.margbug.mydouyin.tv.player

import androidx.compose.runtime.Composable
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.SleepTimerState
import dev.margbug.mydouyin.tv.ui.formatTime
import dev.margbug.mydouyin.tv.ui.sleepTimerButtonLabel

/**
 * Shared read-only HUD view state consumed by both TV and touch players so titles, active quality/route
 * badges, speed labels, sleep badges, and option availability stay consistent across form factors.
 */
data class PlayerHudModel(
    val title: String,
    val subtitle: String,
    val author: String,
    val isLive: Boolean,
    val isPlaying: Boolean,
    val speed: Float,
    val speedLabel: String,
    val compactSpeedLabel: String,
    val hasMultipleEpisodes: Boolean,
    val episodePill: String?,
    val activeQualityLabel: String?,
    val activeRouteLabel: String?,
    val qualityAndRouteSummary: String,
    val canSwitchQualityOrRoute: Boolean,
    val danmakuSupported: Boolean,
    val danmakuEnabled: Boolean,
    val hasSubtitles: Boolean,
    val sleepTimerActive: Boolean,
    val sleepTimerLabel: String,
    val canDownloadCover: Boolean,
    val canOpenDetail: Boolean,
    val shortVideoScale: VideoScaleMode,
)

/** Shared danmaku density choices used by both TV and touch settings drawers. */
internal val DANMAKU_DENSITY_OPTIONS: List<Pair<Float, String>> = listOf(
    0.3f to "稀疏",
    0.6f to "适中",
    1f to "密集",
)

internal fun formatSpeedBadge(speed: Float): String = "${speed}×"

internal fun formatCompactSpeedButton(speed: Float): String = if (speed == 1f) "倍速" else "${speed}x"

internal fun formatPlaybackTimePair(
    positionMs: Long,
    durationMs: Long,
    isLive: Boolean,
    compact: Boolean = false,
): String {
    if (isLive) return if (compact) "LIVE · 实时直连" else "直播中"
    val pos = formatTime(positionMs.coerceAtLeast(0L) / 1000L)
    val dur = formatTime(durationMs.coerceAtLeast(0L) / 1000L)
    return if (compact) "$pos/$dur" else "$pos / $dur"
}

internal fun buildPlayerHudModel(
    session: PlaySession?,
    fallbackCard: MediaCard?,
    isPlaying: Boolean,
    speed: Float,
    danmakuEnabled: Boolean,
    sleepTimerState: SleepTimerState,
    hasEmbeddedSubtitles: Boolean,
    shortVideoScale: VideoScaleMode = VideoScaleMode.FIT_CENTER,
): PlayerHudModel {
    val isLive = session?.isLive == true || fallbackCard?.isLive == true
    val title = session?.title?.ifBlank { null } ?: fallbackCard?.title.orEmpty()
    val author = session?.author?.ifBlank { null } ?: fallbackCard?.author.orEmpty()
    val subtitle = listOf(session?.subtitle.orEmpty(), author)
        .filter { it.isNotEmpty() }
        .joinToString(" · ")
    val hasMultipleEpisodes = (session?.episodes?.size ?: 0) > 1
    val episodePill = when {
        session == null -> null
        isLive -> "LIVE"
        hasMultipleEpisodes -> session.episodes.firstOrNull { it.index == session.currentEpisodeIndex }
            ?.title?.ifBlank { null }
            ?: "第${session.currentEpisodeIndex + 1}集"
        else -> null
    }
    val activeQuality = session?.qualities?.firstOrNull { it.active }?.label
    val activeRoute = session?.routes?.firstOrNull { it.active }?.name
    val qualitySummary = listOfNotNull(activeQuality, activeRoute)
        .joinToString(" · ")
        .ifBlank { "画质与线路" }
    return PlayerHudModel(
        title = title,
        subtitle = subtitle,
        author = author,
        isLive = isLive,
        isPlaying = isPlaying,
        speed = speed,
        speedLabel = formatSpeedBadge(speed),
        compactSpeedLabel = formatCompactSpeedButton(speed),
        hasMultipleEpisodes = hasMultipleEpisodes,
        episodePill = episodePill,
        activeQualityLabel = activeQuality,
        activeRouteLabel = activeRoute,
        qualityAndRouteSummary = qualitySummary,
        canSwitchQualityOrRoute = (session?.qualities?.isNotEmpty() == true) || ((session?.routes?.size ?: 0) > 1),
        danmakuSupported = session?.danmaku?.supported == true,
        danmakuEnabled = danmakuEnabled,
        hasSubtitles = (session?.subtitles?.isNotEmpty() == true) || hasEmbeddedSubtitles,
        sleepTimerActive = sleepTimerState.isActive,
        sleepTimerLabel = sleepTimerButtonLabel(sleepTimerState),
        canDownloadCover = session?.cover?.isNotBlank() == true,
        canOpenDetail = canOpenPlayerDetail(session, fallbackCard),
        shortVideoScale = shortVideoScale,
    )
}

@Composable
internal fun rememberPlayerHudModel(vm: AppViewModel, fallbackCard: MediaCard? = vm.currentPlayerCard()): PlayerHudModel {
    val pb = vm.playback
    return buildPlayerHudModel(
        session = pb.session,
        fallbackCard = fallbackCard,
        isPlaying = pb.isPlaying,
        speed = pb.speed,
        danmakuEnabled = vm.settings.danmakuEnabled,
        sleepTimerState = vm.sleepTimer.state,
        hasEmbeddedSubtitles = pb.embeddedSubtitles.isNotEmpty(),
        shortVideoScale = vm.settings.shortVideoScale,
    )
}
