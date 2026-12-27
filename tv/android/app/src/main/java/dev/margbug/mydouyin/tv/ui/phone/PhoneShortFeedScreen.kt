package dev.margbug.mydouyin.tv.ui.phone

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.res.Configuration
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.DownloadRequest
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.authorAvatarUrl
import dev.margbug.mydouyin.tv.core.episodeIndex
import dev.margbug.mydouyin.tv.core.isDynamicPostCard
import dev.margbug.mydouyin.tv.core.isUserCard
import dev.margbug.mydouyin.tv.image.downloadCover
import dev.margbug.mydouyin.tv.player.DanmakuLayer
import dev.margbug.mydouyin.tv.player.FeedPoolEntry
import dev.margbug.mydouyin.tv.player.PhoneFeedPlayerPool
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.SHORT_SLIDE_NEIGHBOR_TAG
import dev.margbug.mydouyin.tv.player.ShortSlide
import dev.margbug.mydouyin.tv.player.SpeedBoostBadge
import dev.margbug.mydouyin.tv.player.TouchPlayerHeader
import dev.margbug.mydouyin.tv.player.TouchPlayerSurface
import dev.margbug.mydouyin.tv.player.touchDanmakuArea
import dev.margbug.mydouyin.tv.player.StageTap
import dev.margbug.mydouyin.tv.player.TouchStageGestures
import dev.margbug.mydouyin.tv.player.VerticalPan
import dev.margbug.mydouyin.tv.player.shortFeedTap
import dev.margbug.mydouyin.tv.player.TouchStageLayout
import dev.margbug.mydouyin.tv.player.WarmSlotFrame
import dev.margbug.mydouyin.tv.player.coverContentScale
import dev.margbug.mydouyin.tv.player.feedPoolCapacity
import dev.margbug.mydouyin.tv.player.forVideo
import dev.margbug.mydouyin.tv.player.isLowRamDevice
import dev.margbug.mydouyin.tv.player.resolveTouchStageLayout
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.LocalFillsScreen
import dev.margbug.mydouyin.tv.player.rememberChromeVisible
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.LocalInMultiWindow
import dev.margbug.mydouyin.tv.ui.LocalTouchLayout
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.ShortDrawerTab
import dev.margbug.mydouyin.tv.ui.TouchLayout
import dev.margbug.mydouyin.tv.ui.designsystem.LocalPhoneSwipeBack
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSwipeBackRulesEffect
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.formatTime
import dev.margbug.mydouyin.tv.ui.reservationOnly
import dev.margbug.mydouyin.tv.ui.sleepTimerButtonLabel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlin.math.roundToInt
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlin.math.abs

/** The video's own pieces, which stay in PlayerScreens: the stage (surface, cover, danmaku, captions) and the wheel. */
internal class ShortStageSlots(
    val stage: @Composable (coverUrl: String, modifier: Modifier, raisedSubtitles: Boolean, layout: TouchStageLayout) -> Unit,
    val wheel: @Composable (blocked: () -> Boolean) -> Modifier,
)

/**
 * Where the feed's sheets, swipes and back go. The full-screen player reaches them through the
 * remote state machine; the feed embedded in a Discover tab keeps its sheet phase itself and has
 * no back of its own (the tabs are its way out).
 */
internal class ShortFeedHost(
    val embedded: Boolean,
    val phase: ShortPhase,
    val drawerTab: ShortDrawerTab,
    /** True while this layer takes touches: nothing above it, no sheet open. */
    val interactive: Boolean,
    val openDrawer: (ShortDrawerTab) -> Unit,
    val openOptions: () -> Unit,
    val closeSheet: () -> Unit,
    val step: (Int) -> Unit,
    val back: (() -> Unit)?,
)

/**
 * The phone short feed, as iOS `ShortFeedViewController`: a full-bleed page with the caption and a
 * hairline scrubber at the bottom, the action rail on the right, the 暂停手势 tap to pause and the other
 * to show or hide the controls (or like), hold for 2×, swipe up/down for the next page, pinch for clean screen, a right-edge swipe to the
 * creator, and sheets for comments, episodes and share/more. A warm pool keeps frame 0 of the next
 * page so a swipe lands on a picture. This is the full-screen player; [EmbeddedPhoneShortFeed] is the
 * same feed inside a Discover tab.
 */
@Composable
internal fun PhoneShortFeedScreen(vm: AppViewModel, state: RemoteState.ShortFeed, slots: ShortStageSlots) {
    val fills = LocalFillsScreen.current
    DisposableEffect(fills) {
        fills.value = true
        onDispose { fills.value = false }
    }
    val host = ShortFeedHost(
        embedded = false,
        phase = state.phase,
        drawerTab = vm.shortDrawerTab,
        interactive = vm.remote is RemoteState.ShortFeed && state.phase == ShortPhase.FEED_PLAYING,
        openDrawer = vm::openShortDrawer,
        openOptions = { vm.intent(UiIntent.OpenPlaybackOptions) },
        closeSheet = { if ((vm.remote as? RemoteState.ShortFeed)?.phase == state.phase) vm.intent(UiIntent.PickedFromList) },
        step = { step -> vm.onKey(KeyInput(if (step > 0) RemoteKey.DOWN else RemoteKey.UP)) },
        back = { vm.onKey(KeyInput(RemoteKey.BACK)) },
    )
    ShortFeedContent(vm, host, slots)
}

