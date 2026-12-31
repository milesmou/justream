package dev.margbug.mydouyin.tv.player

import android.content.Context
import android.os.SystemClock
import android.util.Log
import androidx.annotation.OptIn
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.Tracks
import androidx.media3.common.VideoSize
import androidx.media3.common.text.CueGroup
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.ExoPlaybackException
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.audio.DefaultAudioSink
import androidx.media3.exoplayer.dash.DashMediaSource
import androidx.media3.exoplayer.hls.HlsMediaSource
import androidx.media3.exoplayer.mediacodec.MediaCodecAdapter
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.source.MergingMediaSource
import androidx.media3.exoplayer.source.ProgressiveMediaSource
import androidx.media3.session.MediaSession
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.DanmakuPage
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.ProgressReport
import dev.margbug.mydouyin.tv.core.StreamType
import dev.margbug.mydouyin.tv.core.SubtitleTrack
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.legacyAmlogic
import dev.margbug.mydouyin.tv.core.legacyHevcDecoder
import java.io.EOFException
import java.net.ProtocolException
import java.net.SocketException
import java.util.Locale
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import okhttp3.WebSocket
import okhttp3.WebSocketListener

/** [this] with the episodes whose ids are in [ids] marked played through (#773). */
internal fun List<Episode>.withWatched(ids: Set<String>): List<Episode> =
    if (none { !it.watched && it.id in ids }) this
    else map { if (!it.watched && it.id in ids) it.copy(watched = true) else it }

internal val PlaySession.watchedEpisodeIds: Set<String>
    get() = episodes.filter { it.watched }.mapTo(HashSet()) { it.id }

/**
 * [this], resolved after [previous] of the same series, keeping the episodes [previous] saw played
 * through: a prefetched next episode was resolved before its predecessor ended (#773).
 */
internal fun PlaySession.keepingWatchedFrom(previous: PlaySession?): PlaySession =
    if (previous == null || previous.source != source || previous.id != id) this
    else copy(episodes = episodes.withWatched(previous.watchedEpisodeIds))

internal val PlaySession?.needsLegacyHevcWorkaround: Boolean
    get() = this != null && source == Mode.HONGGUO && legacyHevcDecoder &&
        when (videoCodec.trim().lowercase().replace("h.265", "h265").substringBefore('.')) {
            "bytevc1", "hevc", "h265", "hvc1", "hev1" -> legacyAmlogic
            else -> false
        }

// This decoder can start successfully and still output corrupt frames (#734).
// Keep it as a last resort for firmware without a second HEVC decoder.
@OptIn(UnstableApi::class)
internal fun amlogicCodecSelector(delegate: MediaCodecSelector) = MediaCodecSelector { mime, secure, tunneling ->
    val codecs = delegate.getDecoderInfos(mime, secure, tunneling)
    if (mime != MimeTypes.VIDEO_H265 || secure || tunneling) codecs
    else codecs.sortedBy { it.name.equals("OMX.amlogic.hevc.decoder.awesome", ignoreCase = true) }
}

/**
 * Video codecs that are in [mode] before their first input. Codec2 stamps each frame with the scaling
 * in force when it decodes it, and Media3 sets the mode only at a codec's first output: the frames a
 * new codec had already decoded showed uncropped under 铺满裁切, then the picture jumped to fill (#1204).
 */
@OptIn(UnstableApi::class)
internal fun MediaCodecAdapter.Factory.startingIn(mode: () -> Int) = MediaCodecAdapter.Factory { configuration ->
    this@startingIn.createAdapter(configuration).also { if (configuration.surface != null) it.setVideoScalingMode(mode()) }
}

/**
 * Owns the single ExoPlayer. TV SoCs allow one or two hardware decoders, so [suspend] (Activity
 * onStop) releases the player and its MediaCodecs outright, and [resume] (onStart) rebuilds it at
 * the saved position without the user noticing.
 */
