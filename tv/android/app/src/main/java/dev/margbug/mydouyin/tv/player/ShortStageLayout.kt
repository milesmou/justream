package dev.margbug.mydouyin.tv.player

import androidx.compose.ui.Alignment
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.ui.theme.TvDims

private val SIDE_PANEL = 320.dp
private val DOCK_PREFERRED_MAX = 280.dp
internal val DOCK_MIN_WIDTH = 160.dp
private val RIGHT_PANEL_MIN_CONTENT = 240.dp
private val SIDE_GAP = 24.dp
internal val OVERLAY_SCRIM_FADE = 48.dp

internal fun fittedVideoSize(maxWidth: Dp, maxHeight: Dp, videoAspect: Float): DpSize {
    val aspect = videoAspect.takeIf { it.isFinite() && it > 0f } ?: (16f / 9f)
    val width = minOf(maxWidth, maxHeight * aspect)
    return DpSize(width, minOf(maxHeight, width / aspect))
}

internal fun shortOverscanH(maxWidth: Dp): Dp = minOf(TvDims.overscanH, maxWidth * 0.05f)
internal fun shortOverscanV(maxHeight: Dp): Dp = minOf(TvDims.overscanV, maxHeight * 0.05f)

internal data class ShortStageLayout(
    val stageSize: DpSize,
    val surfaceSize: DpSize,
    val alignment: Alignment,
    val edgeH: Dp,
    val edgeV: Dp,
    val dockMaxWidth: Dp,
    val rightPanelWidth: Dp,
    val rightPanelStartPadding: Dp,
    val rightPanelOverlapsStage: Boolean,
)

/**
 * Unified stage & side-panel geometry for [ShortFeedScreen] across all TV/projector resolutions
 * (including 640x360dp, 853x480dp, 960x540dp) and video aspects (9:16, 3:4, 1:1, 16:9) (#267, #265).
 * The panels use the visible stage bounds, even when the video extends beyond them for center crop.
 */
internal fun shortStageLayout(
    maxWidth: Dp,
    maxHeight: Dp,
    videoAspect: Float,
    mode: VideoScaleMode = VideoScaleMode.FIT_CENTER,
): ShortStageLayout {
    val safeW = maxWidth.coerceAtLeast(1.dp)
    val safeH = maxHeight.coerceAtLeast(1.dp)
    val aspect = videoAspect.takeIf { it.isFinite() && it > 0f } ?: (16f / 9f)
    val surfaceSize = tvVideoSurfaceSize(safeW, safeH, aspect, mode)
    val stageSize = DpSize(minOf(safeW, surfaceSize.width), minOf(safeH, surfaceSize.height))
    val edgeH = shortOverscanH(safeW)
    val edgeV = shortOverscanV(safeH)
    val sideWidth = ((safeW - stageSize.width) / 2f).coerceAtLeast(0.dp)

    val dockMaxWidth = minOf(DOCK_PREFERRED_MAX, (safeW - edgeH * 2).coerceAtLeast(DOCK_MIN_WIDTH))

    val nonOverlapContent = sideWidth - edgeH - SIDE_GAP
    val rightPanelOverlapsStage = nonOverlapContent < RIGHT_PANEL_MIN_CONTENT
    val rightPanelStartPadding = if (rightPanelOverlapsStage) OVERLAY_SCRIM_FADE else SIDE_GAP
    val rightPanelWidth = if (rightPanelOverlapsStage) {
        val contentW = minOf(SIDE_PANEL, (safeW * 0.45f).coerceAtLeast(RIGHT_PANEL_MIN_CONTENT))
        minOf(safeW, contentW + edgeH + rightPanelStartPadding)
    } else {
        sideWidth
    }

    return ShortStageLayout(
        stageSize = stageSize,
        surfaceSize = surfaceSize,
        alignment = if (mode == VideoScaleMode.FIT_TOP) Alignment.TopCenter else Alignment.Center,
        edgeH = edgeH,
        edgeV = edgeV,
        dockMaxWidth = dockMaxWidth,
        rightPanelWidth = rightPanelWidth,
        rightPanelStartPadding = rightPanelStartPadding,
        rightPanelOverlapsStage = rightPanelOverlapsStage,
    )
}

internal const val SHORT_STAGE_COVER_TAG = "short_stage_cover"
internal const val SHORT_SLIDE_NEIGHBOR_TAG = "short_slide_neighbor"
internal const val DANMAKU_LAYER_TAG = "danmaku_layer"
internal const val SEAMLESS_LOADING_PILL_DELAY_MS = 350L

internal enum class ShortStageOverlay {
    /** Active video has rendered its first frame: expose the live surface. */
    NONE,
    /** In-series episode handoff holding the previous frame: never flash the series poster cover (#492). */
    SEAMLESS_LOADING,
    /** In-series episode handoff failed before first frame: dim held frame for error text without poster cover (#492). */
    SEAMLESS_ERROR,
    /** Switching to a different video or cold start before first frame: show opaque cover + loading hint. */
    LOADING,
    /** Switch/playback failed before first frame: show opaque cover + error message. */
    ERROR,
}

internal fun shortStageOverlay(
    session: PlaySession?,
    currentCardId: String?,
    switching: Boolean,
    renderedFirstFrame: Boolean,
    hasError: Boolean,
    preserveSeriesFrame: Boolean = false,
): ShortStageOverlay {
    val cardMismatch = session != null && currentCardId != null &&
        session.id != currentCardId && session.episodes.size <= 1
    val waitingForVideo = switching || session == null || cardMismatch || !renderedFirstFrame
    if (!waitingForVideo) return ShortStageOverlay.NONE
    val seamless = preserveSeriesFrame && session != null && session.episodes.size > 1 && !cardMismatch
    return when {
        hasError && seamless -> ShortStageOverlay.SEAMLESS_ERROR
        hasError -> ShortStageOverlay.ERROR
        seamless -> ShortStageOverlay.SEAMLESS_LOADING
        else -> ShortStageOverlay.LOADING
    }
}