/**
 * The swipe feed of Discover's 推荐 / For You / 刷剧 (iOS embedded `ShortFeedViewController`): it
 * plays [cards] on the shared player while the tabs stay, under the shell's dark floating header,
 * from the video it was left on; a pull down on the first video reloads the channel. Leaving the
 * channel, the tab or the app's tabs for a page stops it.
 */
@Composable
internal fun EmbeddedPhoneShortFeed(vm: AppViewModel, mode: Mode, cards: List<MediaCard>) {
    val channel = vm.channelId ?: return
    val feedKey = vm.feedKey(mode, channel)
    val owner = remember { Any() }
    val first = cards.firstOrNull { !it.reservationOnly() && !it.isUserCard && !it.isDynamicPostCard }
    val onTop = vm.remote is RemoteState.Browse
    LaunchedEffect(feedKey, first, onTop) {
        if (onTop && first != null) vm.startEmbeddedShortFeed(feedKey, cards, owner)
    }
    DisposableEffect(owner) { onDispose { vm.stopEmbeddedShortFeed(owner) } }

    var phase by remember(feedKey) { mutableStateOf(ShortPhase.FEED_PLAYING) }
    var drawerTab by remember(feedKey) { mutableStateOf(ShortDrawerTab.COMMENTS) }
    val playing = vm.embeddedFeedKey == feedKey && vm.playbackQueue?.feedKey == feedKey
    val refreshing = vm.feeds[feedKey]?.load is Load.Loading
    Box(Modifier.fillMaxSize().background(Color.Black)) {
        if (!playing) {
            val coverOf = LocalCoverUrl.current
            first?.let { Cover(coverOf(it), Modifier.matchParentSize(), alpha = 0.6f) }
            PhoneText(
                if (first == null && !refreshing) "这个频道还没有视频" else "加载中…",
                Modifier.align(Alignment.Center),
                style = onVideo(PhoneTypography.label),
            )
            return@Box
        }
        val host = ShortFeedHost(
            embedded = true,
            phase = phase,
            drawerTab = drawerTab,
            interactive = vm.remote is RemoteState.Browse && phase == ShortPhase.FEED_PLAYING,
            openDrawer = { tab ->
                drawerTab = tab
                phase = ShortPhase.SIDE_DRAWER
            },
            openOptions = { phase = ShortPhase.OPTIONS },
            closeSheet = { phase = ShortPhase.FEED_PLAYING },
            step = { delta ->
                if (delta < 0 && vm.playbackQueue?.index == 0) vm.refreshEmbeddedShortFeed(feedKey) else vm.stepShortFeed(delta)
            },
            back = null,
        )
        ShortFeedContent(vm, host, embeddedStageSlots(vm))
        if (refreshing) {
            TopPill(
                "正在刷新…",
                Modifier.align(Alignment.TopCenter).windowInsetsPadding(WindowInsets.statusBars).padding(top = 60.dp),
            )
        }
    }
}

/** The shell's floating header over the embedded feed, under the status bar. */
private val EmbeddedHeaderHeight = 60.dp

/**
 * The embedded feed's stage: the cover until the first frame, then the shared player's surface, and
 * the video's danmaku below the shell's header (#1008), or from the top in landscape without one (#1458).
 */
@Composable
private fun embeddedStageSlots(vm: AppViewModel): ShortStageSlots = remember(vm) {
    ShortStageSlots(
        stage = { coverUrl, modifier, _, layout ->
            val pb = vm.playback
            Box(modifier, contentAlignment = layout.alignment) {
                val sized = layout.stageSize?.let { Modifier.padding(top = layout.topPadding).size(it) } ?: Modifier.fillMaxSize()
                TouchPlayerSurface(pb, sized, layout.mode)
                if (!pb.renderedFirstFrame && coverUrl.isNotBlank()) Cover(coverUrl, sized, contentScale = layout.coverScale)
                val landscape = LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE
                DanmakuLayer(
                    pb, vm.settings, pb.session?.isLive == true,
                    Modifier.align(Alignment.TopCenter)
                        .touchDanmakuArea(header = if (landscape && vm.cleanScreenChromeHidden) 0.dp else EmbeddedHeaderHeight),
                )
                // The hold for 2× shows its badge here too, under the shell's header (#1070).
                if (pb.boosted) {
                    SpeedBoostBadge(
                        Modifier.align(Alignment.TopCenter)
                            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                            .padding(top = EmbeddedHeaderHeight + 12.dp),
                    )
                }
            }
        },
        wheel = { Modifier },
    )
}