@OptIn(UnstableApi::class)
class PlaybackController(
    private val context: Context,
    private val scope: CoroutineScope,
    private val client: () -> CoreClient?,
    private val settings: () -> TvSettings,
    /** Playback reached the end (or the outro to skip): the owner picks what plays next. */
    private val onEnded: () -> Unit,
    /** Called periodically during playback so the owner can trigger progress-based preloading. */
    private val onProgressTick: (session: PlaySession, positionMs: Long, durationMs: Long) -> Unit = { _, _, _ -> },
    /** Called when ExoPlayer transitions seamlessly into a pre-queued next episode. */
    private val onSeamlessTransition: (session: PlaySession, request: PlayRequest) -> Unit = { _, _ -> },
    /** Live stream hit a playback error: return true if the owner took over recovery (downgrade/reconnect). */
    private val onLiveError: (PlaybackException) -> Boolean = { false },
    /** Live stream suffered chronic buffering stalls after rendering frames: return true if the owner downgraded. */
    private val onLiveStall: () -> Boolean = { false },
    private val clockMs: () -> Long = { SystemClock.uptimeMillis() },
    private val onVodRecovery: (PlayRequest, Int) -> Boolean = { _, _ -> false },
    /** The notification's 上一个 (-1) / 下一个 (+1) during background video: the owner steps the feed or episodes. */
    private val onSkip: (Int) -> Unit = {},
    /**
     * An on-demand stream failed to decode again after a rebuild, or at once when it is beyond every
     * decoder (#930): return true if the owner switched to a quality the device can decode (#763).
     * The argument is the failed video's lines (its short side) when known, for a 智能 pick that
     * names none.
     */
    private val onVodDecodeFailure: (failedLines: Int?) -> Boolean = { false },
    /** Re-resolves a TVBox stream after its pinned direct URL expires or returns malformed media. */
    private val onVodStreamError: (PlaybackException, Long) -> Boolean = { _, _ -> false },
    /** Nothing decodes the title, live or not: the owner may move a feed on to its next card (#1451). */
    private val onUndecodable: () -> Unit = {},
    /** The label of the embedded subtitle picked last (#1610), "" when a file beside the stream was. */
    private val embeddedSubtitlePick: () -> String = { "" },
    /** Whether this is a TV, whose old MediaTek decoders garble portrait 1080P without failing (#1030). */
    private val isTv: Boolean = false,
    /** Whether the TV interface shows, which a box detected as a touch device gets too (#489). */
    private val showsTv: () -> Boolean = { isTv },
) {
    var player: ExoPlayer? by mutableStateOf(null)
        private set

    /** The decoder scaling the stage on screen asks for: every player and codec starts in it (#1204). */
    @Volatile var videoScaling: Int = C.VIDEO_SCALING_MODE_SCALE_TO_FIT
        set(value) {
            field = value
            player?.let { if (it.videoScalingMode != value) it.videoScalingMode = value }
        }
    var session: PlaySession? by mutableStateOf(null)
        private set
    var request: PlayRequest? by mutableStateOf(null)
        private set
    var isPlaying by mutableStateOf(false)
        private set
    var buffering by mutableStateOf(false)
        private set
    /** True between starting a video/episode switch and [open] receiving the resolved session (#265). */
    var switching by mutableStateOf(false)
        private set
    /** True once the active session has rendered its first video frame, or playback has advanced past it (#265). */
    var renderedFirstFrame by mutableStateOf(false)
        private set
    /**
     * True during an in-series episode handoff after a frame of that series has rendered (#492).
     * Holds the previous episode's frame on the surface without flashing the series poster cover.
     */
    var preserveSeriesFrame by mutableStateOf(false)
        private set
    var error: String? by mutableStateOf(null)
        private set
    /** A manual pick lasts for this title, including episode and quality changes. */
    private var speedOverride by mutableStateOf<Float?>(null)
    val speed: Float
        get() = if (session?.isLive == true) 1f else speedOverride ?: normalizeDefaultSpeed(settings().defaultSpeed)
    /** A held 2× (long press, held →) plays over [speed] and hands back to it on release. */
    var boosted by mutableStateOf(false)
        private set
    internal val rate: Float get() = if (boosted) BOOST_SPEED else speed
    private var placeholderAspect by mutableFloatStateOf(16f / 9f)
    internal var measuredAspect by mutableStateOf<Float?>(null)
        private set
    val videoAspect: Float get() = measuredAspect ?: placeholderAspect
    /**
     * Whether the video is wider than tall as seen: Media3 reports its size already turned. Until it does, the
     * core's word for the video stands, so a portrait one's codec opens cropping under 铺满裁剪 (#1204, #1461).
     */
    internal val isLandscapeVideo: Boolean
        get() = measuredAspect?.let { it > 1f }
            ?: session?.takeUnless { switching }?.let { !it.isVertical && it.aspectRatio > 1f }
            ?: (placeholderAspect > 1f)
    internal var manualLandscape by mutableStateOf<Boolean?>(null)
    var cues: CueTrack? by mutableStateOf(null)
        private set
    var subtitleId: String? by mutableStateOf(null)
        private set
    /** The subtitle tracks inside the stream, as an MKV's (#1610). [subtitleId] is one's id while it shows. */
    var embeddedSubtitles by mutableStateOf<List<EmbeddedSubtitle>>(emptyList())
        private set
    /** What the embedded subtitle shows now: text, or PGS's pictures. */
    var embeddedCues by mutableStateOf<List<androidx.media3.common.text.Cue>>(emptyList())
        private set

    val danmaku = DanmakuScheduler()
    /** The live room's newest chat lines (at most [MAX_LIVE_CHAT]) for the phone player's 弹幕 tab. */
    var liveChatItems by mutableStateOf<List<DanmakuItem>>(emptyList())
        private set
    internal var liveChatOffset by mutableStateOf(0L)
        private set
    /**
     * 后台听视频: the phone player keeps a video's sound playing after the app leaves the screen.
     * It follows 设置's 后台播放 (#752) until the player's own switch says otherwise (#758).
     * Only the phone sets it; TV keeps tearing down its hardware decoders on onStop.
     */
    var backgroundVideoAudio: Boolean
        get() = backgroundVideoOverride ?: settings().backgroundPlayback
        set(on) = overrideBackgroundVideo(on)
    private var backgroundVideoOverride by mutableStateOf<Boolean?>(null)

    /** 后台播放 was switched in 设置: the player's own switch goes back to following it. */
    fun followBackgroundSetting() = overrideBackgroundVideo(null)

    private fun overrideBackgroundVideo(on: Boolean?) {
        backgroundVideoOverride = on
        // The CPU and Wi-Fi must stay awake to keep streaming with the screen off.
        session?.let { s -> player?.setWakeMode(wakeModeFor(s)) }
    }
    private var appliedBlockRules: List<String>? = null
    private var resumeAtMs = 0L
    private var resumePlaying = true
    private var firstFrameAnchorMs = 0L
    private var progressJob: Job? = null
    private val reportMutex = Mutex()
    private val vodRecovery = VodRecovery()
    internal val recoveryAttempts get() = vodRecovery.attempts
    internal val coreSessionCount get() = if (activeCoreSessionId == null) 0 else 1
    internal var networkFailure = false
        private set
    internal var decoderFailure = false
        private set
    internal var firstFrameMs: Long? = null
        private set
    private var openedAt = 0L

    internal fun resetRecovery() = vodRecovery.reset()
    internal var progressRevision by mutableStateOf(0)
        private set
    private var firstFrameJob: Job? = null
    private data class QueuedNext(
        val forSessionId: String,
        val session: PlaySession,
        val request: PlayRequest,
        val queuedInPlayer: Boolean,
        val manualExit: EpisodeExit? = null,
    )

    private var liveSocket: WebSocket? = null
    private val loadedSegments = mutableMapOf<Int, Any>()
    private var endedFired = false
    private var queuedNext: QueuedNext? = null
    /** True while paused by the sleep timer, so [suspend] tears down instead of keeping audio alive. */
    private var pausedForSleep = false
    /** True while [MainActivity.onStop] left background audio playback running in the background. */
    private var suspendedInBackground = false
    private var audioServiceRunning = false
    private var lastAudioNotifTitle = ""
    private var lastAudioNotifSubtitle = ""
    private var lastAudioNotifPlaying = false
    /** Core session ID that has not yet been torn down with `DELETE /api/v1/play/{id}` (#468). */
    private var activeCoreSessionId: String? = null
    private val liveStallTracker = LiveStallTracker()
    private var behindLiveWindowRecoveries = 0
    private var lastBehindLiveWindowAtMs = Long.MIN_VALUE

    private val serviceBridge = object : AudioPlaybackService.ControlBridge {
        override fun togglePlayPause() = this@PlaybackController.togglePlayPause()
        override fun stopFromNotification() = this@PlaybackController.stopFromNotification()
        override fun skip(step: Int) = onSkip(step)
    }

    private val listener = object : Player.Listener {
        override fun onAudioSessionIdChanged(audioSessionId: Int) {
            loudnessProcessor?.audioSessionChanged()
        }

        override fun onIsPlayingChanged(playing: Boolean) {
            if (!playing) vodRecovery.resetObservation()
            if (!switching) isPlaying = playing
            syncAudioService()
        }
        override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
            if (!playWhenReady) vodRecovery.resetObservation()
            if (!switching && !playWhenReady) isPlaying = false
            syncAudioService()
        }
        override fun onPlaybackStateChanged(state: Int) {
            if (switching) return
            buffering = state == Player.STATE_BUFFERING
            if (state == Player.STATE_READY) vodStreamReady = true
            if (state == Player.STATE_ENDED) fireEnded()
            checkLiveStall(state, player?.playWhenReady == true)
            syncAudioService()
        }
        override fun onMediaItemTransition(mediaItem: MediaItem?, reason: Int) {
            if (switching) return
            val next = queuedNext ?: return
            if (!next.queuedInPlayer) return
            val p = player ?: return
            if (p.currentMediaItemIndex <= 0) return
            if (reason != Player.MEDIA_ITEM_TRANSITION_REASON_AUTO &&
                reason != Player.MEDIA_ITEM_TRANSITION_REASON_SEEK
            ) return
            commitSeamlessTransition(p, next, reason == Player.MEDIA_ITEM_TRANSITION_REASON_AUTO)
        }
        override fun onRenderedFirstFrame() {
            player?.videoFormat?.let { playedFormats += it.decodeKey }
            onFirstFrameRendered()
        }
        override fun onPlayerError(e: PlaybackException) {
            handlePlayerError(e)
        }
        override fun onVideoSizeChanged(size: VideoSize) = onVideoSize(size)
        override fun onCues(cueGroup: CueGroup) {
            embeddedCues = cueGroup.cues
        }
        override fun onTracksChanged(tracks: Tracks) {
            if (switching) return
            embeddedSubtitles = extractEmbeddedSubtitles(tracks)
            pickEmbeddedSubtitle()
            checkVideoDecodable(tracks)
        }
    }

    /** Takes [listener]'s place on a player being released, whose errors belong to no session. */
    private val releaseWatch = object : Player.Listener {
        override fun onPlayerError(e: PlaybackException) = diagnostics.record(e)
    }

    /** The card the user opened; its author id and badge go into progress reports. */
    private var origin: MediaCard? = null

    /** Stops the current stream at once while the next video or episode is being resolved (#265). */
    fun prepareSwitch(targetCard: MediaCard? = null) {
        val keepAudioService = audioServiceRunning && suspendedInBackground
        if (!switching && !endedFired) reportProgress(flush = true)
        backgroundHold?.cancel()
        backgroundHold = null
        progressJob?.cancel()
        firstFrameJob?.cancel()
        firstFrameJob = null
        closeLive()
        closeCoreSession()
        danmaku.clear()
        liveChatItems = emptyList()
        loadedSegments.clear()
        embeddedCues = emptyList()
        embeddedSubtitles = emptyList()
        switching = true
        pausedForSleep = false
        renderedFirstFrame = false
        vodStreamReady = false
        preserveSeriesFrame = false
        buffering = true
        error = null
        endedFired = false
        queuedNext = null
        resetLiveRecovery()
        placeholderAspect = targetCard?.let { expectedAspectFor(it) } ?: videoAspect
        // A queued card can repeat the same video ID. Restore orientation before it resolves.
        measuredAspect = null
        player?.let { p ->
            p.playWhenReady = false
            p.stop()
            p.clearMediaItems()
        }
        isPlaying = false
        if (!keepAudioService) stopAudioService()
    }

    /** True when switching episodes within the currently visible multi-episode video series (#492). */
    internal fun canSeamlessEpisodeSwitch(): Boolean {
        val s = session ?: return false
        return s.episodes.size > 1 &&
            (renderedFirstFrame || preserveSeriesFrame)
    }

    /**
     * Stop loading and decoding while keeping the surface and last series frame (#492).
     */
    fun prepareEpisodeSwitch() {
        if (!canSeamlessEpisodeSwitch()) {
            prepareSwitch()
            return
        }
        if (!switching && !endedFired) reportProgress(flush = true)
        backgroundHold?.cancel()
        backgroundHold = null
        progressJob?.cancel()
        firstFrameJob?.cancel()
        firstFrameJob = null
        closeLive()
        danmaku.clear()
        loadedSegments.clear()
        embeddedCues = emptyList()
        embeddedSubtitles = emptyList()
        switching = true
        preserveSeriesFrame = true
        pausedForSleep = false
        renderedFirstFrame = false
        vodStreamReady = false
        buffering = true
        error = null
        endedFired = false
        resetLiveRecovery()
        player?.let { p ->
            p.playWhenReady = false
            if (p.isCommandAvailable(Player.COMMAND_STOP)) p.stop()
        }
        closeCoreSession()
        isPlaying = false
    }

    /** Ends a pending switch when resolving the next stream fails, keeping the error visible on stage. */
    fun failSwitch(message: String) {
        if (!switching) return
        switching = false
        buffering = false
        error = message
        stopAudioService()
    }

    /** Starts [session]. [startAtSec] overrides the session's resume point (handoff, route/quality switch). */
    fun open(session: PlaySession, request: PlayRequest, startAtSec: Int? = null, origin: MediaCard? = null) {
        if (!switching && !endedFired) reportProgress(flush = true)
        backgroundHold?.cancel()
        backgroundHold = null
        // Media3 fixes the codec selector when the player is built.
        if (this.session.needsLegacyHevcWorkaround != session.needsLegacyHevcWorkaround ||
            useMstarRenderer(this.session) != useMstarRenderer(session)
        ) {
            player?.let(::releasePlayer)
            player = null
        }
        applyOpenedState(session, request, startAtSec, origin)
        if (client() == null) {
            error = "内核未就绪，请稍后重试"
            buffering = false
            return
        }
        if (decoderFailure) {
            player?.let(::releasePlayer)
            player = null
        }
        decoderFailure = false
        networkFailure = false
        val p = player ?: build()
        prepare(p, session)
        loadOverlays(session)
        startProgressLoop()
        if (!renderedFirstFrame) startFirstFrameFallback(session.sessionId)
        syncAudioService()
        syncForegroundMediaSession()
    }

    internal fun applyOpenedState(session: PlaySession, request: PlayRequest, startAtSec: Int? = null, origin: MediaCard? = null) {
        val previous = this.session
        replaceCoreSession(session.sessionId)
        val sameItem = previous != null &&
            previous.source == session.source &&
            previous.id == session.id
        val sameEpisode = sameItem && previous.currentEpisodeIndex == session.currentEpisodeIndex
        if (!sameEpisode) vodRecovery.reset() else vodRecovery.resetObservation()
        val keepRendered = !switching &&
            renderedFirstFrame &&
            sameEpisode &&
            (!session.isLive || previous.streamUrl == session.streamUrl)
        val keepSeriesFrame = sameItem &&
            previous.episodes.size > 1 &&
            session.episodes.size > 1 &&
            !keepRendered &&
            (renderedFirstFrame || preserveSeriesFrame)
        if (!sameItem || session.isLive) {
            speedOverride = null
            boosted = false
        }
        // A series keeps the way it was turned from episode to episode (#673, #1542). MyTV may open the next one
        // on another site, under that site's id. B 站's parts are videos of their own.
        val sameSeries = previous?.source == session.source && session.source != Mode.BILI &&
            (sameItem || this.request?.id == request.id)
        if (!sameEpisode && !sameSeries) manualLandscape = null
        measuredAspect = null
        embeddedCues = emptyList()
        embeddedSubtitles = emptyList()
        this.session = session.keepingWatchedFrom(previous)
        this.request = request
        if (origin != null && origin.source == session.source && origin.id == session.id) this.origin = origin
        else if (this.origin?.id != session.id) this.origin = null
        switching = false
        pausedForSleep = false
        openedAt = clockMs()
        firstFrameMs = if (keepRendered) 0L else null
        renderedFirstFrame = keepRendered
        vodStreamReady = keepRendered
        preserveSeriesFrame = keepSeriesFrame
        error = null
        endedFired = false
        queuedNext = null
        behindLiveWindowRecoveries = 0
        lastBehindLiveWindowAtMs = Long.MIN_VALUE
        liveStallTracker.reset(clearCooldown = !sameItem)
        placeholderAspect = session.aspectRatio.takeIf { it > 0f }
            ?: this.origin?.let { expectedAspectFor(it) }
            ?: if (session.isVertical) Aspect.VERTICAL.ratio else Aspect.LANDSCAPE.ratio
        var start = if (session.isLive) 0 else (startAtSec ?: session.resumePositionSec)
        // As on the desktop, a rule longer than the episode is left alone.
        val hasIntro = session.durationSec == 0 || session.durationSec > session.skipIntroSec + 15
        if (!session.isLive && settings().skipIntroOutro && hasIntro && start < session.skipIntroSec) start = session.skipIntroSec
        resumeAtMs = start * 1000L
        firstFrameAnchorMs = resumeAtMs
        resumePlaying = true
    }

    fun close() {
        if (!switching && !endedFired) reportProgress(flush = true)
        backgroundHold?.cancel()
        backgroundHold = null
        progressJob?.cancel()
        firstFrameJob?.cancel()
        firstFrameJob = null
        closeLive()
        closeCoreSession()
        stopAudioService()
        releaseForegroundMediaSession()
        AudioPlaybackService.detach(serviceBridge)
        player?.let(::releasePlayer)
        player = null
        session = null
        dialogueSeries.clear()
        measuredAspect = null
        manualLandscape = null
        request = null
        origin = null
        switching = false
        pausedForSleep = false
        suspendedInBackground = false
        renderedFirstFrame = false
        preserveSeriesFrame = false
        firstFrameAnchorMs = 0L
        isPlaying = false
        buffering = false
        error = null
        queuedNext = null
        loadedSegments.clear()
        cues = null
        embeddedCues = emptyList()
        embeddedSubtitles = emptyList()
        danmaku.clear()
        liveChatItems = emptyList()
        speedOverride = null
        boosted = false
        resetLiveRecovery()
        vodStreamReady = false
        vodStreamRecoveryKey = null
        vodStreamRecoveries.clear()
    }

    internal fun resetLiveRecovery() {
        behindLiveWindowRecoveries = 0
        lastBehindLiveWindowAtMs = Long.MIN_VALUE
        liveStallTracker.reset(clearCooldown = true)
    }

    internal val diagnostics = PlaybackDiagnostics { session }
    private var recoveredSessionId: String? = null
    /** The [decodeKey]s that have put a frame on screen, whatever the decoder declares. */
    private val playedFormats = HashSet<String>()
    private var timeoutRecoveredSessionId: String? = null
    /** True once the current VOD stream became ready or painted a frame, so a later error means mid-play failure (#1127). */
    private var vodStreamReady = false
    private var vodStreamRecoveryKey: String? = null
    /**
     * When the stream of [vodStreamRecoveryKey] was last resolved again. A refreshed stream becomes ready
     * before it can break at the same spot again, so the budget is by time, not reset by readiness (#1198).
     */
    private val vodStreamRecoveries = ArrayList<Long>()

    /**
     * A video decoder broke here. A phone's feed then keeps no players warm: their decoders can be all a
     * Chromebook has, which leaves the one on screen none (#1451).
     */
    var decoderBroke by mutableStateOf(false)
        private set

    private fun onVodCodecOrFreezeError(
        s: PlaySession,
        reason: String,
        failed: Format? = player?.videoFormat,
        beyondDevice: Boolean = false,
    ): Boolean {
        if (player == null || s.isLive) return false
        // A format past every hardware decoder's declared profile or level that none would start on fails
        // the same way on a fresh player, as High@5.2 AVC on MTK tablets (#930): step down at once instead.
        // Not one that has played here: 红果 declares Level 5.1 at every quality, past what old TV decoders
        // claim, so a single failure between episodes took 1080P to 720P, and the next one to 540P (#1278).
        val beyondDecoders = beyondDevice && failed?.decodeKey !in playedFormats
        if (!beyondDecoders && recoveredSessionId != s.sessionId) {
            recoveredSessionId = s.sessionId
            return rebuildPlayer(s, "codec_recovery $reason")
        }
        // Media3 tried every hardware decoder at the start, so the rebuild failing too most likely means
        // the stream is beyond this device, as 1080P High@5.1 AVC on old Amlogic boxes (#763).
        if (onVodDecodeFailure(failed?.lines())) {
            diagnostics.record("quality_fallback $reason")
            return true
        }
        return false
    }

    /**
     * Media3 leaves out a video track no hardware decoder here takes and plays the sound alone, over black
     * (#1431, #1088). That is a failure like any other: another quality or stream may be in a codec there
     * is a hardware decoder for.
     */
    internal fun checkVideoDecodable(tracks: Tracks) {
        val s = session ?: return
        if (error != null) return
        if (!tracks.containsType(C.TRACK_TYPE_VIDEO) || tracks.isTypeSupported(C.TRACK_TYPE_VIDEO, true)) return
        val format = tracks.groups.first { it.type == C.TRACK_TYPE_VIDEO }.getTrackFormat(0)
        val codec = when (val mime = format.sampleMimeType) {
            MimeTypes.VIDEO_H265 -> "HEVC（H.265）"
            else -> mime?.substringAfter('/')?.uppercase()?.plus(" ") ?: "这种格式的"
        }
        diagnostics.record("video_undecodable ${format.sampleMimeType} ${format.width}×${format.height}")
        // Every 红果 quality is HEVC: a lower one would be asked for in vain.
        val recovered = when {
            s.isLive -> onLiveError(PlaybackException("no decoder", null, PlaybackException.ERROR_CODE_DECODING_FORMAT_UNSUPPORTED))
            s.source == Mode.HONGGUO -> false
            else -> onVodDecodeFailure(format.lines())
        }
        if (recovered) return
        player?.pause()
        giveUpDecoding("这台设备不支持 ${codec}硬解，放不出这个视频的画面")
    }

    /** Stops on [message]: no hardware decoder is left to try. */
    private fun giveUpDecoding(message: String) {
        error = message
        syncAudioService()
        onUndecodable()
    }

    /**
     * The hardware decoder took a stream at a size it does not declare, or is the Sony BRAVIA's MTK AVC
     * decoder on portrait 1080P, and garbles it rather than failing (#1030). Step down directly to the
     * finest lower quality the hardware decoder supports.
     */
    internal fun onDecoderSizeUnsupported(decoderName: String, format: Format, reason: String) {
        val s = session ?: return
        if (switching) return
        val what = "$decoderName ${format.width}×${format.height}"
        diagnostics.record("decoder_size_unsupported $what ($reason)")
        if (s.isLive) return
        if (onVodDecodeFailure(format.lines())) {
            diagnostics.record("quality_fallback DECODER_SIZE_UNSUPPORTED")
        }
    }

    /** Releases the player and its codecs and starts [s] again where it stopped. */
    private fun rebuildPlayer(s: PlaySession, event: String, play: Boolean? = null): Boolean {
        val p = player ?: return false
        buffering = true
        error = null
        // Finish dispatching Media3's error/idle callbacks before releasing the old player.
        scope.launch(Dispatchers.Main) {
            if (switching || player !== p || session?.sessionId != s.sessionId) return@launch
            resumeAtMs = p.currentPosition.coerceAtLeast(0)
            resumePlaying = play ?: p.playWhenReady
            diagnostics.record("$event @${resumeAtMs}ms")
            // A rebuild while the next episode of the series loads keeps the series' frame state: the
            // stage stays dark with its loading pill instead of flashing the series poster (#1028).
            val seriesFrame = preserveSeriesFrame
            releasePlayer(p)
            player = null
            closeLive() // resume opens the room's danmaku anew
            resume()
            preserveSeriesFrame = seriesFrame
        }
        return true
    }

    /**
     * Every player goes through here, before the next one is built. A release that outlasts its
     * timeout reports ERROR_CODE_TIMEOUT to the listeners still on the player: that is the old
     * player going away, not the session on stage failing (#1054). The old codec lets go of the
     * surface first, so a new player on the same view does not find it still connected (#930).
     */
    private fun releasePlayer(p: ExoPlayer) {
        releaseForegroundMediaSession()
        if (sessionPlayerCache?.first === p) sessionPlayerCache = null
        tvAudioFocus?.let {
            it.stopAsking()
            p.removeListener(it)
        }
        tvAudioFocus = null
        p.removeAnalyticsListener(diagnostics)
        decoderSizeWatch?.let(p::removeAnalyticsListener)
        decoderSizeWatch = null
        p.removeListener(listener)
        loudnessProcessor = null
        p.addListener(releaseWatch)
        p.clearVideoSurface()
        p.release()
    }

    /**
     * The stream was cut off under the player: its connection closed short of the length it promised,
     * was reset or went quiet. OkHttp reports the short body as `ProtocolException: unexpected end of
     * stream`, which Media3 files under CONNECTION_FAILED (#1198).
     */
    private fun interruptedStream(e: PlaybackException): Boolean = when (e.errorCode) {
        PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT -> true
        PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED,
        PlaybackException.ERROR_CODE_IO_UNSPECIFIED,
        -> generateSequence(e.cause) { it.cause }.take(8).any {
            it is ProtocolException || it is EOFException || it is SocketException ||
                it.message.orEmpty().contains("unexpected end of stream", ignoreCase = true)
        }
        else -> false
    }

    private fun recoverableVodStreamError(e: PlaybackException): Boolean =
        e.errorCode == PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS ||
            e.errorCode == PlaybackException.ERROR_CODE_PARSING_CONTAINER_UNSUPPORTED ||
            interruptedStream(e)

    private fun tryVodStreamRecovery(s: PlaySession, e: PlaybackException): Boolean {
        if (s.isLive || s.source != Mode.TVBOX || !vodStreamReady || !recoverableVodStreamError(e)) return false
        val r = request ?: return false
        val key = listOf(r.source.id, r.id, r.routeId, r.episodeIndex, r.episodeId, r.quality, r.audioQuality).joinToString("|")
        if (key != vodStreamRecoveryKey) {
            vodStreamRecoveryKey = key
            vodStreamRecoveries.clear()
        }
        val now = clockMs()
        vodStreamRecoveries.removeAll { now - it >= VOD_STREAM_RECOVERY_WINDOW_MS }
        if (vodStreamRecoveries.size >= MAX_VOD_STREAM_RECOVERIES) return false
        vodStreamRecoveries += now
        val positionMs = player?.currentPosition?.coerceAtLeast(0L) ?: 0L
        diagnostics.record("stream_recovery ${e.errorCodeName} @${positionMs}ms")
        return onVodStreamError(e, positionMs)
    }

    internal fun handlePlayerError(e: PlaybackException) {
        if (switching) return
        player?.let(diagnostics::sample)
        diagnostics.record(e)
        val s = session
        if (s != null && tryVodStreamRecovery(s, e)) return
        // A codec that took too long to let go of a surface stopped the player (#1054): a fresh one
        // starts the stream again once, and a second timeout leaves a retryable error.
        if (s != null && e.errorCode == PlaybackException.ERROR_CODE_TIMEOUT && timeoutRecoveredSessionId != s.sessionId) {
            timeoutRecoveredSessionId = s.sessionId
            if (rebuildPlayer(s, "timeout_recovery")) return
        }
        val undecodable = s != null && when (e.errorCode) {
            PlaybackException.ERROR_CODE_DECODING_FAILED,
            PlaybackException.ERROR_CODE_DECODER_INIT_FAILED,
            PlaybackException.ERROR_CODE_DECODING_RESOURCES_RECLAIMED -> true
            else -> false
        }
        if (s != null && undecodable) {
            val renderer = (e as? ExoPlaybackException)?.takeIf { it.type == ExoPlaybackException.TYPE_RENDERER }
            val video = renderer?.takeIf { MimeTypes.isVideo(it.rendererFormat?.sampleMimeType) }
            // A sound decoder's failure is no reason to give up on the hardware's video.
            if (renderer == null || video != null) decoderBroke = true
            val recovered = if (!s.isLive) {
                onVodCodecOrFreezeError(
                    s, e.errorCodeName, video?.rendererFormat ?: player?.videoFormat,
                    // Only a decoder that would not start proves the declared limit. One that broke while decoding
                    // had taken the stream: an MTK TV plays HEVC past the level it declares, and a single
                    // failure there cost playable videos their quality (#1546).
                    beyondDevice = e.errorCode == PlaybackException.ERROR_CODE_DECODER_INIT_FAILED &&
                        video?.rendererFormatSupport == C.FORMAT_EXCEEDS_CAPABILITIES,
                )
            } else {
                // Ensure the downgraded live stream opens on a fresh hardware decoder instead of reusing a broken one.
                if (renderer == null || video != null) decoderFailure = true
                false
            }
            if (recovered) return
        }
        if (s?.isLive == true) {
            if (e.errorCode == PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW) {
                val now = clockMs()
                if (lastBehindLiveWindowAtMs != Long.MIN_VALUE && now - lastBehindLiveWindowAtMs > BEHIND_LIVE_WINDOW_RESET_MS) {
                    behindLiveWindowRecoveries = 0
                }
                if (behindLiveWindowRecoveries < MAX_BEHIND_LIVE_WINDOW_RECOVERIES) {
                    behindLiveWindowRecoveries++
                    diagnostics.record("live_recovery ${e.errorCodeName}")
                    lastBehindLiveWindowAtMs = now
                    error = null
                    buffering = true
                    player?.let { p ->
                        p.seekToDefaultPosition()
                        p.prepare()
                        p.play()
                    }
                    syncAudioService()
                    return
                }
            }
            if (onLiveError(e)) {
                diagnostics.record("live_recovery ${e.errorCodeName}")
                error = null
                buffering = true
                syncAudioService()
                return
            }
        }
        networkFailure = e.errorCode == PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED ||
            e.errorCode == PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT
        decoderFailure = e.errorCode == PlaybackException.ERROR_CODE_DECODING_RESOURCES_RECLAIMED ||
            e.errorCode == PlaybackException.ERROR_CODE_DECODING_FAILED ||
            e.errorCode == PlaybackException.ERROR_CODE_DECODER_INIT_FAILED
        val recoverable = when (e.errorCode) {
            PlaybackException.ERROR_CODE_DECODER_INIT_FAILED,
            PlaybackException.ERROR_CODE_DECODING_RESOURCES_RECLAIMED,
            PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS,
            PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED,
            PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT,
            PlaybackException.ERROR_CODE_IO_UNSPECIFIED,
            PlaybackException.ERROR_CODE_DECODING_FAILED -> true
            else -> false
        }
        if (undecodable) return giveUpDecoding("播放失败：${e.errorCodeName}")
        val tvboxInterrupted = s != null && !s.isLive && s.source == Mode.TVBOX && vodStreamReady && interruptedStream(e)
        if (!tvboxInterrupted && recoverable && recoverVod()) return
        error = if (s != null && !s.isLive && interruptedStream(e)) {
            "播放中断：网络连接断开（${e.errorCodeName}），按确认键重试"
        } else {
            "播放失败：${e.errorCodeName}"
        }
        syncAudioService()
    }

    private fun recoverVod(): Boolean {
        val r = request ?: return false
        if (switching || pausedForSleep || endedFired || player?.playWhenReady != true ||
            session?.isLive != false
        ) return false
        return vodRecovery.tryRecover { onVodRecovery(r, (positionMs().coerceAtLeast(0) / 1000).toInt()) }
    }

    private fun checkVodStall(p: ExoPlayer, position: Long): Boolean {
        if (switching || endedFired || pausedForSleep || !p.playWhenReady || error != null
        ) {
            vodRecovery.resetObservation()
            return false
        }
        val frames = if (p.isPlaying && renderedFirstFrame && p.videoSize.width > 0) {
            p.videoDecoderCounters?.apply { ensureUpdated() }?.renderedOutputBufferCount
        } else null
        if (!vodRecovery.stalled(clockMs(), p.playbackState == Player.STATE_BUFFERING, position, frames)) return false
        networkFailure = p.playbackState == Player.STATE_BUFFERING
        if (recoverVod()) return true
        if (recoveryAttempts >= 2) {
            p.pause()
            buffering = false
            error = "持续卡顿，请重试或降低画质"
            return true
        }
        return false
    }

    internal fun checkLiveStall(playbackState: Int, playWhenReady: Boolean, nowMs: Long = clockMs()): Boolean {
        val triggered = liveStallTracker.observe(
            state = playbackState,
            isLive = session?.isLive == true,
            playWhenReady = playWhenReady,
            switching = switching,
            hasRenderedFirstFrame = renderedFirstFrame,
            nowMs = nowMs,
        )
        if (!triggered) return false
        return onLiveStall()
    }

    /**
     * Keep the video session while [backgroundVideoAudio] is on: playing, or paused as well when the
     * player's own switch turned it on (#758).
     */
    internal fun shouldKeepAliveOnSuspend(): Boolean {
        val p = player ?: return false
        val s = session ?: return false
        if (error != null || pausedForSleep) return false
        return backgroundVideoOverride == true || (backgroundVideoAudio && p.playWhenReady)
    }

    /** A video playing on with the app off screen decodes no frames and keeps the network awake (#752). */
    private fun applyBackgroundState(p: ExoPlayer, s: PlaySession) {
        val soundOnly = suspendedInBackground
        val params = p.trackSelectionParameters
        if ((C.TRACK_TYPE_VIDEO in params.disabledTrackTypes) != soundOnly) {
            p.trackSelectionParameters = params.buildUpon().setTrackTypeDisabled(C.TRACK_TYPE_VIDEO, soundOnly).build()
        }
        p.setWakeMode(wakeModeFor(s))
    }

    private fun wakeModeFor(s: PlaySession) =
        if (backgroundVideoAudio) C.WAKE_MODE_NETWORK else C.WAKE_MODE_NONE

    /**
     * Activity onStop: free video decoders, keep background audio running, or hold an on-demand video
     * paused for [backgroundHoldMs] when the caller allows it (#1067).
     */
    fun suspend(backgroundHoldMs: Long = 0L) {
        val p = player
        if (shouldKeepAliveOnSuspend()) {
            suspendedInBackground = true
            releaseForegroundMediaSession()
            if (p != null) {
                resumeAtMs = p.currentPosition
                resumePlaying = p.playWhenReady
                if (!switching && !endedFired) reportProgress(flush = true)
                session?.let { applyBackgroundState(p, it) }
            }
            syncAudioService()
            return
        }
        if (p != null) {
            resumeAtMs = p.currentPosition
            resumePlaying = p.playWhenReady
            if (!switching && !endedFired) reportProgress(flush = true)
            if (backgroundHoldMs > 0 && shouldHoldOnSuspend()) {
                return holdInBackground(p, backgroundHoldMs)
            }
        }
        releaseForBackground()
    }

    /** Frees the player, its decoders and the core session, for [resume] to open the title again. */
    private fun releaseForBackground() {
        suspendedInBackground = false
        stopAudioService()
        player?.let { p ->
            releasePlayer(p)
            player = null
            renderedFirstFrame = false
            vodStreamReady = false
            preserveSeriesFrame = false
        }
        progressJob?.cancel()
        firstFrameJob?.cancel()
        firstFrameJob = null
        closeLive()
        queuedNext = null
        closeCoreSession()
    }

    /**
     * A phone leaving an on-demand video for a moment keeps its player, buffer and core session,
     * paused, so returning plays on without a fresh `POST /api/v1/play` and a new buffer (#1067).
     * TVs, low-RAM phones and live streams are filtered by the caller/conditions.
     */
    private var backgroundHold: Job? = null
    internal val heldInBackground: Boolean get() = backgroundHold != null

    internal fun shouldHoldOnSuspend(): Boolean {
        val s = session ?: return false
        return player != null && !s.isLive && error == null && !pausedForSleep && !switching
    }

    private fun holdInBackground(p: ExoPlayer, holdMs: Long) {
        releaseForegroundMediaSession()
        p.playWhenReady = false
        isPlaying = false
        progressJob?.cancel()
        firstFrameJob?.cancel()
        firstFrameJob = null
        diagnostics.record("background_hold @${resumeAtMs}ms")
        backgroundHold?.cancel()
        backgroundHold = scope.launch(Dispatchers.Main) {
            delay(holdMs)
            backgroundHold = null
            diagnostics.record("background_hold_expired")
            releaseForBackground()
        }
    }

    /** Ends the hold now, as the system runs short of memory: the title opens again on [resume]. */
    fun releaseBackgroundHold() {
        val hold = backgroundHold ?: return
        hold.cancel()
        backgroundHold = null
        diagnostics.record("background_hold_released")
        releaseForBackground()
    }

    /**
     * When [suspend] tore down the core's PlayScope on `onStop`, returning to the foreground needs
     * a fresh `POST /api/v1/play` rather than re-preparing the closed session's stream URL.
     */
    internal fun reopenRequestAfterSuspend(): Pair<PlayRequest, Int?>? {
        val s = session ?: return null
        val r = request ?: return null
        if (s.sessionId.isEmpty() || player != null || activeCoreSessionId != null) return null
        val startAtSec = if (s.isLive) null else (resumeAtMs / 1000).toInt()
        return r to startAtSec
    }

    /** Activity onStart: rebuild the player if a session was torn down, or keep background audio running. */
    fun resume() {
        suspendedInBackground = false
        val s = session ?: return
        val held = backgroundHold?.also { it.cancel() } != null
        backgroundHold = null
        player?.let { p ->
            applyBackgroundState(p, s)
            if (held) {
                diagnostics.record("background_hold_resumed")
                p.playWhenReady = resumePlaying
                startProgressLoop()
                if (!renderedFirstFrame) startFirstFrameFallback(s.sessionId)
            }
            syncAudioService()
            syncForegroundMediaSession()
            return
        }
        if (client() == null) {
            error = "内核未就绪，请稍后重试"
            buffering = false
            return
        }
        renderedFirstFrame = false
        vodStreamReady = false
        preserveSeriesFrame = false
        firstFrameAnchorMs = resumeAtMs
        prepare(build(), s)
        if (s.danmaku.mode == DanmakuMode.LIVE) openLiveDanmaku(s)
        startProgressLoop()
        startFirstFrameFallback(s.sessionId)
        syncAudioService()
        syncForegroundMediaSession()
    }

    internal fun onVideoSize(size: VideoSize) {
        if (switching || session == null) return
        resolveMeasuredVideoAspect(size, session)?.let { measuredAspect = it }
    }

    internal fun onFirstFrameRendered() {
        if (switching || session == null) return
        if (firstFrameMs == null) firstFrameMs = (clockMs() - openedAt).coerceAtLeast(0)
        // Two consecutive items can have identical dimensions and no size-change callback.
        if (measuredAspect == null) player?.videoSize?.let(::onVideoSize)
        renderedFirstFrame = true
        vodStreamReady = true
        preserveSeriesFrame = false
        firstFrameJob?.cancel()
        firstFrameJob = null
    }

    internal fun checkFirstFrameFallback(isPlayingNow: Boolean, playbackState: Int, currentPositionMs: Long): Boolean {
        if (renderedFirstFrame || switching || session == null) return renderedFirstFrame
        if (!isPlayingNow || playbackState != Player.STATE_READY) return false
        if (currentPositionMs < firstFrameAnchorMs) firstFrameAnchorMs = currentPositionMs
        if (currentPositionMs - firstFrameAnchorMs >= FIRST_FRAME_FALLBACK_ADVANCE_MS) {
            onFirstFrameRendered()
            return true
        }
        return false
    }

    /** Appends a pre-resolved next episode to ExoPlayer so it buffers ahead and transitions seamlessly. */
    fun queueNext(forSessionId: String, nextSession: PlaySession, nextRequest: PlayRequest, autoAdvance: Boolean) {
        if (switching || session?.sessionId != forSessionId) return
        val existing = queuedNext
        if (existing != null &&
            existing.forSessionId == forSessionId &&
            existing.session.sessionId == nextSession.sessionId &&
            existing.queuedInPlayer == autoAdvance
        ) return
        val p = player
        if (p != null && p.mediaItemCount > 1) {
            p.removeMediaItems(1, p.mediaItemCount)
        }
        var queuedInPlayer = false
        if (autoAdvance && p != null && p.mediaItemCount >= 1) {
            runCatching { p.addMediaSource(mediaSource(nextSession)) }
                .onSuccess { queuedInPlayer = p.mediaItemCount > 1 }
                .onFailure { Log.w("Playback", "queue next episode failed: ${it.message}") }
        }
        queuedNext = QueuedNext(forSessionId, nextSession, nextRequest, queuedInPlayer)
    }

    /** Keeps ExoPlayer's queued next item in sync with sleep timer ("播完本集") and autoplay changes. */
    fun discardQueuedNext() {
        setSeamlessAutoAdvance(false)
        queuedNext = null
    }

    fun setSeamlessAutoAdvance(enabled: Boolean) {
        val next = queuedNext ?: return
        if (switching || session?.sessionId != next.forSessionId) return
        val p = player ?: return
        if (enabled && !next.queuedInPlayer) {
            if (p.mediaItemCount > 1) p.removeMediaItems(1, p.mediaItemCount)
            if (p.mediaItemCount >= 1) {
                runCatching { p.addMediaSource(mediaSource(next.session)) }
                    .onSuccess { queuedNext = next.copy(queuedInPlayer = p.mediaItemCount > 1) }
                    .onFailure { Log.w("Playback", "re-queue next episode failed: ${it.message}") }
            }
        } else if (!enabled && next.queuedInPlayer) {
            if (p.mediaItemCount > 1) p.removeMediaItems(1, p.mediaItemCount)
            queuedNext = next.copy(queuedInPlayer = false)
        }
    }

    /** Advances directly into the already-buffered next episode without stopping or blanking the surface. */
    fun tryAdvanceToQueuedNext(targetEpisodeIndex: Int): Boolean {
        val next = queuedNext ?: return false
        if (switching || !next.queuedInPlayer || next.session.currentEpisodeIndex != targetEpisodeIndex) return false
        val p = player ?: return false
        if (p.mediaItemCount <= 1) return false
        // ExoPlayer already points at the next item when the transition callback runs.
        queuedNext = next.copy(manualExit = EpisodeExit(positionMs(), durationMs(), false))
        p.seekToNextMediaItem()
        p.playWhenReady = true
        return true
    }

    private fun commitSeamlessTransition(p: ExoPlayer, next: QueuedNext, automatic: Boolean) {
        var previous = session
        val previousRequest = request
        if (previous != null && previousRequest != null && !endedFired) {
            val exit = episodeExit(automatic, previous.durationSec, next.manualExit)
            if (exit.finished) {
                markEpisodeWatched()
                previous = session
            }
            reportProgress(
                finished = exit.finished,
                flush = true,
                sessionOverride = previous,
                requestOverride = previousRequest,
                positionSecOverride = (exit.positionMs / 1000).toInt(),
                durationSecOverride = (exit.durationMs / 1000).toInt(),
            )
        }
        queuedNext = null
        if (p.currentMediaItemIndex > 0) {
            p.removeMediaItem(0)
        }
        replaceCoreSession(next.session.sessionId)
        vodRecovery.reset()
        openedAt = clockMs()
        firstFrameMs = null
        val sameItem = previous != null && previous.source == next.session.source && previous.id == next.session.id
        val sameSeries = previous?.source == next.session.source && next.session.source != Mode.BILI &&
            (sameItem || previousRequest?.id == next.request.id)
        if (!sameSeries) manualLandscape = null
        embeddedCues = emptyList()
        embeddedSubtitles = emptyList()
        session = next.session.keepingWatchedFrom(previous)
        request = next.request
        switching = false
        renderedFirstFrame = true
        error = null
        endedFired = false
        resumeAtMs = 0L
        firstFrameAnchorMs = 0L
        resumePlaying = p.playWhenReady
        buffering = p.playbackState == Player.STATE_BUFFERING
        isPlaying = p.isPlaying
        placeholderAspect = next.session.aspectRatio.takeIf { it > 0f } ?: videoAspect
        measuredAspect = null
        onVideoSize(p.videoSize)
        syncAudioGain(next.session, settings())
        loadOverlays(next.session)
        syncAudioService()
        syncForegroundMediaSession()
        onSeamlessTransition(session ?: next.session, next.request)
    }

    /** Reflects a like/collect/follow result in the open session. */
    fun updateActions(actions: dev.margbug.mydouyin.tv.core.PlayActions) {
        session = session?.copy(actions = actions)
    }

    fun togglePlayPause() {
        val p = player ?: return
        val s = session
        // Play on a failed or stalled on-demand stream starts it again instead of toggling a dead
        // player (#735). A switch that failed to resolve leaves the old player stopped: not that one.
        val playerFailed = p.playerError != null || p.playbackState != Player.STATE_IDLE
        if (error != null && playerFailed && s != null && !s.isLive) {
            if (s.source == Mode.TVBOX) {
                val positionMs = p.currentPosition.coerceAtLeast(0L)
                diagnostics.record("manual_retry @${positionMs}ms")
                if (onVodStreamError(
                        p.playerError ?: PlaybackException("manual retry", null, PlaybackException.ERROR_CODE_UNSPECIFIED),
                        positionMs,
                    )
                ) return
            }
            if (rebuildPlayer(s, "manual_retry", play = true)) return
        }
        playWhenReady(!p.playWhenReady || tvAudioFocus?.heldBack == true)
    }

    fun playWhenReady(playing: Boolean) {
        if (playing) {
            pausedForSleep = false
            tvAudioFocus?.playPressed()
        }
        player?.playWhenReady = playing
        if (!playing) {
            tvAudioFocus?.stopAsking()
            isPlaying = false
            if (!switching && !endedFired) reportProgress(flush = true)
        }
        syncAudioService()
    }

    /** Pauses playback for the sleep timer and prevents lifecycle resume from restarting audio. */
    fun pauseForSleep() {
        pausedForSleep = true
        resumePlaying = false
        boosted = false
        player?.let {
            it.setPlaybackSpeed(speed)
            it.playWhenReady = false
        }
        isPlaying = false
        if (!switching && !endedFired) reportProgress(flush = true)
        stopAudioService()
    }

    /** Resumes playback if a stream was paused mid-play by the sleep timer (not after episode end). */
    fun resumeFromSleep() {
        if (session == null || endedFired) return
        pausedForSleep = false
        resumePlaying = true
        player?.playWhenReady = true
        syncAudioService()
    }

    /** Handles the Stop button in [AudioPlaybackService]'s notification. */
    internal fun stopFromNotification() {
        val p = player
        resumePlaying = false
        boosted = false
        isPlaying = false
        buffering = false
        if (p != null) {
            resumeAtMs = p.currentPosition
            if (!switching && !endedFired) reportProgress(flush = true)
            p.playWhenReady = false
            if (suspendedInBackground) {
                releasePlayer(p)
                player = null
                renderedFirstFrame = false
                vodStreamReady = false
                preserveSeriesFrame = false
                progressJob?.cancel()
                firstFrameJob?.cancel()
                firstFrameJob = null
                closeLive()
                closeCoreSession()
            }
        }
        stopAudioService()
    }

    internal fun shouldRunAudioService(): Boolean {
        val s = session ?: return false
        if (error != null || pausedForSleep) return false
        if (!suspendedInBackground) return false
        if (switching) return audioServiceRunning
        val p = player ?: return false
        if (endedFired) return false
        return isPlaying || (p.playWhenReady && p.playbackState != Player.STATE_ENDED && p.playbackState != Player.STATE_IDLE)
    }

    /** Foreground standard Media3 MediaSession shared across phone, tablet and Android TV. */
    internal var mediaSession: MediaSession? = null
        private set

    private val foregroundSessionId = "justream-playback-${sessionSeq.incrementAndGet()}"
    internal val bitmapLoader = CoreBitmapLoader(client)
    private var sessionPlayerCache: Pair<ExoPlayer, Player>? = null

    /** The controller's player as Media3 MediaSession sees it (routes play/pause/skip/seek/metadata). */
    internal val sessionPlayer: Player?
        get() {
            val p = player ?: return null
            sessionPlayerCache?.let { (cached, wrapped) -> if (cached === p) return wrapped }
            return PlaybackSessionPlayer(p).also { sessionPlayerCache = p to it }
        }

    private fun syncForegroundMediaSession() {
        val sp = sessionPlayer
        if (sp == null || session == null || audioServiceRunning || suspendedInBackground) {
            releaseForegroundMediaSession()
            return
        }
        val current = mediaSession
        when {
            current == null -> mediaSession = runCatching {
                MediaSession.Builder(context, sp)
                    .setId(foregroundSessionId)
                    .setSessionActivity(openAppContentIntent(context))
                    .setBitmapLoader(bitmapLoader)
                    .build()
            }.getOrNull()
            current.player !== sp -> current.player = sp
        }
    }

    private fun releaseForegroundMediaSession() {
        mediaSession?.let { runCatching { it.release() } }
        mediaSession = null
    }

    private inner class PlaybackSessionPlayer(player: ExoPlayer) : StepSessionPlayer(
        player = player,
        canStep = { true },
        step = { onSkip(it) },
        metadata = { session?.let { playSessionMediaMetadata(client(), it, origin) } ?: MediaMetadata.EMPTY },
    ) {
        override fun getAvailableCommands(): Player.Commands {
            // The queue includes a private preloaded episode. Only JuStream may
            // replace it; system controllers step through onSkip instead.
            val commands = super.getAvailableCommands().buildUpon()
                .remove(Player.COMMAND_CHANGE_MEDIA_ITEMS)
                .remove(Player.COMMAND_SET_MEDIA_ITEM)
            if (session?.isLive == true) {
                commands.remove(Player.COMMAND_SEEK_IN_CURRENT_MEDIA_ITEM)
                    .remove(Player.COMMAND_SEEK_TO_MEDIA_ITEM)
                    .remove(Player.COMMAND_SEEK_TO_DEFAULT_POSITION)
                    .remove(Player.COMMAND_SEEK_BACK)
                    .remove(Player.COMMAND_SEEK_FORWARD)
            }
            return commands.build()
        }

        override fun getDuration(): Long = sessionDuration(super.getDuration())
        override fun getContentDuration(): Long = sessionDuration(super.getContentDuration())

        private fun sessionDuration(actual: Long): Long {
            if (session?.isLive == true) return C.TIME_UNSET
            return if (actual > 0) actual else durationMs().takeIf { it > 0 } ?: C.TIME_UNSET
        }

        override fun play() = this@PlaybackController.playWhenReady(true)
        override fun pause() = this@PlaybackController.playWhenReady(false)
        override fun setPlayWhenReady(playWhenReady: Boolean) = this@PlaybackController.playWhenReady(playWhenReady)
        override fun stop() = this@PlaybackController.stopFromNotification()

        override fun seekBack() {
            if (session?.isLive == true) return
            this@PlaybackController.seekBy(-(seekBackIncrement / 1000L).toInt().coerceAtLeast(1))
        }

        override fun seekForward() {
            if (session?.isLive == true) return
            this@PlaybackController.seekBy((seekForwardIncrement / 1000L).toInt().coerceAtLeast(1))
        }

        override fun seekTo(positionMs: Long) {
            if (session?.isLive == true) return
            this@PlaybackController.seekTo(positionMs)
        }

        override fun seekTo(mediaItemIndex: Int, positionMs: Long) {
            if (mediaItemIndex == currentMediaItemIndex) seekTo(positionMs)
        }
    }

    private fun syncAudioService() {
        val s = session
        if (s == null || !shouldRunAudioService()) {
            stopAudioService()
            return
        }
        if (switching && audioServiceRunning) return
        val title = s.title.ifBlank { origin?.title.orEmpty() }.ifBlank { "后台播放" }
        val subtitle = s.author.ifBlank { s.subtitle }
        val subtitleShown = subtitle.ifBlank { origin?.author.orEmpty() }.ifBlank { "正在后台播放" }
        val playing = isPlaying || (player?.playWhenReady == true && !switching)
        if (audioServiceRunning &&
            title == lastAudioNotifTitle &&
            subtitleShown == lastAudioNotifSubtitle &&
            playing == lastAudioNotifPlaying
        ) {
            return
        }
        // Hand the active MediaSession over to AudioPlaybackService while running in background.
        releaseForegroundMediaSession()
        AudioPlaybackService.attach(serviceBridge)
        if (AudioPlaybackService.startOrUpdate(context, title, subtitleShown, playing, canSkip = true)) {
            audioServiceRunning = true
            lastAudioNotifTitle = title
            lastAudioNotifSubtitle = subtitleShown
            lastAudioNotifPlaying = playing
        }
    }

    private fun stopAudioService() {
        if (!audioServiceRunning) return
        audioServiceRunning = false
        lastAudioNotifTitle = ""
        lastAudioNotifSubtitle = ""
        lastAudioNotifPlaying = false
        AudioPlaybackService.stop(context)
        if (!suspendedInBackground && player != null && session != null) {
            syncForegroundMediaSession()
        }
    }

    fun seekBy(seconds: Int) {
        val p = player ?: return
        val dur = p.duration.takeIf { it != C.TIME_UNSET } ?: Long.MAX_VALUE
        p.seekTo((p.currentPosition + seconds * 1000L).coerceIn(0, dur))
        progressRevision++
        vodRecovery.resetObservation()
        if (!switching && session?.source == Mode.HONGGUO) reportProgress(flush = true)
    }

    fun seekTo(positionMs: Long) {
        if (session?.isLive != false) return
        val duration = durationMs()
        if (duration > 0) {
            player?.seekTo(positionMs.coerceIn(0, duration)) ?: return
            progressRevision++
            vodRecovery.resetObservation()
            if (!switching && session?.source == Mode.HONGGUO) reportProgress(flush = true)
        }
    }

    fun setPlaybackSpeed(value: Float) {
        if (session?.isLive == true) return
        speedOverride = value
        player?.setPlaybackSpeed(rate)
    }

    fun boost(on: Boolean) {
        boosted = on && session?.isLive != true
        player?.setPlaybackSpeed(rate)
    }

    fun positionMs(): Long = player?.currentPosition ?: resumeAtMs
    fun durationMs(): Long = player?.duration?.takeIf { it != C.TIME_UNSET && it > 0 } ?: ((session?.durationSec ?: 0) * 1000L)

    fun selectSubtitle(track: SubtitleTrack?) {
        subtitleId = track?.id
        cues = null
        playTextTrack(null)
        if (track == null) return
        scope.launch {
            val text = runCatching { client()?.subtitleText(track.url) }.getOrNull() ?: return@launch
            val parsed = runCatching { withContext(Dispatchers.Default) { SubtitleParser.parse(text) } }.getOrNull() ?: return@launch
            if (subtitleId == track.id) cues = CueTrack(parsed, track.bilingual)
        }
    }

    /** Shows a subtitle inside the stream in place of one beside it. */
    fun selectEmbeddedSubtitle(track: EmbeddedSubtitle) {
        subtitleId = track.id
        cues = null
        playTextTrack(track.id)
    }

    /** The tracks came: the embedded subtitle picked last shows, or with no file beside the stream its default one. */
    private fun pickEmbeddedSubtitle() {
        if (embeddedSubtitles.isEmpty()) return
        val pick = embeddedSubtitles.firstOrNull { it.label == embeddedSubtitlePick() }
            ?: embeddedSubtitles.firstOrNull { it.default && session?.subtitles.isNullOrEmpty() }
        if (pick != null && settings().subtitlesEnabled) selectEmbeddedSubtitle(pick) else playTextTrack(null)
    }

    /** Has the player decode the text track [id] only, or with null none. */
    private fun playTextTrack(id: String?) {
        val p = player ?: return
        val params = p.trackSelectionParameters.buildUpon()
            .clearOverridesOfType(C.TRACK_TYPE_TEXT)
            .setTrackTypeDisabled(C.TRACK_TYPE_TEXT, id == null)
        if (id != null) {
            val (group, track) = parseEmbeddedAudioTrackId(id) ?: return
            val g = p.currentTracks.groups.getOrNull(group)
                ?.takeIf { it.type == C.TRACK_TYPE_TEXT && track in 0 until it.length }
                ?: return
            params.addOverride(TrackSelectionOverride(g.mediaTrackGroup, track))
        }
        p.trackSelectionParameters = params.build()
    }

    private val dialogueSeries = DialogueSeries()
    private var loudnessProcessor: LoudnessAudioProcessor? = null

    private fun useMstarRenderer(s: PlaySession?) =
        isTv && android.os.Build.VERSION.SDK_INT == 26 && s != null && !s.isLive &&
            s.source == Mode.HONGGUO && s.streamKind == StreamType.PROGRESSIVE

    private fun buildRenderersFactory() = object : TvRenderersFactory(context, useMstarRenderer(session), isTv && hasHisiliconDecoder) {
        override fun getCodecAdapterFactory() = super.getCodecAdapterFactory().startingIn { videoScaling }

        override fun buildAudioSink(context: Context, enableFloatOutput: Boolean, enablePlaybackParams: Boolean): DefaultAudioSink {
            // A previous player can still reset its sink after release times out.
            val processor = LoudnessAudioProcessor(dialogueSeries)
            loudnessProcessor = processor
            return DefaultAudioSink.Builder(context)
                .setAudioProcessors(arrayOf(processor))
                .build()
        }
    }.setEnableDecoderFallback(true)

    private fun syncAudioGain(s: PlaySession, prefs: TvSettings) {
        loudnessProcessor?.setSession(s, prefs.loudnessNorm, showsTv())
    }

    private var tvAudioFocus: TvAudioFocus? = null
    private var decoderSizeWatch: DecoderSizeWatch? = null
    /** This TV's system does not share audio focus (#1490): the players built from here on do not ask for it. */
    private var focusGivenUp = false

    private fun onFocusGivenUp() {
        focusGivenUp = true
        diagnostics.onFocusGivenUp()
    }

    private fun build(): ExoPlayer {
        val managesFocus = !(focusGivenUp && showsTv())
        // Media3 requests pause-on-duck only for speech. Keep USAGE_MEDIA and let
        // its focus suppression resume playback only if playWhenReady is still set.
        val contentType = if (showsTv()) C.AUDIO_CONTENT_TYPE_SPEECH else C.AUDIO_CONTENT_TYPE_MOVIE
        val renderers = buildRenderersFactory()
        var selector = hardwareOnlyVideoCodecSelector(MediaCodecSelector.DEFAULT)
        if (session.needsLegacyHevcWorkaround) selector = amlogicCodecSelector(selector)
        renderers.setMediaCodecSelector(selector)
        val lowRam = context.isLowRamDevice()
        val load = DefaultLoadControl.Builder()
            // On normal devices prioritize time so interleaved audio never starves video;
            // on low-RAM TV boxes enforce the 16 MiB cap so 4K streams cannot OOM.
            .setBufferDurationsMs(if (lowRam) 6_000 else 15_000, if (lowRam) 15_000 else 30_000, 1_000, 2_000)
            .setTargetBufferBytes(targetBufferBytes(lowRam))
            .setPrioritizeTimeOverSizeThresholds(!lowRam)
            .build()
        return ExoPlayer.Builder(context, renderers)
            .setLoadControl(load)
            .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(contentType).build(), managesFocus)
            .setHandleAudioBecomingNoisy(true)
            .setSeekBackIncrementMs(10_000)
            .setSeekForwardIncrementMs(10_000)
            .waitForSlowCodecRelease(context)
            .build()
            .also {
                it.addListener(listener)
                diagnostics.attach(it, managesFocus)
                tvAudioFocus = if (!managesFocus) null else TvAudioFocus(
                    it, showsTv, clockMs, ::onFocusGivenUp,
                    canAskAgain = { !switching && !pausedForSleep && !suspendedInBackground && !heldInBackground && error == null },
                    onAskAgain = { diagnostics.record("audio_focus_asked_again") },
                ).also(it::addListener)
                decoderSizeWatch = DecoderSizeWatch(isTv, ::onDecoderSizeUnsupported).also(it::addAnalyticsListener)
                it.videoScalingMode = videoScaling
                player = it
            }
    }

    private fun prepare(p: ExoPlayer, s: PlaySession) {
        syncAudioGain(s, settings())
        applyBackgroundState(p, s)
        if (s.isLive) p.setMediaSource(mediaSource(s)) else p.setMediaSource(mediaSource(s), resumeAtMs)
        p.setPlaybackSpeed(rate)
        p.playWhenReady = resumePlaying
        p.prepare()
    }

    private fun mediaSource(s: PlaySession): MediaSource {
        val core = checkNotNull(client()) { "core stopped" }
        val metaOrigin = origin?.takeIf { it.source == s.source && it.id == s.id }
        return buildMediaSource(core, s, playSessionMediaMetadata(core, s, metaOrigin))
    }

    private fun loadOverlays(s: PlaySession) {
        danmaku.clear()
        liveChatItems = emptyList()
        loadedSegments.clear()
        closeLive()
        val prefs = settings()
        applyDanmakuPrefs(prefs)
        if (s.danmaku.supported && prefs.danmakuEnabled) {
            when (s.danmaku.mode) {
                DanmakuMode.VOD -> loadSegmentFor(resumeAtMs)
                DanmakuMode.LIVE -> openLiveDanmaku(s)
                DanmakuMode.NONE -> Unit
            }
        }
        val track = if (prefs.subtitlesEnabled) {
            s.subtitles.firstOrNull { it.bilingual == prefs.subtitlesBilingual } ?: s.subtitles.firstOrNull()
        } else {
            null
        }
        selectSubtitle(track)
    }

    /** VOD danmaku come in 6-minute segments (`seg` = position / 360 s). */
    private fun loadSegmentFor(positionMs: Long) {
        if (!settings().danmakuEnabled) return
        val s = session ?: return
        val seg = (positionMs / SEGMENT_MS).toInt()
        val window = (seg - 1).coerceAtLeast(0)..seg + 1
        if (loadedSegments.keys.removeAll { it !in window }) {
            danmaku.retainWindow(window.first * SEGMENT_MS, (window.last + 1) * SEGMENT_MS)
        }
        for (i in seg..seg + 1) {
            if (i in loadedSegments) continue
            val token = Any()
            loadedSegments[i] = token
            scope.launch {
                val items = runCatching { client()?.danmaku(s.danmaku.endpoint, i) }.getOrNull() ?: run {
                    if (loadedSegments[i] === token) loadedSegments.remove(i)
                    return@launch
                }
                if (loadedSegments[i] === token && session?.sessionId == s.sessionId) danmaku.add(items)
            }
        }
    }

    private fun openLiveDanmaku(s: PlaySession) {
        val c = client() ?: return
        if (s.danmaku.wsEndpoint.isEmpty() || !settings().danmakuEnabled) return
        liveSocket = runCatching {
            c.danmakuSocket(s.danmaku.wsEndpoint, object : WebSocketListener() {
                override fun onMessage(webSocket: WebSocket, text: String) {
                    val items = parseLiveFrame(text)
                    if (items.isEmpty()) return
                    scope.launch(Dispatchers.Main) { onLiveFrame(s.sessionId, items) }
                }
            })
        }.getOrNull()
    }

    /** A live room's lines fly over the picture and join the chat list, blocked words left out of the chat. */
    internal fun onLiveFrame(sessionId: String, items: List<DanmakuItem>, nowMs: Long = SystemClock.uptimeMillis()) {
        if (session?.sessionId != sessionId) return
        items.forEach { danmaku.pushLive(it, nowMs) }
        if (showsTv()) return
        val chat = items.filterNot { danmaku.isBlocked(it.text) }
        if (chat.isNotEmpty()) {
            val combined = liveChatItems + chat
            val dropped = (combined.size - MAX_LIVE_CHAT).coerceAtLeast(0)
            liveChatOffset += dropped
            liveChatItems = if (dropped > 0) combined.subList(dropped, combined.size) else combined
        }
    }

    private fun closeLive() {
        liveSocket?.cancel()
        liveSocket = null
    }

    private fun replaceCoreSession(sessionId: String) {
        val previousCoreId = activeCoreSessionId
        val nextCoreId = sessionId.takeIf { it.isNotBlank() }
        activeCoreSessionId = nextCoreId
        if (previousCoreId != null && previousCoreId != nextCoreId) {
            closeCoreSession(previousCoreId)
        }
    }

    /** Density and the core's `danmakuBlock` words, which also clear blocked lines already on screen. */
    private fun applyDanmakuPrefs(prefs: TvSettings) {
        danmaku.density = prefs.danmakuDensity
        if (prefs.danmakuBlock == appliedBlockRules) return
        appliedBlockRules = prefs.danmakuBlock
        danmaku.setBlockRules(prefs.danmakuBlock)
        liveChatItems = liveChatItems.filterNot { danmaku.isBlocked(it.text) }
    }

    private fun closeCoreSession(sessionId: String? = activeCoreSessionId) {
        val id = sessionId?.takeIf { it.isNotBlank() } ?: return
        if (id == activeCoreSessionId) activeCoreSessionId = null
        val c = client() ?: return
        scope.launch {
            runCatching { c.closePlay(id) }.onFailure { Log.w("Playback", "closePlay($id) failed: ${it.message}") }
        }
    }

    private fun startFirstFrameFallback(sessionId: String) {
        firstFrameJob?.cancel()
        firstFrameJob = scope.launch(Dispatchers.Main.immediate) {
            while (isActive && !renderedFirstFrame && session?.sessionId == sessionId) {
                delay(FIRST_FRAME_POLL_MS)
                val p = player ?: continue
                if (session?.sessionId != sessionId) break
                if (checkFirstFrameFallback(p.isPlaying, p.playbackState, p.currentPosition)) break
            }
        }
    }

    private fun startProgressLoop() {
        progressJob?.cancel()
        progressJob = scope.launch(Dispatchers.Main.immediate) {
            launch {
                snapshotFlow { settings() }.collect { prefs ->
                    val s = session ?: return@collect
                    syncAudioGain(s, prefs)
                    applyDanmakuPrefs(prefs)
                    // Turning danmaku on mid-stream joins the live room or loads VOD segments; off releases them.
                    if (s.danmaku.supported && !switching) {
                        when (s.danmaku.mode) {
                            DanmakuMode.LIVE -> {
                                if (prefs.danmakuEnabled && liveSocket == null && player != null) openLiveDanmaku(s)
                                else if (!prefs.danmakuEnabled) closeLive()
                            }
                            DanmakuMode.VOD -> {
                                if (prefs.danmakuEnabled) loadSegmentFor(positionMs())
                                else if (loadedSegments.isNotEmpty()) {
                                    loadedSegments.clear()
                                    danmaku.clear()
                                }
                            }
                            DanmakuMode.NONE -> Unit
                        }
                    }
                    val p = player ?: return@collect
                    if (p.playbackParameters.speed != rate) p.setPlaybackSpeed(rate)
                }
            }
            var ticks = 0
            val freeze = VodFreezeTracker()
            val stall = VodStallTracker()
            while (isActive) {
                delay(1_000)
                val p = player ?: continue
                val s = session ?: continue
                if (s.danmaku.mode == DanmakuMode.VOD && s.danmaku.supported && settings().danmakuEnabled) loadSegmentFor(p.currentPosition)
                diagnostics.sample(p)
                if (s.isLive && checkLiveStall(p.playbackState, p.playWhenReady)) {
                    diagnostics.record("live_stall_recovery")
                } else if (error == null) {
                    val frames = if (p.isPlaying && p.audioFormat != null && p.videoFormat != null) {
                        p.videoDecoderCounters?.run {
                            ensureUpdated()
                            renderedOutputBufferCount
                        }
                    } else null
                    val now = clockMs()
                    val failure = when {
                        freeze.observe(now, p.currentPosition, frames) -> "video_freeze" to "视频画面冻结"
                        stall.observe(now, p.playWhenReady && p.playbackState == Player.STATE_BUFFERING, p.bufferedPosition - p.currentPosition) ->
                            "buffering_stall" to "已缓冲但解码器没有输出"
                        else -> null
                    }
                    if (failure != null) {
                        diagnostics.record(failure.first)
                        val recovered = if (s.isLive) {
                            decoderBroke = true
                            decoderFailure = true
                            onLiveError(PlaybackException(failure.second, null, PlaybackException.ERROR_CODE_DECODING_FAILED))
                        } else onVodCodecOrFreezeError(s, failure.first)
                        if (!recovered) {
                            p.pause()
                            giveUpDecoding("播放失败：${failure.second}")
                        }
                        continue
                    }
                }
                // Skip the outro: treat reaching it like the end.
                val dur = durationMs()
                val pos = p.currentPosition
                if (!s.isLive && checkVodStall(p, pos)) continue
                if (!switching) onProgressTick(s, pos, dur)
                if (!s.isLive && settings().skipIntroOutro && inOutro(pos, dur, s.skipOutroSec)) fireEnded()
                if (session === s && !switching && !s.isLive && dur > 0 && p.currentPosition >= dur - EPISODE_TAIL_MS) markEpisodeWatched()
                if (++ticks % 15 == 0 && p.isPlaying && !switching && !endedFired && session === s) reportProgress()
            }
        }
    }

    /** The title playing skips [introSec] and [outroSec] from now on (#1542). */
    internal fun setSkip(id: String, introSec: Int, outroSec: Int) {
        val s = session?.takeIf { it.id == id } ?: return
        session = s.copy(skipIntroSec = introSec, skipOutroSec = outroSec)
    }

    private fun fireEnded() {
        if (endedFired) return
        endedFired = true
        markEpisodeWatched()
        reportProgress(finished = true, flush = true)
        onEnded()
        syncAudioService()
    }

    /**
     * Shows the episode playing as played through in 选集 at once (#773). Only 红果 counts
     * episodes watched; core records the same from the progress reports.
     */
    internal fun markEpisodeWatched() {
        val s = session ?: return
        if (s.source != Mode.HONGGUO) return
        val ep = s.episodes.firstOrNull { it.index == s.currentEpisodeIndex } ?: return
        if (!ep.watched) session = s.copy(episodes = s.episodes.withWatched(setOf(ep.id)))
    }

    /** The last progress report sent; each waits for the one before, so they land in order. */
    internal var lastReport: Job? = null
        private set

    private fun reportProgress(
        finished: Boolean = false,
        flush: Boolean = false,
        sessionOverride: PlaySession? = null,
        requestOverride: PlayRequest? = null,
        positionSecOverride: Int? = null,
        durationSecOverride: Int? = null,
    ) {
        val s = sessionOverride ?: session ?: return
        val r = requestOverride ?: request ?: return
        if (s.isLive) return
        val c = client() ?: return
        val pos = positionSecOverride ?: (positionMs() / 1000).toInt()
        val dur = durationSecOverride ?: (durationMs() / 1000).toInt()
        val base = origin ?: MediaCard(source = s.source, id = s.id)
        val card = base.copy(
            title = s.title.ifEmpty { base.title },
            subtitle = s.subtitle.ifEmpty { base.subtitle },
            author = s.author.ifEmpty { base.author },
            cover = s.cover.ifEmpty { base.cover },
            isLive = s.isLive,
            isVertical = s.isVertical || base.isVertical,
            durationSec = dur,
            progressSec = pos,
            episode = if (s.episodes.isNotEmpty()) s.currentEpisodeIndex + 1 else base.episode,
            // A download's session lists only the episodes downloaded.
            totalEpisodes = s.episodes.size.takeIf { it > 0 && s.sessionId.isNotEmpty() } ?: base.totalEpisodes,
        )
        val episode = s.episodes.firstOrNull { it.index == s.currentEpisodeIndex }
        val report = ProgressReport(
            sessionId = s.sessionId,
            source = s.source,
            id = s.id,
            episodeIndex = r.episodeIndex.takeIf { s.episodes.isEmpty() } ?: s.currentEpisodeIndex,
            episodeId = if (s.source == Mode.HONGGUO) episode?.id ?: r.episodeId else "",
            ref = episode?.ref ?: 0,
            positionSec = pos,
            durationSec = dur,
            finished = finished,
            flush = flush,
            card = card,
        )
        // Keep a periodic report from landing after a later seek, switch or close.
        val previous = lastReport
        lastReport = scope.launch {
            previous?.join()
            reportMutex.withLock {
                runCatching { c.reportProgress(report) }.onFailure { Log.w("Playback", "progress report failed: ${it.message}") }
            }
        }
    }

    companion object {
        private val sessionSeq = AtomicInteger(0)
        const val SEGMENT_MS = 360_000L
        const val BOOST_SPEED = 2f
        const val FIRST_FRAME_POLL_MS = 100L
        const val FIRST_FRAME_FALLBACK_ADVANCE_MS = 150L
        /** How near its end an episode counts as played through, as core's hg.EpisodeTail (#745). */
        const val EPISODE_TAIL_MS = 5_000L
        const val LOW_RAM_TARGET_BUFFER_BYTES = 16 * 1024 * 1024
        const val DEFAULT_TARGET_BUFFER_BYTES = 32 * 1024 * 1024
        const val MAX_BEHIND_LIVE_WINDOW_RECOVERIES = 3
        const val BEHIND_LIVE_WINDOW_RESET_MS = 30_000L
        /** How many times a TVBox stream that broke mid-play is resolved again within [VOD_STREAM_RECOVERY_WINDOW_MS] (#1198). */
        const val MAX_VOD_STREAM_RECOVERIES = 3
        const val VOD_STREAM_RECOVERY_WINDOW_MS = 120_000L
        const val MAX_LIVE_CHAT = 80
        /** Long enough to answer a message and come back; short enough to give the memory back (#1067). */
        const val BACKGROUND_HOLD_MS = 90_000L

        /** Whether [positionMs] is in the last [outroSec] of an episode long enough to have them, as on the desktop. */
        internal fun inOutro(positionMs: Long, durationMs: Long, outroSec: Int): Boolean {
            val outroMs = outroSec * 1000L
            return outroMs > 0 && durationMs > outroMs + 30_000 && positionMs >= durationMs - outroMs
        }

        internal fun targetBufferBytes(isLowRamDevice: Boolean): Int =
            if (isLowRamDevice) LOW_RAM_TARGET_BUFFER_BYTES else DEFAULT_TARGET_BUFFER_BYTES

        /** The rates the speed pickers offer. */
        val SPEEDS = listOf(0.5f, 0.75f, 1f, 1.25f, 1.5f, 2f, 2.5f, 3f)

        internal fun normalizeDefaultSpeed(value: Float): Float = if (value in SPEEDS) value else 1f

        /** Best-guess stage aspect while a card is resolving, before the stream reports its dimensions. */
        internal fun expectedAspectFor(card: MediaCard): Float =
            if (card.isVertical && card.aspect == Aspect.LANDSCAPE) Aspect.VERTICAL.ratio else card.aspect.ratio

        /** A live frame is one danmaku object or a `{items:[...]}` batch. */
        fun parseLiveFrame(text: String): List<DanmakuItem> {
            val trimmed = text.trim()
            if (trimmed.isEmpty()) return emptyList()
            return if (trimmed.contains("\"items\"")) {
                runCatching { CoreJson.decodeFromString(DanmakuPage.serializer(), trimmed).items }.getOrNull()
                    ?: runCatching { listOf(CoreJson.decodeFromString(DanmakuItem.serializer(), trimmed)) }.getOrDefault(emptyList())
            } else {
                runCatching { listOf(CoreJson.decodeFromString(DanmakuItem.serializer(), trimmed)) }.getOrNull()
                    ?: runCatching { CoreJson.decodeFromString(DanmakuPage.serializer(), trimmed).items }.getOrDefault(emptyList())
            }
        }
    }
}