@Composable
private fun ShortFeedContent(vm: AppViewModel, host: ShortFeedHost, slots: ShortStageSlots) {
    val pb = vm.playback
    val session = pb.session
    val queue = vm.playbackQueue
    val card = queue?.current
    val coverOf = LocalCoverUrl.current
    val coverUrl = card?.let(coverOf) ?: session?.cover.orEmpty()
    val drawer = host.phase == ShortPhase.SIDE_DRAWER && session != null
    val options = host.phase == ShortPhase.OPTIONS && session != null
    var clean by rememberSaveable { mutableStateOf(false) }
    // The tap that does not pause hides the controls, and shows them again (#868).
    var hidden by rememberSaveable { mutableStateOf(false) }
    val mode = shortCellMode(session, card, embedded = host.embedded || (queue?.cards?.size ?: 0) > 1)
    val live = session?.isLive == true
    val canShowProgress = session != null && !live
    var seekRevision by remember(session?.sessionId) { mutableIntStateOf(0) }
    var scrubMs by remember(session?.sessionId) { mutableStateOf<Long?>(null) }
    var scrubStartMs by remember(session?.sessionId) { mutableLongStateOf(0L) }
    fun seekTo(targetMs: Long) {
        pb.seekTo(targetMs)
        seekRevision++
    }
    // The tablet's 全屏 button folds the sidebar and channel strip away while keeping the controls (#894).
    var fullScreen by rememberSaveable { mutableStateOf(false) }
    val fullScreenButton = host.embedded && LocalTouchLayout.current == TouchLayout.Tablet
    BackHandler(enabled = fullScreen) { fullScreen = false }
    // In the embedded feed, clean screen also hides the shell's header and the tablet sidebar (#866).
    val hideShell = host.embedded && (clean || hidden || fullScreen)
    DisposableEffect(hideShell) {
        vm.cleanScreenChromeHidden = hideShell
        onDispose { vm.cleanScreenChromeHidden = false }
    }
    fun setClean(on: Boolean) {
        if (clean == on) return
        clean = on
        vm.showToast(if (on) "已进入清屏，双指捏合可退出" else "已退出清屏")
    }
    fun toggleControls() {
        if (clean) setClean(false) else hidden = !hidden
    }

    val pool = rememberWarmPool(vm, queue?.cards, queue?.index, multiEpisode = (session?.episodes?.size ?: 0) > 1)
    val haptics = LocalHapticFeedback.current
    // Full-screen landscape on a phone pans brightness and volume at its sides (#1081).
    val meters = rememberStageMeters()
    DisposableEffect(meters) { onDispose { meters.restoreBrightness() } }
    val phoneFullWindow = LocalTouchLayout.current == TouchLayout.Phone && !LocalInMultiWindow.current
    val gestures = host.interactive && session != null
    val slideScope = rememberCoroutineScope()
    val slide = remember(vm) {
        ShortSlide(slideScope, { vm.playbackQueue }) { dir ->
            (vm.playback.session?.episodes?.size ?: 0) <= 1 &&
                vm.playbackQueue?.let { it.cards.getOrNull(it.index + dir) } != null
        }
    }
    LaunchedEffect(vm.playbackQueue?.index, card) { slide.follow() }

    // The pushed feed follows a swipe back (iOS: 44pt edge, or anywhere the page leaves the drag),
    // except in clean screen, while scrubbing, under its drawer or options, or from the scrubber zone.
    val swipeBack = !host.embedded && LocalPhoneSwipeBack.current != null
    val bottomGuardPx = with(LocalDensity.current) { SHORT_SWIPE_BACK_BOTTOM_GUARD.toPx() }
    if (swipeBack) {
        val outsideScrubber = { at: Offset -> at.y < slide.height - bottomGuardPx }
        PhoneSwipeBackRulesEffect(
            blocked = clean || scrubMs != null || drawer || options || !gestures,
            shouldBegin = outsideScrubber,
            allowFullWidth = outsideScrubber,
        )
    }

    BoxWithConstraints(
        Modifier.fillMaxSize().background(Color.Black).then(slots.wheel { scrubMs != null })
            .pointerInput(vm) {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                    vm.showPlayerChrome()
                }
            }
            .then(
                if (!gestures) Modifier else Modifier.feedEdgeGestures(
                    onPinch = { out ->
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        setClean(out)
                    },
                    // The swipe-back container moves the page with the finger instead.
                    onBack = if (swipeBack) null else host.back,
                ),
            ),
    ) {
        val portrait = maxHeight >= maxWidth
        slide.height = constraints.maxHeight.toFloat()
        val topSafeInset = with(LocalDensity.current) {
            WindowInsets.statusBars.union(WindowInsets.displayCutout).getTop(this).toDp()
        }
        // The embedded feed sits under the shell's floating header.
        val topChrome = topSafeInset + if (host.embedded) 60.dp else 52.dp
        val layout = resolveTouchStageLayout(vm.settings.shortVideoScale.forVideo(pb.isLandscapeVideo), maxWidth, maxHeight, pb.videoAspect, topSafeInset)
        if (!portrait && !layout.fillsParent && !vm.settings.oledPureBlack && coverUrl.isNotEmpty()) {
            Cover(coverUrl, Modifier.matchParentSize().blur(48.dp), alpha = 0.32f)
            Box(Modifier.matchParentSize().background(Color(0x66000000)))
        }
        if (slide.moving) {
            val q = vm.playbackQueue
            for (side in listOf(-1, 1)) {
                val neighbor = q?.cards?.getOrNull(q.index + side) ?: continue
                Box(
                    Modifier.matchParentSize()
                        .offset { IntOffset(0, (slide.offset + side * slide.height).roundToInt()) }
                        .testTag(SHORT_SLIDE_NEIGHBOR_TAG)
                        .background(Color.Black),
                ) {
                    val scale = vm.settings.shortVideoScale.forVideo(PlaybackController.expectedAspectFor(neighbor) > 1f)
                    Cover(coverOf(neighbor), Modifier.fillMaxSize(), contentScale = scale.coverContentScale())
                }
            }
        }
        slots.stage(coverUrl, Modifier.matchParentSize().offset { IntOffset(0, slide.offset.roundToInt()) }, !clean, layout)
        WarmFrame(pool, vm, Modifier.matchParentSize().offset { IntOffset(0, slide.offset.roundToInt()) })

        // Landscape playback hides the status bar, so pulling the shade down from the top edge reaches the
        // stage; a swipe that starts in the top bar band never steps the feed (#882).
        val stepBandPx = with(LocalDensity.current) { if (portrait) 0f else topChrome.toPx() }
        val hearts = remember { mutableStateListOf<HeartBurst>() }
        var userPaused by remember(session?.sessionId) { mutableStateOf(false) }
        LaunchedEffect(pb.isPlaying) { if (pb.isPlaying) userPaused = false }
        if (gestures) {
            StageGestures(
                vm, live,
                onPause = {
                    val pausing = pb.player?.playWhenReady == true
                    pb.togglePlayPause()
                    userPaused = pausing
                },
                onToggleControls = ::toggleControls,
                onHeart = { hearts += it },
                onSeek = ::seekTo,
                onStep = host.step,
                stepsFrom = { at -> at.y >= stepBandPx },
                slide = slide,
                verticalPan = if (portrait || !phoneFullWindow) null else { at, stage ->
                    feedMeterAt(at.x / stage.width.coerceAtLeast(1))?.let {
                        meters.begin(it, stage.height.toFloat())
                    }
                },
                modifier = Modifier.matchParentSize(),
            )
        }
        hearts.toList().forEach { burst -> key(burst.id) { HeartBurstView(burst) { hearts.remove(burst) } } }

        if (userPaused) {
            PhoneIcon(PhoneIcons.Play, "已暂停", Modifier.align(Alignment.Center).size(64.dp), tint = Color(0xCCFFFFFF))
        }
        val controls = rememberChromeVisible(
            vm, pinned = userPaused || drawer || options || scrubMs != null || pb.error != null,
            continuousFeed = true,
        )
        val chrome = !clean && !hidden && !drawer && !options && (host.embedded || controls)
        val progressState = rememberShortProgress(
            pb = pb,
            sessionId = session?.sessionId,
            revision = seekRevision,
            active = canShowProgress && (chrome || scrubMs != null),
        )
        scrubMs?.let { target ->
            val (_, durationMs) = progressState.value
            ScrubClockPill(scrubClockText(target, durationMs, scrubStartMs), Modifier.align(Alignment.Center))
        }
        meters.shown?.let { (kind, value) -> MeterPill(kind, value, Modifier.align(Alignment.Center)) }

        val paused = userPaused || !pb.isPlaying && pb.player?.playWhenReady == false
        // 红果隐藏进度条 (#1500): pausing brings the bar back to seek with, and it stays while a finger is on it.
        val progressHidden = vm.hongguoProgressHidden && session?.source == Mode.HONGGUO && !paused && scrubMs == null
        if (clean) {
            // Landscape keeps the whole picture: the controls' tap or a pinch leaves clean screen (#882).
            if (portrait) {
                ExitCleanPill(
                    { setClean(false) },
                    Modifier.align(Alignment.BottomCenter)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
                        .padding(bottom = 24.dp),
                )
            }
        } else if (chrome && session != null) {
            if (mode == ShortCellMode.LIVE) {
                LiveStreamerPill(
                    name = session.author.ifBlank { card?.author.orEmpty() },
                    avatarUrl = avatarFor(vm, session, card),
                    likes = session.actions.likeCount,
                    canFollow = session.actions.canFollow,
                    followed = session.actions.followed,
                    onFollow = { vm.interact(InteractAction.FOLLOW) },
                    onOpen = null,
                    modifier = Modifier.align(Alignment.TopStart).padding(start = 12.dp, top = topChrome),
                )
            }
            ShortBottomChromeHost(
                vm = vm,
                session = session,
                card = card,
                mode = mode,
                host = host,
                canShowProgress = canShowProgress,
                progressState = progressState,
                progressHidden = progressHidden,
                scrubMs = scrubMs,
                onScrub = { target ->
                    if (target != null && scrubMs == null) scrubStartMs = progressState.value.first
                    scrubMs = target
                },
                onSeek = ::seekTo,
                modifier = Modifier.align(Alignment.BottomCenter),
            )
            if (fullScreenButton) {
                PhoneIconButton(
                    if (fullScreen) PhoneIcons.Minimize else PhoneIcons.Maximize,
                    if (fullScreen) "退出全屏" else "全屏观看",
                    { fullScreen = !fullScreen },
                    Modifier.align(Alignment.TopEnd)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.End))
                        .padding(12.dp),
                    size = 40.dp,
                    containerColor = Color(0x66000000),
                    borderColor = Color(0x47FFFFFF),
                    tint = Color.White,
                )
            }
        }


        if (!host.embedded) {
            TouchPlayerHeader(
                pb, "", (chrome || session == null),
                Modifier.align(Alignment.TopCenter),
                autoLandscape = true,
                orientationPref = vm.touchOrientation,
                onFullScreen = { setClean(true) },
            ) { host.back?.invoke() }
        }

        if (options) {
            FeedSheet(host.embedded) {
                PhoneShortMoreSheet(
                    session = session,
                    speed = pb.speed,
                    scale = vm.settings.shortVideoScale,
                    clean = clean,
                    actions = moreActions(vm, session, card, LocalContext.current) { setClean(!clean) },
                    onDismiss = host.closeSheet,
                )
            }
        } else if (drawer) {
            FeedSheet(host.embedded) { ShortDrawerSheet(vm, session, host) }
        }
    }
}

/** The embedded feed's sheets go to the root host, above the shell's floating header. */
@Composable
private fun FeedSheet(embedded: Boolean, content: @Composable () -> Unit) {
    if (embedded) PhoneRootSheet(content) else content()
}

/**
 * Two-finger pinch out enters clean screen and pinch in leaves it (iOS `handlePinch`, 1.15 / 0.88);
 * a rightward swipe from the left edge goes
 * back. Watched before the stage's own gestures, and claimed only past those thresholds, so taps,
 * seeks and the bottom scrubber keep working.
 */
private fun Modifier.feedEdgeGestures(
    onPinch: (out: Boolean) -> Unit,
    onBack: (() -> Unit)?,
): Modifier = pointerInput(onBack != null) {
    val edge = 28.dp.toPx()
    val bottomGuard = 96.dp.toPx()
    val swipe = 56.dp.toPx()
    awaitEachGesture {
        val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
        val inBand = down.position.y < size.height - bottomGuard
        val fromLeft = onBack != null && inBand && down.position.x < edge
        var zoom = 1f
        var pinched = false
        var claimed = false
        var dx = 0f
        while (true) {
            val event = awaitPointerEvent(PointerEventPass.Initial)
            val pressed = event.changes.filter { it.pressed }
            if (pressed.isEmpty()) break
            if (pressed.size >= 2) {
                zoom *= event.calculateZoom()
                event.changes.forEach { it.consume() }
                if (!pinched && (zoom > CLEAN_ENTER_ZOOM || zoom < CLEAN_EXIT_ZOOM)) {
                    pinched = true
                    onPinch(zoom > CLEAN_ENTER_ZOOM)
                }
                continue
            }
            if (!fromLeft) continue
            val change = event.changes.firstOrNull { it.id == down.id } ?: continue
            dx = change.position.x - down.position.x
            val dy = change.position.y - down.position.y
            if (!claimed && abs(dx) > viewConfiguration.touchSlop && abs(dx) > abs(dy)) claimed = true
            if (claimed) change.consume()
        }
        if (!claimed || pinched) return@awaitEachGesture
        if (fromLeft && dx > swipe) onBack()
    }
}