/** The Media3 source for [s]: the main player and the live grid's extra rooms open streams alike. */
@OptIn(UnstableApi::class)
internal fun buildMediaSource(core: CoreClient, s: PlaySession, metadata: MediaMetadata? = null): MediaSource {
    // Streams come from the core's loopback media server: its client skips the system proxy.
    val http = OkHttpDataSource.Factory(core.http).setDefaultRequestProperties(s.headers)
    val item = MediaItem.Builder().setMediaId(s.sessionId).setUri(s.streamUrl).apply {
        when (s.streamKind) {
            StreamType.HLS -> setMimeType(MimeTypes.APPLICATION_M3U8)
            StreamType.DASH -> setMimeType(MimeTypes.APPLICATION_MPD)
            StreamType.PROGRESSIVE -> Unit
        }
        if (s.isLive) setLiveConfiguration(MediaItem.LiveConfiguration.Builder().setTargetOffsetMs(4_000).build())
        metadata?.let(::setMediaMetadata)
    }.build()
    val video = when (s.streamKind) {
        StreamType.HLS -> HlsMediaSource.Factory(http).setAllowChunklessPreparation(true).createMediaSource(item)
        StreamType.DASH -> DashMediaSource.Factory(http).createMediaSource(item)
        StreamType.PROGRESSIVE -> ProgressiveMediaSource.Factory(http).createMediaSource(item)
    }
    if (s.audioUrl.isEmpty()) return video
    val audio = ProgressiveMediaSource.Factory(http).createMediaSource(MediaItem.fromUri(s.audioUrl))
    return MergingMediaSource(true, video, audio)
}
internal const val EMBEDDED_AUDIO_TRACK_PREFIX = "exo:"