/** iOS `isPointInBottomScrubberZone`: a swipe back never starts over the bottom scrubber. */
private val SHORT_SWIPE_BACK_BOTTOM_GUARD = 96.dp

private const val CLEAN_ENTER_ZOOM = 1.15f
private const val CLEAN_EXIT_ZOOM = 0.88f

@Composable
private fun ShortBottomChromeHost(
    vm: AppViewModel,
    session: PlaySession,
    card: MediaCard?,
    mode: ShortCellMode,
    host: ShortFeedHost,
    canShowProgress: Boolean,
    progressState: State<Pair<Long, Long>>,
    progressHidden: Boolean,
    scrubMs: Long?,
    onScrub: (Long?) -> Unit,
    onSeek: (Long) -> Unit,
    modifier: Modifier = Modifier,
) {
    val (positionMs, durationMs) = progressState.value
    val hasProgress = canShowProgress && durationMs > 0L
    ShortBottomChrome(
        vm, session, card, mode, host,
        positionMs = positionMs,
        durationMs = if (hasProgress) durationMs else 0L,
        progressHidden = progressHidden,
        scrubMs = scrubMs,
        onScrub = onScrub,
        onSeek = onSeek,
        modifier = modifier,
    )
}

@Composable
private fun rememberShortProgress(
    pb: PlaybackController,
    sessionId: String?,
    revision: Int,
    active: Boolean,
): State<Pair<Long, Long>> {
    val progress = remember(sessionId) { mutableStateOf(pb.positionMs() to pb.durationMs()) }
    val playing = pb.isPlaying
    LaunchedEffect(sessionId, revision, playing, pb.progressRevision, active) {
        while (true) {
            progress.value = pb.positionMs() to pb.durationMs()
            if (!playing || !active) break
            delay(250)
        }
    }
    return progress
}

/**
 * Taps follow [shortFeedTap] (a single tap waits out the double-tap window, as iOS's 280ms debounce); a like
 * puts a heart where the finger was, a hold plays at 2× until release. Vertical swipes step the feed and a
 * horizontal drag seeks, both in [TouchStageGestures], which claims the first axis past slop.
 */
@Composable
private fun StageGestures(
    vm: AppViewModel,
    live: Boolean,
    onPause: () -> Unit,
    onToggleControls: () -> Unit,
    onHeart: (HeartBurst) -> Unit,
    onSeek: (Long) -> Unit,
    onStep: (Int) -> Unit,
    stepsFrom: (Offset) -> Boolean,
    slide: ShortSlide,
    verticalPan: ((Offset, IntSize) -> VerticalPan?)?,
    modifier: Modifier,
) {
    val pb = vm.playback
    val haptics = LocalHapticFeedback.current
    val pause by rememberUpdatedState(onPause)
    val toggleControls by rememberUpdatedState(onToggleControls)
    val heart by rememberUpdatedState(onHeart)
    val tapToPause by rememberUpdatedState(vm.settings.tapToPause)
    val sessionId = pb.session?.sessionId
    Box(
        modifier.pointerInput(pb, sessionId, live) {
            var boosted = false
            fun tapped(double: Boolean, at: Offset) {
                val actions = pb.session?.actions
                when (shortFeedTap(double, tapToPause, live, canLike = actions?.canLike == true)) {
                    StageTap.PLAY_PAUSE -> pause()
                    StageTap.TOGGLE_CONTROLS -> toggleControls()
                    StageTap.LIKE -> {
                        heart(HeartBurst(System.nanoTime(), at, listOf(-14f, -6f, 6f, 14f).random()))
                        if (actions?.canLike == true && !actions.liked) vm.interact(InteractAction.LIKE)
                    }
                    StageTap.SEEK, StageTap.NONE -> Unit
                }
            }
            detectTapGestures(
                onTap = { at -> tapped(double = false, at) },
                onDoubleTap = { at -> tapped(double = true, at) },
                onLongPress = if (!live && sessionId != null) {
                    {
                        boosted = true
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        pb.boost(true)
                    }
                } else null,
                onPress = {
                    try {
                        tryAwaitRelease()
                    } finally {
                        if (boosted) {
                            boosted = false
                            pb.boost(false)
                        }
                    }
                },
            )
        },
    ) {
        TouchStageGestures(
            pb, shortFeed = true, live = live, tapToPause = vm.settings.tapToPause,
            onStep = onStep, onSeek = onSeek, stepsFrom = stepsFrom, slide = slide, verticalPan = verticalPan,
        )
    }
}