internal fun parseEmbeddedAudioTrackId(id: String): Pair<Int, Int>? {
    if (!id.startsWith(EMBEDDED_AUDIO_TRACK_PREFIX)) return null
    val parts = id.removePrefix(EMBEDDED_AUDIO_TRACK_PREFIX).split(':')
    if (parts.size != 2) return null
    val groupIndex = parts[0].toIntOrNull() ?: return null
    val trackIndex = parts[1].toIntOrNull() ?: return null
    if (groupIndex < 0 || trackIndex < 0) return null
    return groupIndex to trackIndex
}

/** A subtitle track inside the stream; [label] is unique in it. */
data class EmbeddedSubtitle(val id: String, val label: String, val default: Boolean = false)

/** The stream's subtitles, but not the closed captions Media3 supposes in every HLS stream. */
@OptIn(UnstableApi::class)
internal fun extractEmbeddedSubtitles(tracks: Tracks): List<EmbeddedSubtitle> {
    val out = mutableListOf<EmbeddedSubtitle>()
    tracks.groups.forEachIndexed { groupIndex, group ->
        if (group.type != C.TRACK_TYPE_TEXT) return@forEachIndexed
        for (trackIndex in 0 until group.length) {
            val format = group.getTrackFormat(trackIndex)
            if (!group.isTrackSupported(trackIndex) || format.sampleMimeType in CLOSED_CAPTIONS) continue
            val label = embeddedSubtitleLabel(format, out.size + 1)
            out += EmbeddedSubtitle(
                id = "$EMBEDDED_AUDIO_TRACK_PREFIX$groupIndex:$trackIndex",
                label = if (out.any { it.label == label }) "$label ${out.size + 1}" else label,
                default = format.selectionFlags and C.SELECTION_FLAG_DEFAULT != 0,
            )
        }
    }
    return out
}