@Composable
private fun ShortBottomChrome(
    vm: AppViewModel,
    session: PlaySession,
    card: MediaCard?,
    mode: ShortCellMode,
    host: ShortFeedHost,
    positionMs: Long,
    durationMs: Long,
    progressHidden: Boolean,
    scrubMs: Long?,
    onScrub: (Long?) -> Unit,
    onSeek: (Long) -> Unit,
    modifier: Modifier,
) {
    val drama = mode == ShortCellMode.DRAMA_BINGE || mode == ShortCellMode.DRAMA_RECOMMEND
    val author = session.author.ifBlank { card?.author.orEmpty() }
    Column(
        modifier.fillMaxWidth()
            .background(Brush.verticalGradient(listOf(Color.Transparent, Color(0x99000000))))
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
            .padding(start = 14.dp, end = 10.dp, top = 40.dp, bottom = 4.dp),
    ) {
        Row(verticalAlignment = Alignment.Bottom) {
            Column(Modifier.weight(1f).padding(end = 12.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (author.isNotBlank() && mode != ShortCellMode.LIVE) {
                    PhoneText(
                        if (drama) author else "@$author",
                        Modifier,
                        style = onVideo(PhoneTypography.label.copy(fontSize = 16.sp)),
                        maxLines = 1,
                    )
                }
                ExpandableCaption(session.title.ifBlank { card?.title.orEmpty() })
                // The episode sits with the drama's title, not over the picture (#882).
                if (mode == ShortCellMode.DRAMA_BINGE && session.episodes.size > 1) {
                    EpisodeTag(
                        episode = session.currentEpisodeIndex + 1,
                        total = session.episodes.size,
                        onClick = { host.openDrawer(ShortDrawerTab.EPISODES) },
                    )
                }
                if (session.description.isNotBlank()) {
                    ShortDescriptionExpandable(vm, session.sessionId, session.description)
                }
                if (mode == ShortCellMode.DRAMA_RECOMMEND) {
                    DramaBar(
                        total = session.episodes.size,
                        onEpisodes = { host.openDrawer(ShortDrawerTab.EPISODES) },
                        onDetail = vm::openCurrentPlayerDetail,
                    )
                }
            }
            PhoneShortRail(
                mode = mode,
                session = session,
                authorName = author,
                avatarUrl = avatarFor(vm, session, card),
                onFollow = { vm.interact(InteractAction.FOLLOW) },
                onLike = { vm.interact(InteractAction.LIKE) },
                onComments = { host.openDrawer(ShortDrawerTab.COMMENTS) },
                onCollect = { vm.interact(InteractAction.COLLECT) },
                onEpisodes = { host.openDrawer(ShortDrawerTab.EPISODES) },
                onShare = host.openOptions,
                modifier = Modifier.padding(bottom = 8.dp),
            )
        }
        if (durationMs > 0L) {
            if (progressHidden) {
                Spacer(Modifier.fillMaxWidth().height(38.dp))
            } else {
                PhoneText(
                    "${formatTime((scrubMs ?: positionMs) / 1000)} / ${formatTime(durationMs / 1000)}",
                    Modifier.fillMaxWidth().padding(top = 4.dp, end = 4.dp),
                    style = onVideo(PhoneTypography.meta.copy(fontSize = 11.sp, fontFeatureSettings = "tnum")),
                    textAlign = TextAlign.End,
                    maxLines = 1,
                )
                HairlineScrubber(positionMs, durationMs, scrubMs, onScrub, onSeek)
            }
        }
    }
}

/** Expandable video description under the title for Bili vertical videos (#811). */
@Composable
private fun ShortDescriptionExpandable(vm: AppViewModel, sessionId: String, description: String) {
    val context = LocalContext.current
    var open by rememberSaveable(sessionId) { mutableStateOf(false) }
    if (!open) {
        PhoneText(
            "简介 ▾",
            Modifier
                .clip(CircleShape)
                .background(Color(0x55000000))
                .clickable { open = true }
                .padding(horizontal = 10.dp, vertical = 4.dp),
            style = PhoneTypography.meta.copy(fontSize = 12.sp),
            color = Color.White,
            maxLines = 1,
        )
    } else {
        Column(
            Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(10.dp))
                .background(Color(0xB8000000))
                .padding(10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            PhoneText(description, style = PhoneTypography.caption, color = Color(0xF0FFFFFF), maxLines = 10)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PhoneText(
                    "全部复制",
                    Modifier
                        .clip(CircleShape)
                        .background(Color(0x33FFFFFF))
                        .clickable {
                            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                            val ok = runCatching {
                                cm.setPrimaryClip(ClipData.newPlainText("简介", description))
                            }.isSuccess
                            vm.showToast(if (ok) "已复制简介" else "复制失败")
                        }
                        .padding(horizontal = 10.dp, vertical = 4.dp),
                    style = PhoneTypography.meta.copy(fontSize = 12.sp),
                    color = Color.White,
                    maxLines = 1,
                )
                PhoneText(
                    "收起",
                    Modifier
                        .clip(CircleShape)
                        .background(Color(0x33FFFFFF))
                        .clickable { open = false }
                        .padding(horizontal = 10.dp, vertical = 4.dp),
                    style = PhoneTypography.meta.copy(fontSize = 12.sp),
                    color = Color.White,
                    maxLines = 1,
                )
            }
        }
    }
}

private fun avatarFor(vm: AppViewModel, session: PlaySession?, card: MediaCard?): String {
    val raw = session?.authorAvatar?.ifEmpty { null } ?: card?.authorAvatarUrl.orEmpty()
    if (raw.isBlank()) return ""
    val source = session?.source ?: card?.source ?: return raw
    return vm.client?.imageUrl(raw, source) ?: raw
}

/** Comments, or for a multi-episode drama on the episodes tab, the episode grid. */
@Composable
private fun ShortDrawerSheet(vm: AppViewModel, session: PlaySession, host: ShortFeedHost) {
    if (host.drawerTab == ShortDrawerTab.EPISODES && session.episodes.size > 1) {
        PhoneDramaEpisodeSheet(
            title = session.title,
            episodes = session.episodes,
            currentIndex = session.currentEpisodeIndex,
            onPick = { vm.playEpisode(it) },
            onDismiss = host.closeSheet,
        )
        return
    }
    val core = vm.client
    if (core == null) {
        LaunchedEffect(Unit) {
            vm.showToast("评论暂不可用")
            host.closeSheet()
        }
        return
    }
    val scope = rememberCoroutineScope()
    val target = remember(session.sessionId, session.currentEpisodeIndex) { commentTargetFor(session) }
    val controller = remember(target, core) { CommentsController(core, scope, target, onMessage = { vm.showToast(it) }) }
    PhoneCommentsSheet(controller, core) { host.closeSheet() }
}

private fun moreActions(vm: AppViewModel, session: PlaySession, card: MediaCard?, context: Context, toggleClean: () -> Unit) = ShortMoreActions(
    onQuality = { vm.switchQuality(it.id) },
    onSpeed = { vm.playback.setPlaybackSpeed(it) },
    onScale = { mode ->
        vm.updateSettings { it.copy(shortVideoScale = mode) }
        if (mode.forVideo(vm.playback.isLandscapeVideo) != mode) vm.showToast("铺满裁剪只用于竖屏视频，横屏视频仍完整显示")
    },
    onToggleClean = toggleClean,
    progressHidden = vm.hongguoProgressHidden.takeIf { session.source == Mode.HONGGUO },
    onProgressHidden = vm::updateHongguoProgressHidden,
    onDownload = if (session.isLive) null else ({ enqueueDownload(vm, session, card) }),
    onDownloadCover = vm.sessionCoverUrl(session).takeIf { it.isNotBlank() }?.let { url -> { vm.downloadCover(url) } },
    onShare = { share(context, session, card) },
    onSleepTimer = vm::openSleepTimerModal,
    sleepLabel = sleepTimerButtonLabel(vm.sleepTimer.state),
)

private fun enqueueDownload(vm: AppViewModel, session: PlaySession, card: MediaCard?) {
    val core = vm.client ?: return vm.showToast("离线下载暂不可用")
    val request = DownloadRequest(
        source = session.source,
        id = card?.id ?: session.id,
        title = session.title.ifBlank { card?.title.orEmpty() },
        author = session.author.ifBlank { card?.author.orEmpty() },
        cover = session.cover.ifBlank { card?.cover.orEmpty() },
        aspect = if (session.isVertical) "9:16" else "16:9",
        episodeIndex = session.currentEpisodeIndex,
        episodeId = session.episodes.firstOrNull { it.index == session.currentEpisodeIndex }?.id.orEmpty(),
    )
    vm.viewModelScope.launch {
        try {
            withContext(Dispatchers.IO) { core.enqueueDownload(request) }
            vm.showToast("已加入离线下载")
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            vm.showToast("加入离线下载失败，请稍后重试")
        }
    }
}

private fun share(context: Context, session: PlaySession, card: MediaCard?) {
    val title = session.title.ifBlank { card?.title.orEmpty() }
    val link = when (session.source) {
        Mode.BILI -> "https://www.bilibili.com/video/${card?.id ?: session.id}"
        else -> ""
    }
    val text = listOf(title, link).filter { it.isNotBlank() }.joinToString("\n")
    val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)
    runCatching {
        context.startActivity(Intent.createChooser(send, "分享").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }
}

/** Owns the feed's warm pool for this screen's lifetime and keeps it on the queue's index. */
@Composable
private fun rememberWarmPool(vm: AppViewModel, cards: List<MediaCard>?, index: Int?, multiEpisode: Boolean): PhoneFeedPlayerPool {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val coverOf = LocalCoverUrl.current
    val decoderBroke = vm.playback.decoderBroke
    val pool = remember(vm, decoderBroke) {
        PhoneFeedPlayerPool(
            context.applicationContext, scope, { vm.client },
            if (decoderBroke) 0 else feedPoolCapacity(false, context.isLowRamDevice()),
            sharedSession = vm::sharedPrefetch,
        )
    }
    DisposableEffect(pool) { onDispose { pool.releaseAll() } }
    val pages = remember(cards) {
        cards?.map {
            FeedPoolEntry(
                PlayRequest(it.source, it.id, episodeIndex = it.episodeIndex, extra = it.extra),
                isLive = it.isLive,
                coverUrl = coverOf(it),
                avatarUrl = avatarFor(vm, null, it),
            )
        }
    }
    // A drama steps through its episodes, not the queue: the controller's own seamless switch covers it.
    LaunchedEffect(pool, pages, index, multiEpisode) {
        if (pages != null && index != null && !multiEpisode) pool.activate(index, pages)
    }
    return pool
}

/** Frame 0 of the page now on screen from the warm pool, until the main player draws its own. */
@Composable
private fun WarmFrame(pool: PhoneFeedPlayerPool, vm: AppViewModel, modifier: Modifier) {
    val pb = vm.playback
    val index = vm.playbackQueue?.index ?: return
    val slot = pool.slotFor(index) ?: return
    if (pb.renderedFirstFrame || !slot.ready || pb.error != null) return
    WarmSlotFrame(slot, vm.settings.shortVideoScale.forVideo(slot.aspect > 1f), modifier)
}