private val CLOSED_CAPTIONS = setOf(MimeTypes.APPLICATION_CEA608, MimeTypes.APPLICATION_CEA708)

/** Name, language and kind, as 简体中文 · 中文 (PGS). */
@OptIn(UnstableApi::class)
private fun embeddedSubtitleLabel(format: Format, ordinal: Int): String {
    val language = format.language?.takeIf { it != C.LANGUAGE_UNDETERMINED }?.let { Locale.forLanguageTag(it).getDisplayName(Locale.CHINA) }
    val name = listOfNotNull(format.label?.trim(), language).filter { it.isNotEmpty() }.distinct().joinToString(" · ").ifEmpty { "字幕 $ordinal" }
    // Media3 turns every kind into its own cues as it reads them, and keeps the original in codecs.
    val mime = if (format.sampleMimeType == MimeTypes.APPLICATION_MEDIA3_CUES) format.codecs else format.sampleMimeType
    val kind = when (mime) {
        MimeTypes.APPLICATION_PGS -> "PGS"
        MimeTypes.APPLICATION_VOBSUB -> "VobSub"
        MimeTypes.APPLICATION_DVBSUBS -> "DVB"
        MimeTypes.TEXT_SSA -> "ASS"
        MimeTypes.APPLICATION_SUBRIP -> "SRT"
        else -> "文本"
    }
    return "$name ($kind)"
}

/** What a decoder's declared support is judged by, the same for every episode at one quality. */
private val Format.decodeKey: String get() = "$sampleMimeType $codecs ${lines()}"

/** A video format's lines (its short side: 1080 for 1922×1080), or null when it has no size. */
private fun Format.lines(): Int? = minOf(width, height).takeIf { it > 0 }
