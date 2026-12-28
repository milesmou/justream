package dev.margbug.mydouyin.tv.ui

import android.app.Application
import android.content.Context
import android.os.SystemClock
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import coil3.ImageLoader
import dev.margbug.mydouyin.tv.DeepLink
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEvent
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.CoreRuntime
import dev.margbug.mydouyin.tv.core.CoreStart
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.ErrorAction
import dev.margbug.mydouyin.tv.core.HistoryFailure
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.NativeCrash
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SearchSection
import dev.margbug.mydouyin.tv.core.Season
import dev.margbug.mydouyin.tv.core.Shelf
import dev.margbug.mydouyin.tv.core.SubtitleTrack
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.TvSkipRule
import dev.margbug.mydouyin.tv.core.TvboxSources
import dev.margbug.mydouyin.tv.core.authorAvatarUrl
import dev.margbug.mydouyin.tv.core.creatorAuthorId
import dev.margbug.mydouyin.tv.core.episodeIndex
import dev.margbug.mydouyin.tv.core.isUserCard
import dev.margbug.mydouyin.tv.image.CoverImages
import dev.margbug.mydouyin.tv.player.AudioPlaybackService
import dev.margbug.mydouyin.tv.player.DefaultPlayerActions
import dev.margbug.mydouyin.tv.player.EmbeddedSubtitle
import dev.margbug.mydouyin.tv.player.PREF_MOBILE_DATA_MAX_HEIGHT
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.PlayerActions
import dev.margbug.mydouyin.tv.player.mobileDataCap
import dev.margbug.mydouyin.tv.player.onMobileData
import dev.margbug.mydouyin.tv.player.sessionShareUrl
import dev.margbug.mydouyin.tv.player.shareIntent
import dev.margbug.mydouyin.tv.remote.Effect
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.OpenAction
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteMachine
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.Transition
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.remote.openActionFor
import dev.margbug.mydouyin.tv.state.AccountAndSourceStore
import dev.margbug.mydouyin.tv.state.BrowseStore
import dev.margbug.mydouyin.tv.state.DetailAndCreatorStore
import dev.margbug.mydouyin.tv.state.LibraryStore
import dev.margbug.mydouyin.tv.state.UpdateStore
import dev.margbug.mydouyin.tv.ui.phone.PhoneNavStack
import dev.margbug.mydouyin.tv.ui.phone.PhoneRoute
import dev.margbug.mydouyin.tv.ui.phone.skipSummary
import java.util.Calendar
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive

class AppViewModel internal constructor(
    app: Application,
    sleepScope: CoroutineScope? = null,
    sleepClockMs: () -> Long = SystemClock::elapsedRealtime,
    private val localTime: () -> Calendar = { Calendar.getInstance() },
    private val startRuntime: suspend (Context) -> CoreStart = CoreRuntime::start,
) : AndroidViewModel(app) {
    constructor(app: Application) : this(app, null, SystemClock::elapsedRealtime)

    var core by mutableStateOf<CoreUi>(CoreUi.Starting)
        private set
    var client: CoreClient? = null
        private set
    var imageLoader by mutableStateOf<ImageLoader?>(null)
        private set
    private var eventsJob: Job? = null

    // --- remote control ---
    var remote by mutableStateOf<RemoteState>(RemoteState.BrowseRail)
        private set
    private val _focus = MutableSharedFlow<Effect>(extraBufferCapacity = 8)
    /** [Effect.FocusRail] / [Effect.FocusContent] for the composition to act on. */
    val focusEffects: SharedFlow<Effect> = _focus
    enum class ExitReason { BACK, SLEEP }
    private val _exit = Channel<ExitReason>(Channel.BUFFERED)
    val exitRequests = _exit.receiveAsFlow()
    private var lastBackAt = 0L

    // --- local device & display preferences ---
    private val modePreferences = app.getSharedPreferences("browsing", Context.MODE_PRIVATE)
    internal var deviceUiMode by mutableStateOf(loadDeviceUiMode(modePreferences))
        private set
    /** What the device and its last input say; [showsTv] is what shows once 界面模式 has its say (#898). */
    internal var detectedTv by mutableStateOf(detectIsTvDevice(app))
    internal val showsTv: Boolean get() = deviceUiMode.isTv(detectedTv)
    var diagnosticsEnabled by mutableStateOf(modePreferences.getBoolean("diagnostics", false))
        private set
    var diagnostics by mutableStateOf("")
        private set

    fun toggleDiagnostics() {
        diagnosticsEnabled = !diagnosticsEnabled
        if (!diagnosticsEnabled) diagnostics = ""
        modePreferences.edit().putBoolean("diagnostics", diagnosticsEnabled).apply()
    }

    fun sampleDiagnostics() {
        if (!diagnosticsEnabled) return
        val p = playback.player
        val format = p?.videoFormat
        // Only numeric counters and known codec names may enter the shareable snapshot.
        val codec = when (format?.sampleMimeType) {
            "video/avc" -> "AVC"
            "video/hevc" -> "HEVC"
            "video/av01" -> "AV1"
            "video/x-vnd.on2.vp9" -> "VP9"
            else -> "—"
        }
        val dropped = p?.videoDecoderCounters?.apply { ensureUpdated() }?.droppedBufferCount ?: 0
        val heap = Runtime.getRuntime().run { (totalMemory() - freeMemory()) / 1048576 }
        val preload = if (preloadJob?.isActive == true) "解析中" else "就绪 ${prefetched.size}"
        diagnostics = buildString {
            appendLine("${format?.width ?: 0}×${format?.height ?: 0}  ${format?.frameRate?.takeIf { it > 0 } ?: "—"} fps  $codec")
            appendLine("缓冲 ${p?.totalBufferedDuration ?: 0} ms  丢帧 $dropped")
            appendLine("解析 $resolveMs ms  首帧 ${playback.firstFrameMs ?: "—"} ms")
            appendLine("预加载 $preload  本机会话 ${playback.coreSessionCount + prefetched.size}")
            append("重试 ${playback.recoveryAttempts}  JVM 堆 $heap MiB")
        }
    }

    fun shareDiagnostics() {
        if (diagnostics.isBlank()) return showToast("请先播放视频以采集诊断信息")
        val send = android.content.Intent(android.content.Intent.ACTION_SEND).apply {
            type = "text/plain"
            putExtra(android.content.Intent.EXTRA_TEXT, diagnostics)
        }
        val chooser = android.content.Intent.createChooser(send, "导出播放诊断")
            .addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK)
        runCatching { getApplication<Application>().startActivity(chooser) }
            .onFailure { showToast("设备没有可用的分享应用") }
    }

    var autoLowerQuality by mutableStateOf(modePreferences.getBoolean("autoLowerQuality", false))
        private set

    fun toggleAutoLowerQuality() {
        autoLowerQuality = !autoLowerQuality
        modePreferences.edit().putBoolean("autoLowerQuality", autoLowerQuality).apply()
    }

    private val connectivity = app.getSystemService(Context.CONNECTIVITY_SERVICE) as? android.net.ConnectivityManager
    @Suppress("DEPRECATION")
    internal var offline: () -> Boolean = { connectivity != null && connectivity.activeNetworkInfo?.isConnected != true }
    var waitingForNetwork by mutableStateOf(false)
        private set
    private var recoveryPosition: Int? = null

    private suspend fun awaitConnection(): Boolean {
        if (!offline()) return true
        waitingForNetwork = true
        try {
            repeat(60) {
                delay(1_000)
                if (!offline()) return true
            }
            return false
        } finally {
            waitingForNetwork = false
        }
    }

    var hongguoList by mutableStateOf(modePreferences.getBoolean(PREF_HONGGUO_LIST, false))
        private set

    fun toggleHongguoLayout() {
        hongguoList = !hongguoList
        modePreferences.edit().putBoolean(PREF_HONGGUO_LIST, hongguoList).apply()
    }

    /** 红果隐藏进度条 (#1500): the phone player shows a drama's progress only while it is paused. Off by default. */
    var hongguoProgressHidden by mutableStateOf(modePreferences.getBoolean(PREF_HONGGUO_PROGRESS_HIDDEN, false))
        private set

    fun updateHongguoProgressHidden(on: Boolean) {
        hongguoProgressHidden = on
        modePreferences.edit().putBoolean(PREF_HONGGUO_PROGRESS_HIDDEN, on).apply()
    }

    var touchOrientation by mutableStateOf(loadTouchOrientation(modePreferences))
        private set

    fun chooseTouchOrientation(orientation: TouchScreenOrientation) {
        modePreferences.edit().putString(PREF_TOUCH_ORIENTATION, orientation.id).apply()
        touchOrientation = orientation
    }

    fun cycleTouchOrientation() = chooseTouchOrientation(TouchScreenOrientation.next(touchOrientation))

    internal fun chooseDeviceUiMode(mode: DeviceUiMode) {
        modePreferences.edit().putString(PREF_DEVICE_UI_MODE, mode.id).apply()
        deviceUiMode = mode
    }

    internal fun cycleDeviceUiMode() = chooseDeviceUiMode(DeviceUiMode.next(deviceUiMode))

    /** The most lines a video starts in on mobile data, 0 for no cap (#875); this phone's own choice. */
    var mobileDataMaxHeight by mutableStateOf(modePreferences.getInt(PREF_MOBILE_DATA_MAX_HEIGHT, 0))
        private set

    fun chooseMobileDataMaxHeight(height: Int) {
        modePreferences.edit().putInt(PREF_MOBILE_DATA_MAX_HEIGHT, height).apply()
        mobileDataMaxHeight = height
    }

    var tvPlayerClockMode by mutableStateOf(loadTvPlayerClockMode(modePreferences))
        private set

    fun chooseTvPlayerClockMode(mode: TvPlayerClockMode) {
        modePreferences.edit().putString(PREF_TV_PLAYER_CLOCK, mode.id).apply()
        tvPlayerClockMode = mode
    }

    fun cycleTvPlayerClockMode() = chooseTvPlayerClockMode(TvPlayerClockMode.next(tvPlayerClockMode))

    // --- focus & touch navigation state ---
    /**
     * Key of the card to refocus when it is composed again ([FOCUS_FIRST]: the first card of the
     * page, for a page that is still loading). Cleared by the card that takes focus or by any key.
     */
    var restoreFocusKey by mutableStateOf<String?>(null)
    private var lastFocusKey: String? = null
    internal var diagnosticsOpen by mutableStateOf(false)
        private set

    fun openDiagnostics() {
        diagnosticsOpen = true
    }

    fun closeDiagnostics() {
        diagnosticsOpen = false
    }

    internal var settingsCategory by mutableStateOf(SettingsCategory.GENERAL)
    internal var pendingSettingsCategoryFocus by mutableStateOf<SettingsCategory?>(null)
    internal var focusedTarget by mutableStateOf<FocusedTarget>(FocusedTarget.Rail())
        private set
    var toast by mutableStateOf<ToastUi?>(null)
        private set

    /**
     * True while [AppRoot] composes a touch layout: card taps follow iOS tap-to-play
     * ([openCardForPhone]) and detail/creator pages stack in [phoneNav]. TV keeps [openActionFor].
     */
    internal var touchRouting by mutableStateOf(false)
        private set
    internal val phoneNav = PhoneNavStack()

    internal fun setTouchRouting(on: Boolean) {
        if (touchRouting == on) return
        touchRouting = on
        if (!on) phoneNav.clear()
    }

    /** Set by an embedded swipe-feed tab (推荐 / For You / 刷剧): the phone shell hides its dock and floats a dark header. */
    var immersiveBrowseChrome by mutableStateOf(false)

    /**
     * Set while the embedded swipe feed is in clean screen (iOS `setCleanScreenChromeHidden`): the
     * shell hides its header, and the tablet its sidebar, so the video goes full screen (#866).
     */
    var cleanScreenChromeHidden by mutableStateOf(false)

    internal var playOrigin by mutableStateOf<MediaCard?>(null)
        private set

    // --- domain stores ---
    internal val browseStore: BrowseStore = BrowseStore(
        scope = viewModelScope,
        prefs = modePreferences,
        clientProvider = { client },
        hiddenModesProvider = { hiddenModes },
        playingFeedKeyProvider = { playbackQueue?.feedKey },
        onAppendFeedQueue = { key, items ->
            playbackQueue?.let { q -> if (q.feedKey == key) playbackQueue = q.append(items) }
        },
        onModeChangedResetSearch = { libraryStore.resetSearchForModeSwitch() },
        onClearSearchLock = { libraryStore.clearSearchLock() },
        onRefreshSources = { accountStore.refreshSources() },
        onResetCardFocus = { if (focusedTarget is FocusedTarget.Card) focusedTarget = FocusedTarget.ContentOther },
        showToast = ::showToast,
        showError = ::showError,
    )

    internal val accountStore: AccountAndSourceStore = AccountAndSourceStore(
        scope = viewModelScope,
        clientProvider = { client },
        showsTv = { showsTv },
        remoteState = { remote },
        modeInfoOf = { browseStore.modeInfo(it) },
        dispatchIntent = ::intent,
        onSettingsApplied = { prev, saved ->
            if (prev.backgroundPlayback != saved.backgroundPlayback) playback.followBackgroundSetting()
        },
        onSyncSeamlessAutoAdvance = ::syncSeamlessAutoAdvance,
        onReloadModes = { browseStore.loadModes() },
        onInvalidateMode = { browseStore.invalidateMode(it) },
        onReloadChannels = { browseStore.loadChannels(it) },
        showToast = ::showToast,
        showError = ::showError,
    )

    internal val libraryStore: LibraryStore = LibraryStore(
        scope = viewModelScope,
        clientProvider = { client },
        activeMode = { browseStore.mode },
        activePage = { browseStore.page },
        showPage = ::showPage,
        onEnterLockedSearch = { _, _ ->
            focusedTarget = FocusedTarget.ContentOther
            restoreFocusKey = null
            browseStore.selectPage(Page.SEARCH)
            if (remote != RemoteState.BrowseContent) {
                remote = RemoteState.BrowseContent
            }
        },
        onExitLockedSearch = { dest, restore ->
            browseStore.selectPage(dest)
            restoreFocusKey = restore
            _focus.tryEmit(Effect.FocusContent)
        },
        currentCardFocusKey = { returnPage ->
            (focusedTarget as? FocusedTarget.Card)?.takeIf { it.fromPage == returnPage }?.focusKey ?: lastFocusKey
        },
        onAppendSearchQueue = { qKey, items ->
            playbackQueue?.let { q -> if (q.feedKey == qKey) playbackQueue = q.append(items) }
        },
        onRefreshHongguoTrackFeed = { browseStore.refreshHongguoTrackIfActive() },
        onPruneHongguoTrackFilter = { filterValue, predicate ->
            browseStore.pruneHongguoTrackFilter(filterValue, predicate)
        },
        onEndHistoryPicksFocus = { afterDelete ->
            val last = (focusedTarget as? FocusedTarget.Card)?.takeIf { it.fromPage == Page.HISTORY && !afterDelete }
            restoreFocusKey = last?.focusKey ?: FOCUS_FIRST
        },
        showToast = ::showToast,
        showError = ::showError,
    )

    internal val detailStore: DetailAndCreatorStore = DetailAndCreatorStore(
        scope = viewModelScope,
        clientProvider = { client },
        browse = browseStore,
        touchRoutingProvider = { touchRouting },
        phoneNav = phoneNav,
        onBeginPhoneRoute = ::beginPhoneRoute,
        dispatchIntent = ::intent,
        onPrefetchHongguoDetail = ::prefetchHongguoDetail,
        onPlay = { req, live, startAtSec, origin ->
            playOrigin = origin
            play(req, live = live, startAtSec = startAtSec)
        },
        showToast = ::showToast,
        showError = ::showError,
    )

    internal val updateStore: UpdateStore = UpdateStore(
        app = app,
        scope = viewModelScope,
        clientProvider = { client },
        showToast = ::showToast,
        recordDiagnostic = { playback.diagnostics.record(it) },
    )

    // --- playback & sleep timer ---
    val playback = PlaybackController(
        app,
        viewModelScope,
        { client },
        { settings },
        ::onPlaybackEnded,
        ::onPlaybackProgressTick,
        ::onSeamlessEpisodeTransition,
        ::onLivePlayerError,
        ::onLivePlayerStall,
        onVodRecovery = ::recoverVod,
        onSkip = ::skipFromNotification,
        onVodDecodeFailure = ::onVodDecodeFailure,
        onVodStreamError = ::onVodStreamError,
        onUndecodable = ::skipUndecodable,
        embeddedSubtitlePick = { modePreferences.getString(PREF_EMBEDDED_SUBTITLE, null).orEmpty() },
        isTv = detectIsTvDevice(app),
        showsTv = { showsTv },
    )
    val playerActions: PlayerActions = DefaultPlayerActions(this)
    private val sleepPrefs = app.getSharedPreferences("sleep", Context.MODE_PRIVATE)
    internal var sleepSettings by mutableStateOf(SleepSettings.load(sleepPrefs))
        private set
    private val timerScope = sleepScope ?: viewModelScope
    private var dailyJob: Job? = null
    private var started = false
    val sleepTimer = SleepTimerController(
        timerScope, sleepClockMs, ::onSleepTimerExpired,
        autoExit = { sleepSettings.autoExit }, onExit = ::exitForSleep,
    )
    var playbackQueue by mutableStateOf<PlaybackQueue?>(null)
        private set

    /** The player [AudioPlaybackService]'s MediaSession follows across phone, tablet and TV. */
    private val mediaSessionPlayer: () -> Player? = { playback.sessionPlayer }
    private val mediaBitmapClient: () -> CoreClient? = { client }

    var liveList by mutableStateOf<LiveList?>(null)
        private set
    private val livePreferredQualityBySource = HashMap<Mode, String>()
    /** A title's step down after a quality failed to decode (#763): what it plays at, and what was asked before. */
    private class StepDown(val asked: String, val plays: String)
    /** By [stepDownKey], for this run: other titles start at the quality asked for (#1546). */
    private val stepDowns = HashMap<String, StepDown>()
    private var liveRecoveryRoomKey = ""
    private var liveAutoDowngradeCount = 0
    private var liveFreshReconnectAttempted = false
    private var resolveJob: Job? = null
    private var preloadJob: Job? = null
    private var preloadKey: String? = null
    private var episodePrefetchKey: String? = null
    private val prefetched = LinkedHashMap<String, PlaySession>()
    private val lowRam = (app.getSystemService(Context.ACTIVITY_SERVICE) as? android.app.ActivityManager)?.isLowRamDevice == true
    internal var background by mutableStateOf(false)
        private set
    private var pendingOpen: Pair<PlayRequest, Int?>? = null
    private var interruptedOpen: Pair<PlayRequest, Int?>? = null
    private var resolveMs = 0L
    var comments by mutableStateOf<CommentsState?>(null)
        private set
    private var commentsJob: Job? = null
    var replyThreads by mutableStateOf(ReplyThreads())
        private set
    var shortDrawerTab by mutableStateOf(ShortDrawerTab.EPISODES)
        private set
    var shortDetail by mutableStateOf<Load<Detail>?>(null)
        private set
    private var shortDetailKey: Pair<Mode, String>? = null
    private var shortDetailJob: Job? = null

    init {
        AudioPlaybackService.sessionPlayer = mediaSessionPlayer
        AudioPlaybackService.bitmapLoader = playback.bitmapLoader
        AudioPlaybackService.bitmapLoaderClient = mediaBitmapClient

        updateStore.observeInstallEvents()
        val application = getApplication<Application>()
        // Starting again would only crash again: show why, and start on 重试.
        val dataDir = CoreRuntime.dataDir(application)
        val device = CoreRuntime.deviceLine(application)
        val crash = CoreRuntime.previousCrash(dataDir, device, nativeLines = null)
        if (crash == null) {
            startCore()
        } else {
            core = CoreUi.Crashed(crash)
            viewModelScope.launch {
                val native = NativeCrash.readCrashBuffer()
                if (core is CoreUi.Crashed) CoreRuntime.previousCrash(dataDir, device, native)?.let { core = CoreUi.Crashed(it) }
            }
        }
    }

    // --- delegated domain state views ---
    val modes: List<ModeInfo> get() = browseStore.modes
    val mode: Mode get() = browseStore.mode
    val channels: Load<List<ChannelTab>> get() = browseStore.channels
    val channelId: String? get() = browseStore.channelId
    val page: Page get() = browseStore.page
    val feeds get() = browseStore.feeds
    val hero: MediaCard? get() = browseStore.hero
    /** Whether the current top tab is re-fetching behind the page on screen. */
    val browseRefreshing: Boolean get() = browseStore.browseRefreshing
    /** Increments when a browse refresh starts so the visible editorial list can return to item zero. */
    val browseRefreshGeneration: Int get() = browseStore.browseRefreshGeneration

    val detail: DetailUi? get() = detailStore.detail
    val creator: CreatorUi? get() = detailStore.creator

    val settings: TvSettings get() = accountStore.settings
    val auth: AuthStatus get() = accountStore.auth
    val login: LoginUi? get() = accountStore.login
    val accountMode: Mode get() = accountStore.accountMode
    val sources: Load<TvboxSources> get() = accountStore.sources

    val search: SearchUi get() = libraryStore.search
    /** The search box has focus, so the keys a keyboard types go into it, not to T9 (#1203). */
    var searchFieldFocused: Boolean
        get() = libraryStore.searchFieldFocused
        set(value) {
            libraryStore.searchFieldFocused = value
        }
    val history: Load<List<MediaCard>> get() = libraryStore.history
    val historyModes: List<Mode> get() = libraryStore.historyModes
    /** The platforms whose own history the last read of [history] is without (#1515). */
    val historyFailed: List<HistoryFailure> get() = libraryStore.historyFailed
    /** Whether a pull on 片库's list is still re-reading [history], which stays up meanwhile (#1515). */
    val historyPulled: Boolean get() = libraryStore.historyPulled
    /**
     * 继续观看's 批量删除 (#887): the records picked, by [historyPickKey], or null outside it.
     * OK on a card picks or unpicks it there; Back leaves it.
     */
    val historyPicks: Set<String>? get() = libraryStore.historyPicks
    internal var cloudSyncClockMs: () -> Long
        get() = libraryStore.cloudSyncClockMs
        set(value) {
            libraryStore.cloudSyncClockMs = value
        }

    val update: UpdateUi get() = updateStore.state

    fun startCore() {
        core = CoreUi.Starting
        viewModelScope.launch {
            val app = getApplication<Application>()
            when (val r = startRuntime(app)) {
                is CoreStart.LibraryMissing -> core = CoreUi.Missing(r.reason)
                is CoreStart.Failed -> core = CoreUi.Failed(r.message)
                is CoreStart.Ready -> {
                    val c = CoreClient(r.endpoint)
                    c.playMaxHeight = { mobileDataCap(mobileDataMaxHeight, onMobileData(app)) }
                    eventsJob?.cancel()
                    eventsJob = null
                    imageLoader?.shutdown()
                    client = c
                    imageLoader = CoverImages.loader(app, c)
                    val modesJob = launch { browseStore.loadModes() }
                    accountStore.setLoadedSettings(runCatching { c.settings() }.getOrDefault(TvSettings()))
                    modesJob.join()
                    selectMode(startupMode(settings.defaultMode, modes, hiddenModes))
                    core = CoreUi.Ready
                    eventsJob = launch { c.events().collect(::onEvent) }
                    refreshHistory()
                    syncHongguoCloud(force = true)
                }
            }
        }
    }

    fun coverUrl(card: MediaCard): String {
        val c = client ?: return card.cover
        return if (card.cover.isBlank()) "" else c.imageUrl(card.cover, card.source)
    }

    fun imageUrl(raw: String, source: Mode = mode): String {
        val c = client ?: return raw
        return if (raw.isBlank()) "" else c.imageUrl(raw, source)
    }

    fun sessionCoverUrl(session: PlaySession?): String {
        val raw = session?.cover?.takeIf { it.isNotBlank() }
            ?: playOrigin?.takeIf { session == null || (it.source == session.source && it.id == session.id) }?.cover.orEmpty()
                .ifBlank {
                    val detCard = detail?.load?.valueOrNull?.card ?: detail?.card
                    detCard?.takeIf { session == null || (it.source == session.source && it.id == session.id) }?.cover.orEmpty()
                }
        if (raw.isBlank()) return ""
        val src = session?.source ?: playOrigin?.source ?: mode
        return client?.imageUrl(raw, src) ?: raw
    }

    // ---------------------------------------------------------------- remote control

    var playerInputTick by mutableIntStateOf(0)
        private set

    fun showPlayerChrome() {
        playerInputTick++
    }

    /** Feeds one key into the state machine; false hands it to Compose focus. */
    fun onKey(input: KeyInput): Boolean {
        if (restoreFocusKey == FOCUS_FIRST) restoreFocusKey = null
        if (sleepTimer.state.isExpired) {
            if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN) {
                dismissSleepExpired()
                return true
            }
            return false
        }
        if (diagnosticsOpen) {
            if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN) {
                closeDiagnostics()
                return true
            }
            return false
        }
        if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN && popPhoneRoute()) return true
        if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN && remote == RemoteState.BrowseContent && backInsidePage()) return true
        if (playback.error != null && input.key == RemoteKey.OK) {
            val player = remote
            val onVideo = when (player) {
                is RemoteState.LongPlayer -> player.phase == LongPhase.Playing
                is RemoteState.ShortFeed -> player.phase == ShortPhase.FEED_PLAYING && player.preview == null
                else -> false
            }
            if (onVideo) {
                if (input.phase == KeyPhase.DOWN && input.repeat == 0) {
                    if (player is RemoteState.LongPlayer && player.live) reconnectLive() else retryVod()
                }
                return true
            }
        }
        if (remote is RemoteState.LongPlayer || remote is RemoteState.ShortFeed) showPlayerChrome()
        return apply(RemoteMachine.onKey(remote, input))
    }

    /** Back inside a pane with its own depth (single-mode search, 批量删除) steps back there first. */
    private fun backInsidePage(): Boolean = when {
        page == Page.HISTORY && historyPicks != null -> {
            endHistoryPicks()
            true
        }
        page == Page.SEARCH && search.lockedMode != null -> exitModeSearch()
        else -> false
    }

    fun intent(intent: UiIntent) {
        if (intent == UiIntent.FocusedRail && focusedTarget !is FocusedTarget.Rail) {
            focusedTarget = FocusedTarget.Rail()
        }
        apply(RemoteMachine.onIntent(remote, intent))
    }

    private fun apply(t: Transition): Boolean {
        val prev = remote
        remote = t.state
        if (prev is RemoteState.Modal &&
            prev.kind == ModalKind.CONTEXT_MENU &&
            t.state == RemoteState.BrowseContent && restoreFocusKey == null
        ) {
            val card = focusedTarget as? FocusedTarget.Card
            if (card != null && card.fromPage == page) {
                restoreFocusKey = card.focusKey
            }
        }
        t.effects.forEach(::run)
        return t.consumed
    }

    private fun run(effect: Effect) {
        when (effect) {
            Effect.FocusRail -> _focus.tryEmit(effect)
            Effect.FocusContent -> {
                if (restoreFocusKey == null) restoreFocusKey = FOCUS_FIRST
                _focus.tryEmit(effect)
            }
            Effect.RequestExit -> {
                val now = SystemClock.uptimeMillis()
                if (now - lastBackAt < 2_000) _exit.trySend(ExitReason.BACK) else showToast("再按一次返回键退出")
                lastBackAt = now
            }
            Effect.ClosePlayer -> {
                resolveJob?.cancel()
                cancelEpisodePrefetch()
                recoveryPosition = null
                interruptedOpen = null

                val closing = playback.session
                closing?.let(detailStore::syncDetailWatched)
                playback.close()
                // 继续观看 shows what was just watched once its last report has landed (#979).
                if (closing != null && !closing.isLive) viewModelScope.launch {
                    playback.lastReport?.join()
                    if (closing.source == Mode.HONGGUO) {
                        libraryStore.refreshHongguoHistory()
                        detail?.card?.takeIf { it.source == Mode.HONGGUO && it.id == closing.id }?.let { detailStore.fetchDetail(it, closing) }
                    } else {
                        libraryStore.refreshHistory()
                    }
                }
                playbackQueue = null
                liveList = null
                livePreferredQualityBySource.clear()
                resetLiveRecoveryState()
                resetComments()
                clearShortDetail()
                shortDrawerTab = ShortDrawerTab.EPISODES
                playOrigin = null
                clearPrefetched()
            }
            Effect.TogglePlayPause -> playback.togglePlayPause()
            is Effect.SetPlaying -> playback.playWhenReady(effect.playing)
            is Effect.SeekBy -> playback.seekBy(effect.seconds)
            is Effect.FeedStep -> shortStep(effect.delta)
            is Effect.VideoStep -> videoStep(effect.delta)
            is Effect.ChannelStep -> liveStep(effect.delta)
        }
    }

    // ---------------------------------------------------------------- events

    private fun onEvent(event: CoreEvent) {
        when (event) {
            is CoreEvent.AuthUpdated -> {
                browseStore.updateModeSignedIn(event.mode, event.signedIn)
                if (event.signedIn) showToast("${event.mode.fallbackLabel} 已登录 ${event.account}")
                if (login?.mode == event.mode && event.signedIn) closeLogin()
                viewModelScope.launch { accountStore.refreshAuth() }
                browseStore.invalidateMode(event.mode)
            }
            is CoreEvent.Toast -> showToast(event.message, event.level)
            is CoreEvent.Unknown -> Unit
        }
    }

    /** MyTV has no subscription yet (`need_source`): go to its source manager. */
    fun openSources() {
        leaveOverlays()
        val tab = channels.valueOrNull?.firstOrNull { it.kind == ChannelKind.SOURCES }
        if (mode == Mode.TVBOX && tab != null) {
            selectChannel(tab)
            run(Effect.FocusContent)
        }
    }

    private fun leaveOverlays() {
        sleepTimer.dismissExpired()
        when (remote) {
            is RemoteState.LongPlayer, is RemoteState.ShortFeed -> intent(UiIntent.ClosePlayer)
            else -> Unit
        }
        if (remote is RemoteState.Modal) intent(UiIntent.CloseModal)
        if (remote == RemoteState.DetailSheet || remote == RemoteState.CreatorSheet || remote is RemoteState.ModePicker || remote is RemoteState.Browse) remote = RemoteState.BrowseContent
    }

    fun showToast(message: String, level: ToastLevel = ToastLevel.INFO) {
        val t = ToastUi(message, level, SystemClock.uptimeMillis())
        toast = t
        viewModelScope.launch {
            delay(toastDurationMs(message))
            if (toast?.id == t.id) toast = null
        }
    }

    private fun showError(e: Throwable) {
        val detail = (e as? CoreException)?.detail
        val hint = when {
            detail?.action == ErrorAction.LOGIN -> "（到 设置 › 平台与账号 扫码登录）"
            detail?.code == NEED_SOURCE -> "（到 MyTV › 片源管理 添加订阅）"
            else -> ""
        }
        showToast((detail?.message ?: e.message ?: "出错了") + hint, ToastLevel.ERROR)
    }

    // ---------------------------------------------------------------- modes & feeds (delegated to BrowseStore)

    val hiddenModes: Set<Mode> get() = settings.hiddenModes.filterTo(mutableSetOf()) { it in Mode.entries }

    fun modeInfo(m: Mode = mode): ModeInfo = browseStore.modeInfo(m)

    fun primaryMode(group: ModeGroup): Mode = browseStore.primaryMode(group)

    fun chooseMode(m: Mode) = browseStore.chooseMode(m)

    fun selectMode(m: Mode) = browseStore.selectMode(m)

    fun currentChannel(): ChannelTab? = browseStore.currentChannel()

    fun selectChannel(tab: ChannelTab, showFeed: Boolean = true) = browseStore.selectChannel(tab, showFeed)

    fun showPage(p: Page) {
        if (p != Page.SEARCH) libraryStore.clearSearchLock()
        if (focusedTarget is FocusedTarget.Card && (focusedTarget as FocusedTarget.Card).fromPage != p) {
            focusedTarget = FocusedTarget.ContentOther
        }
        browseStore.selectPage(p)
        libraryStore.clearHistoryPicks()
        when (p) {
            Page.HISTORY -> libraryStore.refreshHistory()
            Page.SETTINGS -> {
                viewModelScope.launch { accountStore.refreshAuth() }
                updateStore.checkIfStale()
            }
            Page.SEARCH -> if (libraryStore.search.suggest.hot.isEmpty()) libraryStore.loadSuggest()
            Page.FEED -> Unit
        }
    }

    internal fun openSettingsCategory(category: SettingsCategory) {
        settingsCategory = category
        pendingSettingsCategoryFocus = category
        restoreFocusKey = null
        showPage(Page.SETTINGS)
        if (remote !is RemoteState.Browse) {
            leaveOverlays()
        }
        remote = RemoteState.BrowseContent
    }

    fun feedKey(m: Mode, channel: String) = browseStore.feedKey(m, channel)

    fun reloadFeed() = browseStore.reloadFeed()

    /** Steps to the neighbouring top tab, [step] -1 for the previous and +1 for the next; false at either end. */
    fun stepChannel(step: Int): Boolean = browseStore.stepChannel(step)

    fun setFilter(key: String, value: String) = browseStore.setFilter(key, value)

    /** Kept for unit-test reflection compatibility ([FeedCursorExpired874Test]). */
    private fun loadFeed(m: Mode, channel: String, filter: Map<String, String>) =
        browseStore.loadFeed(m, channel, filter)

    fun loadDiscoverShelf(key: String, row: Shelf) = browseStore.loadDiscoverShelf(key, row)

    /** Appends the next page for a grid or short feed, if its current request still owns the feed. */
    fun loadMore(m: Mode, channel: String) = browseStore.loadMore(m, channel)

    /** Card focus drives the hero header after 400 ms and tracks the active card for MENU actions (#466). */
    fun onCardFocused(
        card: MediaCard,
        focusKey: String,
        list: List<MediaCard> = listOf(card),
        feedKey: String? = null,
    ) {
        restoreFocusKey = null
        lastFocusKey = focusKey
        focusedTarget = FocusedTarget.Card(
            card = card,
            list = list,
            feedKey = feedKey,
            focusKey = focusKey,
            fromPage = page,
        )
        browseStore.scheduleHero(card)
    }

    internal fun onRailItemFocused(item: RailFocusItem) {
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.CONTEXT_MENU) return
        focusedTarget = FocusedTarget.Rail(item)
    }

    internal fun onNonCardContentFocused() {
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.CONTEXT_MENU) return
        focusedTarget = FocusedTarget.ContentOther
    }

    /** Focuses [card] and opens its context menu (used by touch long-press on reservation/history cards). */
    fun openCardMenu(card: MediaCard, focusKey: String, list: List<MediaCard>, feedKey: String?) {
        if (card.source !in Mode.available) return
        intent(UiIntent.FocusedContent)
        onCardFocused(card, focusKey, list, feedKey)
        onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
    }

    // ---------------------------------------------------------------- opening things

    /** OK on a card. [list] is its row or grid, used for adjacent videos or live channels. */
    fun openCard(card: MediaCard, list: List<MediaCard> = listOf(card), feedKey: String? = null) {
        if (card.source !in Mode.available) return
        if (touchRouting) return openCardForPhone(card, list, feedKey)
        if (card.reservationOnly()) {
            showToast("这部短剧还未上线")
            return
        }
        restoreFocusKey = lastFocusKey
        when (openActionFor(card)) {
            OpenAction.CREATOR -> openCreator(card)
            OpenAction.DETAIL -> openDetail(card)
            OpenAction.LONG_PLAYER -> {
                val cards = list.filter { openActionFor(it) == OpenAction.LONG_PLAYER }.ifEmpty { listOf(card) }
                playbackQueue = PlaybackQueue(cards, cards.indexOf(card).coerceAtLeast(0), feedKey)
                playOrigin = card
                play(requestFor(card), live = false)
            }
            OpenAction.LIVE_PLAYER -> {
                liveList = liveListFor(card, list)
                playOrigin = card
                play(requestFor(card), live = true)
            }
            OpenAction.SHORT_FEED -> {
                val cards = list.filterNot { it.reservationOnly() || it.isUserCard }.ifEmpty { listOf(card) }
                playbackQueue = PlaybackQueue(cards, cards.indexOf(card).coerceAtLeast(0), feedKey)
                intent(UiIntent.PlayShort)
                playQueuedCard()
            }
        }
    }

    private fun requestFor(card: MediaCard) = PlayRequest(card.source, card.id, episodeIndex = card.episodeIndex, extra = card.extra)

    // ---------------------------------------------------------------- touch navigation

    /** The vertical feed owns [playback]. */
    private val inShortFeed: Boolean
        get() = remote is RemoteState.ShortFeed

    /** A touch tap (iOS `AppRouter.openCard`): anything playable plays at once; the detail page comes from collections or the long-press 「查看详情」. */
    internal fun openCardForPhone(card: MediaCard, list: List<MediaCard> = listOf(card), feedKey: String? = null) {
        if (card.source !in Mode.available) return
        if (card.reservationOnly()) {
            showToast("这部短剧还未上线")
            return
        }
        restoreFocusKey = lastFocusKey
        when (phoneCardRouteFor(card)) {
            PhoneCardRoute.CREATOR -> openCreator(card)
            PhoneCardRoute.DETAIL -> openDetail(card)
            PhoneCardRoute.LIVE_PLAYER -> {
                liveList = liveListFor(card, list)
                playOrigin = card
                play(requestFor(card), live = true)
            }
            PhoneCardRoute.SHORT_FEED -> {
                val cards = list.filterNot { it.reservationOnly() || it.isUserCard }.ifEmpty { listOf(card) }
                playbackQueue = PlaybackQueue(cards, cards.indexOf(card).coerceAtLeast(0), feedKey)
                intent(UiIntent.PlayShort)
                playQueuedCard()
            }
            PhoneCardRoute.LONG_PLAYER -> {
                val cards = list.filter { phoneCardRouteFor(it) == PhoneCardRoute.LONG_PLAYER }.ifEmpty { listOf(card) }
                playbackQueue = PlaybackQueue(cards, cards.indexOf(card).coerceAtLeast(0), feedKey)
                playOrigin = card
                if (opensAtSeriesResume(card)) playSeriesAtResume(card) else play(requestFor(card), live = false)
            }
        }
    }

    /**
     * Whether [card] opens where the core's detail says its series was left: it names no episode, and it
     * says it has several or is built-in 懂片帝, whose search and feed cards do not count episodes (#979).
     */
    private fun opensAtSeriesResume(card: MediaCard): Boolean = card.episode == 0 &&
        (card.totalEpisodes > 1 || (card.totalEpisodes == 0 && isBuiltinDongpianCard(card)))

    /** 懂片帝 is a built-in MyTV source here, so its search and feed cards carry no episode count. */
    private fun isBuiltinDongpianCard(card: MediaCard): Boolean =
        card.source == Mode.TVBOX && card.extra["siteKey"]?.jsonPrimitive?.contentOrNull == "dongpian"

    /** A series card that names no episode resumes where the core's detail says it was left (iOS `startEpisodeIndex == nil`). */
    private fun playSeriesAtResume(card: MediaCard) {
        if (remote !is RemoteState.LongPlayer) intent(UiIntent.PlayLong(live = false))
        val c = client ?: return
        viewModelScope.launch {
            val det = runCatching { c.detail(card) }.getOrNull()
            if (remote !is RemoteState.LongPlayer || playOrigin != card) return@launch
            if (det == null) return@launch play(requestFor(card), live = false)
            val route = det.routes.firstOrNull { it.id == det.resumeRouteId } ?: det.routes.firstOrNull()
            val ep = route?.episodes?.firstOrNull { it.index == det.resumeEpisodeIndex }
            val req = PlayRequest(card.source, card.id, routeId = route?.id.orEmpty(), episodeIndex = det.resumeEpisodeIndex, episodeId = ep?.id.orEmpty(), extra = card.extra)
            play(req, live = false, startAtSec = det.resumePositionSec.takeIf { it > 0 })
        }
    }

    /** Collect marks the phone UI knows of, by [collectKey]: seeded from the library's shelves, flipped by [toggleCollectCard]. */
    internal val collectedCards = mutableStateMapOf<String, Boolean>()

    internal fun isCardCollected(card: MediaCard): Boolean = collectedCards[collectKey(card)] == true

    /**
     * Collects (追剧, 收藏) or un-collects [card] in its platform account (iOS `setCollectedRemotely`):
     * the mark flips at once and flips back when the core refuses.
     */
    internal fun toggleCollectCard(card: MediaCard) {
        val c = client ?: return
        val key = collectKey(card)
        val wanted = collectedCards[key] != true
        collectedCards[key] = wanted
        viewModelScope.launch {
            runCatching { c.interact(InteractRequest(card.source, card.id, InteractAction.COLLECT, wanted, card.creatorAuthorId)) }
                .onSuccess { a ->
                    collectedCards[key] = a.collected
                    showToast(collectToastFor(card.source, a.collected, card.title))
                }
                .onFailure {
                    if (it is CancellationException) throw it
                    collectedCards[key] = !wanted
                    showError(it)
                }
        }
    }

    internal fun openHistoryCard(card: MediaCard) = openCard(card)

    /** Keeps how much of the MyTV title playing is skipped at either end of every episode (#1542). */
    internal fun setSkip(introSec: Int, outroSec: Int) {
        val c = client ?: return
        val s = playback.session ?: return
        viewModelScope.launch {
            try {
                val rule = c.setTvboxSkip(TvSkipRule(s.id, introSec, outroSec))
                playback.setSkip(rule.id, rule.introSec, rule.outroSec)
                // An episode already resolved carries the rule before this one.
                clearPrefetched()
                val on = rule.introSec > 0 || rule.outroSec > 0
                if (on && !settings.skipIntroOutro) updateSettings { it.copy(skipIntroOutro = true) }
                showToast(if (on) "${skipSummary(rule.introSec, rule.outroSec)}，整部剧生效" else "已关闭这部剧的片头片尾跳过")
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                showError(e)
            }
        }
    }

    /** Before a touch page is pushed: a chain rooted at the tabs starts a new stack, otherwise the covered page's state is saved. */
    private fun beginPhoneRoute() {
        if (!touchRouting) return
        val root = phoneChainRoot(remote)
        val top = phoneNav.top
        val ui = detail
        val profile = creator
        when {
            root == RemoteState.DetailSheet && top is PhoneRoute.Detail && ui != null -> phoneNav.replaceTop(PhoneRoute.Detail(ui))
            root == RemoteState.CreatorSheet && top is PhoneRoute.Creator && profile != null -> phoneNav.replaceTop(PhoneRoute.Creator(profile))
            else -> {
                phoneNav.clear()
                return
            }
        }
    }

    /** Back on a stacked touch page shows the page under it; false leaves it to the state machine (back to the tabs). */
    private fun popPhoneRoute(): Boolean {
        if (!touchRouting || (remote != RemoteState.DetailSheet && remote != RemoteState.CreatorSheet)) return false
        if (phoneNav.depth < 2) {
            phoneNav.clear()
            return false
        }
        phoneNav.pop()
        showPhoneRoute()
        return true
    }

    private fun showPhoneRoute() {
        when (val top = phoneNav.top) {
            is PhoneRoute.Detail -> detailStore.restoreDetail(top.ui)
            is PhoneRoute.Creator -> detailStore.restoreCreator(top.ui)
            null -> Unit
        }
    }

    /** `mydouyin://mode/<id>`, `search`, `library` and `settings` (parsed by MainActivity): leaves any overlay for that tab. */
    fun openDeepLink(link: DeepLink) {
        leaveOverlays()
        when (link) {
            is DeepLink.ModeTab -> {
                chooseMode(link.mode)
                showPage(Page.FEED)
            }
            DeepLink.Search -> openSearchTab()
            DeepLink.Library -> showPage(Page.HISTORY)
            DeepLink.Settings -> showPage(Page.SETTINGS)
        }
    }

    // ---------------------------------------------------------------- detail & creator (delegated to DetailAndCreatorStore)

    fun openDetail(card: MediaCard) = detailStore.openDetail(card)

    fun openCreator(
        source: Mode,
        authorId: String,
        name: String = "",
        avatar: String = "",
        subtitle: String = "",
        followed: Boolean? = null,
    ) = detailStore.openCreator(source, authorId, name, avatar, subtitle, followed)

    fun openCreator(card: MediaCard) = detailStore.openCreator(card)

    fun reloadCreator() = detailStore.reloadCreator()

    fun toggleCreatorFollow() = detailStore.toggleCreatorFollow()

    fun selectRoute(routeId: String) = detailStore.selectRoute(routeId)

    fun selectEpisodeGroup(group: Int) = detailStore.selectEpisodeGroup(group)

    /** [routeId] picks a list shown outside the 线路 chips, as Bili's 合集 section (#699). */
    fun playFromDetail(episodeIndex: Int, resume: Boolean, routeId: String = detail?.routeId.orEmpty()) =
        detailStore.playFromDetail(episodeIndex, resume, routeId)

    fun toggleDetailAction(action: InteractAction) = detailStore.toggleDetailAction(action)

    private fun prefetchHongguoDetail(det: Detail, fallbackCard: MediaCard) {
        if (remote is RemoteState.LongPlayer || remote is RemoteState.ShortFeed) return
        startPreload(hongguoDetailPreloadRequest(det, fallbackCard) ?: return)
    }

    /** Plays [card] immediately from a context menu action, bypassing the detail sheet when possible. */
    fun playCardImmediately(card: MediaCard, list: List<MediaCard> = listOf(card), feedKey: String? = null) {
        if (card.source !in Mode.available) return
        if (card.reservationOnly()) {
            showToast("这部短剧还未上线")
            return
        }
        restoreFocusKey = lastFocusKey
        when {
            card.isUserCard -> openCreator(card)
            openActionFor(card) == OpenAction.DETAIL -> {
                playOrigin = card
                play(requestFor(card), live = card.isLive)
            }
            else -> openCard(card, list, feedKey)
        }
    }

    /** Opens the detail sheet for the item currently playing in ShortFeed or LongPlayer (#466). */
    fun openCurrentPlayerDetail() {
        val card = currentPlayerCard() ?: return
        openDetail(card)
    }

    internal fun currentPlayerCard(): MediaCard? {
        val origin = playbackQueue?.current ?: playOrigin
        val s = playback.session
        return when {
            origin != null && (s == null || (origin.source == s.source && origin.id == s.id)) -> origin
            s != null -> MediaCard(
                source = s.source,
                id = s.id,
                title = s.title,
                subtitle = s.subtitle,
                author = s.author,
                authorId = s.authorId,
                cover = s.cover,
                isLive = s.isLive,
                isVertical = s.isVertical,
                totalEpisodes = s.episodes.size,
            )
            else -> origin
        }
    }

    /** Closes any active context menu/player and opens ModePickerOverlay (#466). */
    fun openModePickerFromContextMenu() {
        intent(UiIntent.OpenModePicker)
    }

    /** Dismisses ContextMenuModal without emitting a conflicting focus restore before navigating away. */
    internal fun dismissContextMenuForAction() {
        val m = remote as? RemoteState.Modal ?: return
        if (m.kind == ModalKind.CONTEXT_MENU) {
            remote = m.returnTo
        }
    }

    /** Refreshes the active browse/history/search/creator list (#466). */
    fun refreshCurrentBrowseList() {
        if (page == Page.FEED) {
            currentChannel()?.takeUnless { it.kind == ChannelKind.SOURCES }?.let {
                browseStore.bumpRefreshGeneration()
            }
        }
        when {
            remote == RemoteState.DetailSheet -> detail?.card?.let { detailStore.fetchDetail(it) }
            remote == RemoteState.CreatorSheet -> reloadCreator()
            page == Page.HISTORY -> refreshHistory()
            page == Page.SEARCH -> if (search.submission != null) retrySearch() else libraryStore.loadSuggest(immediate = true)
            page == Page.FEED -> when (val tab = currentChannel()) {
                null -> browseStore.loadChannels(mode)
                else -> when (tab.kind) {
                    ChannelKind.SOURCES -> refreshSources()
                    else -> reloadFeed()
                }
            }
            else -> Unit
        }
    }

    fun openCurrentPlayerCreator() {
        val s = playback.session
        val card = playbackQueue?.current ?: playOrigin
        val source = s?.source ?: card?.source ?: return
        val authorId = s?.let(::authorIdOf).orEmpty().ifEmpty { card?.creatorAuthorId.orEmpty() }
        val name = s?.author?.ifEmpty { null } ?: card?.author.orEmpty()
        val avatar = s?.authorAvatar?.ifEmpty { null } ?: card?.authorAvatarUrl.orEmpty()
        openCreator(source, authorId, name, avatar, followed = s?.actions?.followed)
    }

    // ---------------------------------------------------------------- playback resolution & controls

    /** Resolves [request] and opens it; the player layer shows right away with a spinner. */
    fun play(request: PlayRequest, live: Boolean, startAtSec: Int? = null) {
        if (request.source !in Mode.available) return
        if (remote !is RemoteState.LongPlayer) intent(UiIntent.PlayLong(live))
        resolve(if (live) request else request.withDecodableQuality(), startAtSec)
    }

    private fun stepDownKey(r: PlayRequest) = "${r.source.id}|${r.id}"

    /** A title that stepped down starts there when played again, unless another quality is asked for. */
    private fun PlayRequest.withDecodableQuality(): PlayRequest {
        val down = stepDowns[stepDownKey(this)] ?: return this
        return if (quality.isEmpty() || quality == down.asked) copy(quality = down.plays) else this
    }

    /** The quality [r] was asked for in, before any step down of its title. */
    private fun askedQuality(r: PlayRequest): String =
        stepDowns[stepDownKey(r)]?.takeIf { it.plays == r.quality }?.asked ?: r.quality

    /**
     * Plays the title on at a lower resolution after its stream failed to decode twice (#763), or
     * once when it is beyond every decoder (#930). Only this title: the next may well decode (#1546).
     */
    internal fun onVodDecodeFailure(failedLines: Int? = null): Boolean {
        val s = playback.session ?: return false
        val r = playback.request ?: return false
        val next = lowerResolutionQuality(s.qualities, failedLines) ?: return false
        stepDowns[stepDownKey(r)] = StepDown(asked = askedQuality(r), plays = next.id)
        val resumeSec = (playback.positionMs() / 1000).toInt()
        showToast("当前画质无法解码，已切换至${next.label}")
        playback.prepareSwitch(playOrigin)
        resolve(r.copy(quality = next.id), resumeSec)
        return true
    }

    private fun resolve(request: PlayRequest, startAtSec: Int? = null, recovering: Boolean = false, beforeOpen: (() -> Unit)? = null) {
        val c = client ?: return
        resolveJob?.cancel()
        if (background) {
            interruptedOpen = request to startAtSec
            return
        }
        val reqKey = prefetchKey(request)
        val matching = preloadJob?.takeIf { !recovering && preloadKey == reqKey }
        if (matching == null) cancelEpisodePrefetch()
        pendingOpen = request to startAtSec
        resolveJob = viewModelScope.launch {
            if (request.source == Mode.HONGGUO) playback.lastReport?.join()
            val started = SystemClock.elapsedRealtime()
            matching?.join()
            ensureActive()
            val cached = if (recovering) null else prefetched.remove(reqKey)
            val active = playback.session?.sessionId
            // Capture the session before dispatching back to a possibly cancelled UI job.
            suspend fun openStream(): Result<PlaySession> {
                var opened: PlaySession? = null
                return try {
                    withContext(Dispatchers.IO) { opened = c.play(request, active) }
                    Result.success(checkNotNull(opened))
                } catch (e: CancellationException) {
                    opened?.let { closeCorePlayAsync(it.sessionId) }
                    throw e
                } catch (e: Exception) {
                    Result.failure(e)
                }
            }
            val r = when {
                recovering -> {
                    if (playback.networkFailure && !awaitConnection()) {
                        pendingOpen = null
                        playback.failSwitch("网络未连接，恢复后请重试")
                        return@launch
                    }
                    val first = openStream()
                    val failure = first.exceptionOrNull()
                    ensureActive()
                    if (failure != null && errorOf(failure).action == ErrorAction.RETRY) {
                        delay(3_000)
                        if (awaitConnection()) openStream() else first
                    } else first
                }
                cached != null -> Result.success(cached)
                else -> openStream()
            }
            ensureActive()
            pendingOpen = null
            resolveMs = SystemClock.elapsedRealtime() - started
            r.onSuccess { s ->
                if (inShortFeed) beforeOpen?.invoke()
                onSessionResolved(s, request, startAtSec)
            }.onFailure { e ->
                val code = if (e is CoreException) "HTTP_${e.status}" else e.javaClass.simpleName
                playback.diagnostics.record("play_resolve $code")
                showError(e)
                playback.failSwitch(errorOf(e).message)
                if (playback.session == null) intent(UiIntent.ClosePlayer)
                return@launch
            }
        }
    }

    private fun onSessionResolved(s: PlaySession, request: PlayRequest, startAtSec: Int?) {
        if (remote is RemoteState.LongPlayer || inShortFeed) {
            clearPrefetched()
            recoveryPosition = null
            playback.open(s, request, startAtSec, playOrigin)
            // A short that looped ([onPlaybackEnded]) left its player repeating; each item starts plain.
            playback.player?.repeatMode = Player.REPEAT_MODE_OFF
            resetComments()
            if (inShortFeed) {
                if (shortDetailKey != (s.source to s.id)) {
                    clearShortDetail()
                    shortDrawerTab = if (s.episodes.size > 1) ShortDrawerTab.EPISODES else ShortDrawerTab.COMMENTS
                    if (s.source == Mode.HONGGUO) loadRelatedWorks()
                }
                prefetchNext()
            }
        } else {
            closeCorePlayAsync(s.sessionId)
        }
    }

    fun switchQuality(id: String) {
        val r = playback.request ?: return
        val isLive = playback.session?.isLive == true
        if (isLive) {
            livePreferredQualityBySource[r.source] = id
            resetLiveRecoveryState()
        }
        // The title follows the pick, not the step down before it (#1278).
        if (!isLive) stepDowns.remove(stepDownKey(r))
        val resumeSec = if (isLive) null else (playback.positionMs() / 1000).toInt()
        resolve(r.copy(quality = id), resumeSec)
    }

    /** 字幕 in the player: a file beside the stream, or null for none. */
    fun chooseSubtitle(track: SubtitleTrack?) {
        updateSettings { it.copy(subtitlesEnabled = track != null) }
        if (track != null) modePreferences.edit().remove(PREF_EMBEDDED_SUBTITLE).apply()
        playback.selectSubtitle(track)
    }

    /** 字幕 in the player: a track inside the stream, remembered by its label for the next episode (#1610). */
    fun chooseSubtitle(track: EmbeddedSubtitle) {
        updateSettings { it.copy(subtitlesEnabled = true) }
        modePreferences.edit().putString(PREF_EMBEDDED_SUBTITLE, track.label).apply()
        playback.selectEmbeddedSubtitle(track)
    }

    /** 重试 on the phone audio player's error: asks the core again for the same episode, where it stopped. */
    internal fun retryPlayback() {
        val r = playback.request ?: return
        val resumeSec = (playback.positionMs() / 1000).toInt()
        playback.prepareSwitch(playOrigin)
        resolve(r, resumeSec)
    }

    fun switchAudioQuality(id: String) {
        val r = playback.request ?: return
        val resumeSec = if (playback.session?.isLive == true) null else (playback.positionMs() / 1000).toInt()
        resolve(r.copy(audioQuality = id), resumeSec)
    }

    /** Plays a dubbed video's other language from where it is (#758). */
    fun switchAudioTrack(id: String) {
        val r = playback.request ?: return
        resolve(r.copy(audioTrack = id), (playback.positionMs() / 1000).toInt())
    }

    fun switchRoute(id: String) {
        val r = playback.request ?: return
        val s = playback.session ?: return
        val resumeSec = if (s.isLive) null else (playback.positionMs() / 1000).toInt()
        val current = s.episodes.firstOrNull { it.index == s.currentEpisodeIndex }
        val activeRoute = s.routes.firstOrNull { it.active }?.id
        val request = when {
            s.source == Mode.TVBOX && current != null && activeRoute?.startsWith("route-") == true ->
                r.copy(routeId = id, episodeIndex = current.index, episodeId = "from:$activeRoute")
            s.source == Mode.BILI && current != null && id == "season" && r.routeId != id ->
                r.copy(routeId = id, episodeId = current.id)
            s.source == Mode.BILI && current != null && r.routeId == "season" && id != r.routeId ->
                r.copy(id = current.id, routeId = id, episodeIndex = 0, episodeId = current.ref.toString())
            else -> r.copy(routeId = id)
        }
        resolve(request, resumeSec)
    }

    /**
     * Plays [ep] from the route that is not playing, as the 合集 or 分P list beside the other (#699). Leaving
     * 合集 for 分P stays on the video now playing, whose BVID the 合集 list holds.
     */
    fun playRouteEpisode(routeId: String, ep: Episode) {
        val r = playback.request ?: return
        val s = playback.session ?: return
        val current = s.episodes.firstOrNull { it.index == s.currentEpisodeIndex }
        val id = if (r.routeId == "season" && current != null) current.id else r.id
        resolve(r.copy(id = id, routeId = routeId, episodeIndex = ep.index, episodeId = ep.id), startAtSec = 0)
    }

    fun playEpisode(index: Int) {
        val s = playback.session ?: return
        val r = playback.request ?: return
        val ep = s.episodes.firstOrNull { it.index == index } ?: return
        if (playback.tryAdvanceToQueuedNext(ep.index)) return
        val req = r.copy(episodeIndex = ep.index, episodeId = ep.id)
        val start = if (s.source == Mode.HONGGUO) null else 0
        val cached = prefetched.remove(prefetchKey(req))
        if (cached != null) {
            resolveJob?.cancel()
            cancelEpisodePrefetch()
            resolveMs = 0
            onSessionResolved(cached, req, startAtSec = start)
            return
        }
        if (playback.canSeamlessEpisodeSwitch()) {
            playback.prepareEpisodeSwitch()
        } else {
            playback.prepareSwitch()
        }
        resolve(req, start)
    }

    private fun episodeStep(delta: Int) {
        val s = playback.session ?: return
        val pos = s.episodes.indexOfFirst { it.index == s.currentEpisodeIndex }
        val next = s.episodes.getOrNull(pos + delta)?.takeUnless { s.source == Mode.TVBOX && it.isVarietyCut }
        if (next == null) {
            showToast(if (delta > 0) "已经是最后一集" else "已经是第一集")
            return
        }
        playEpisode(next.index)
    }

    internal fun updateSleepSettings(settings: SleepSettings) {
        sleepSettings = settings
        settings.save(sleepPrefs)
        scheduleDailySleep()
    }

    private fun scheduleDailySleep() {
        dailyJob?.cancel()
        if (!sleepSettings.daily) return
        dailyJob = timerScope.launch {
            while (true) {
                val now = localTime()
                val wait = dailySleepDelayMs(now, sleepSettings.minuteOfDay, sleepPrefs.getInt("lastDate", 0))
                if (wait == 0L && (started || playback.isPlaying)) {
                    sleepPrefs.edit().putInt("lastDate", now.sleepDate).apply()
                    sleepTimer.expire()
                }
                // Recheck the local clock after timezone and system time changes.
                delay(if (wait > 0) minOf(wait, 60_000L) else 60_000L)
            }
        }
    }

    fun selectSleepTimer(preset: SleepTimerPreset) {
        val wasActive = sleepTimer.state.isActive
        sleepTimer.select(preset)
        syncSeamlessAutoAdvance()
        if (preset != SleepTimerPreset.OFF || wasActive) {
            showToast(
                when {
                    preset == SleepTimerPreset.OFF && sleepSettings.daily -> "已关闭单次定时，每天 ${sleepSettings.timeLabel} 仍生效"
                    preset != SleepTimerPreset.OFF && sleepSettings.autoExit -> "已设置：${preset.label}后倒计时退出"
                    else -> sleepTimerSelectedToast(preset)
                },
            )
        }
    }

    fun openSleepTimerModal() {
        val st = remote
        if (st is RemoteState.ShortFeed && st.phase != ShortPhase.FEED_PLAYING) {
            intent(UiIntent.PickedFromList)
        }
        if ((remote as? RemoteState.Modal)?.kind != ModalKind.SLEEP_TIMER) {
            intent(UiIntent.OpenModal(ModalKind.SLEEP_TIMER))
        }
    }

    fun dismissSleepExpired() {
        if (!sleepTimer.state.isExpired) return
        sleepTimer.dismissExpired()
        when (remote) {
            is RemoteState.LongPlayer, is RemoteState.ShortFeed -> {
                val reopen = playback.reopenRequestAfterSuspend()
                if (reopen != null) resolve(reopen.first, reopen.second) else playback.resumeFromSleep()
            }
            RemoteState.BrowseRail -> run(Effect.FocusRail)
            RemoteState.BrowseContent -> run(Effect.FocusContent)
            else -> Unit
        }
    }

    fun exitForSleep() {
        sleepTimer.clear()
        resolveJob?.cancel()
        clearPrefetched()
        dailyJob?.cancel()
        playback.close()
        CoreRuntime.stop()
        _exit.trySend(ExitReason.SLEEP)
    }

    private fun onSleepTimerExpired() {
        resolveJob?.cancel()
        cancelEpisodePrefetch()
        playback.setSeamlessAutoAdvance(false)
        playback.pauseForSleep()
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.SLEEP_TIMER) {
            intent(UiIntent.CloseModal)
        }
    }

    private fun syncSeamlessAutoAdvance() {
        playback.setSeamlessAutoAdvance(
            canSeamlessAutoAdvance(
                session = playback.session,
                isShortFeed = remote is RemoteState.ShortFeed,
                autoplayNext = settings.autoplayNext,
                skipIntroOutro = settings.skipIntroOutro,
                sleepTimerState = sleepTimer.state,
            ),
        )
    }

    private fun cancelEpisodePrefetch() {
        preloadJob?.cancel()
        preloadJob = null
        preloadKey = null
        episodePrefetchKey = null
        episodeRetry.reset()
    }

    private val episodeRetry = EpisodeRetry()

    private fun onPlaybackProgressTick(session: PlaySession, positionMs: Long, durationMs: Long) {
        val nextReq = nextHongguoEpisodeRequest(session, playback.request, positionMs, durationMs) ?: return
        val key = prefetchKey(nextReq)
        if (background || sleepTimer.state.isExpired || episodePrefetchKey == key || resolveJob?.isActive == true) return
        if (remote !is RemoteState.ShortFeed && !settings.autoplayNext) return
        val resolved = prefetched[key] ?: return startPreload(nextReq)
        episodePrefetchKey = key
        val autoAdvance = canSeamlessAutoAdvance(
            session, remote is RemoteState.ShortFeed, settings.autoplayNext,
            settings.skipIntroOutro, sleepTimer.state,
        )
        playback.queueNext(session.sessionId, resolved, nextReq, autoAdvance)
    }

    private fun onSeamlessEpisodeTransition(nextSession: PlaySession, nextRequest: PlayRequest) {
        prefetched.remove(prefetchKey(nextRequest))
        cancelEpisodePrefetch()
        if (remote is RemoteState.ShortFeed) {
            comments = null
            resolveMs = 0
            prefetchNext()
        }
    }

    internal fun onPlaybackEnded() {
        if (sleepTimer.state.isExpired) {
            playback.pauseForSleep()
            return
        }
        if (sleepTimer.onMediaEnded()) return
        val s = playback.session ?: return
        undecodableRun = 0
        val inShortFeed = inShortFeed
        // With 自动连播 off, a phone short loops, as the apps it comes from (iOS). With it on, the feed moves on (#1144).
        if (touchRouting && inShortFeed && !settings.autoplayNext && loopsOnPhone(s)) {
            playback.player?.let {
                it.repeatMode = Player.REPEAT_MODE_ONE
                it.seekTo(0)
                it.playWhenReady = true
            }
            return
        }
        if (touchRouting && inShortFeed && s.source == Mode.HONGGUO && !settings.autoplayNext) return
        when (val action = nextPlaybackAfterEnd(s, isShortFeed = inShortFeed, autoplayNext = settings.autoplayNext)) {
            EndOfPlaybackAction.None -> Unit
            is EndOfPlaybackAction.Episode -> playEpisode(action.index)
            is EndOfPlaybackAction.NextCard -> advanceToNextCard(s, action.card, inShortFeed, action.seasonTransition)
            EndOfPlaybackAction.ShortQueueNext -> stepQueue(+1)
            EndOfPlaybackAction.ShowLastEpisodeToast -> showToast("已经是最后一集")
        }
    }

    /** Cards in a row [skipUndecodable] left; a swipe or a card played to its end starts it over. */
    private var undecodableRun = 0

    /** With 自动连播 on, a feed goes on past a card nothing decodes instead of stopping on it (#1451). */
    private fun skipUndecodable() {
        val s = playback.session
        val stepsEpisodes = s != null && s.episodes.size > 1
        if (!inShortFeed || !settings.autoplayNext || stepsEpisodes || playbackQueue?.step(+1) == null) return
        // Several in a row are the device's trouble, not theirs: stop with the error on screen.
        if (undecodableRun >= MAX_UNDECODABLE_SKIPS) return
        undecodableRun++
        showToast("这条无法解码，已跳到下一条")
        stepQueue(+1)
    }

    private fun advanceToNextCard(previous: PlaySession, next: MediaCard, inShortFeed: Boolean, seasonTransition: Boolean) {
        detailStore.syncDetailForSeriesSwitch(previous, next)
        if (seasonTransition && next.source == Mode.HONGGUO) {
            val label = next.badge.ifBlank { next.title }.ifBlank { "下一季" }
            showToast("已自动连播下一季：$label")
        }
        if (inShortFeed) {
            val existing = playbackQueue?.cards.orEmpty()
            val idx = existing.indexOfFirst { it.source == next.source && it.id == next.id }
            playbackQueue = if (idx >= 0) playbackQueue?.copy(index = idx) else PlaybackQueue(listOf(next), 0, null)
            playOrigin = next
            if (next.id != previous.id) {
                shortDrawerTab = ShortDrawerTab.EPISODES
                clearShortDetail()
                resetComments()
            }
            playback.prepareSwitch(next)
            resolve(queuedRequestFor(next), startAtSec = 0)
            return
        }
        playOrigin = next
        playback.prepareSwitch(next)
        play(queuedRequestFor(next), live = next.isLive, startAtSec = 0)
    }

    // --- vertical feed ---

    private fun playQueuedCard(startAtSec: Int? = null) {
        val q = playbackQueue ?: return
        playOrigin = q.current
        playback.prepareSwitch(q.current)
        resolve(queuedRequestFor(q.current), startAtSec)
    }

    /** A swipe on the phone feed: a drama steps episodes, a feed steps videos. */
    internal fun stepShortFeed(delta: Int) = shortStep(delta)

    /**
     * A quality picked while playing a queue carries to the next card from the same source, but not one
     * the title stepped down to (#1546).
     */
    private fun queuedRequestFor(card: MediaCard): PlayRequest {
        val now = playback.request
        val carried = now?.takeIf { it.source == card.source }?.let(::askedQuality).orEmpty()
        val request = requestFor(card).copy(quality = carried)
        return if (card.isLive) request else request.withDecodableQuality()
    }

    /** ↑/↓ in the vertical stage: a drama steps episodes, a feed steps videos. */
    private fun shortStep(delta: Int) {
        undecodableRun = 0
        val s = playback.session
        if (s != null && s.episodes.size > 1) {
            episodeStep(delta)
            return
        }
        stepQueue(delta)
    }

    private fun videoStep(delta: Int) {
        val session = playback.session ?: return
        if (session.episodes.size > 1) episodeStep(delta) else stepQueue(delta)
    }

    private fun stepQueue(delta: Int) {
        val now = playbackQueue ?: return
        val q = now.step(delta)
        if (q != null) {
            playbackQueue = q
            playQueuedCard()
        }
        // Near the end, and at it too: a page that brought nothing playable (图文 are left out) or had not come
        // yet left ↓ only saying 没有更多了, with the list stuck at a card or two (#267).
        if (q != null || delta > 0) loadMoreNearEnd(q ?: now)
        if (q == null) {
            val key = now.feedKey
            val more = delta > 0 && key != null && if (key.startsWith("search:")) {
                libraryStore.hasMoreSearchForFeedKey(key)
            } else {
                feeds[key]?.load?.valueOrNull?.hasMore == true
            }
            showToast(if (delta < 0) "已经是第一个" else if (more) "正在加载更多…" else "没有更多了")
        }
    }

    private fun loadMoreNearEnd(queue: PlaybackQueue) {
        val key = queue.feedKey ?: return
        if (queue.index < queue.cards.size - 3) return
        if (key.startsWith("search:")) {
            libraryStore.loadMoreSearchByFeedKey(key)
        } else {
            val (m, ch) = key.split('/', limit = 2)
            Mode.fromId(m)?.let { loadMore(it, ch) }
        }
    }

    private fun nextPrefetchRequest(): PlayRequest? =
        nextPrefetchRequest(playback.session, playback.request, playbackQueue, ::queuedRequestFor)

    /**
     * The session [prefetchNext] holds or is fetching for [request], started now if the feed's next
     * page asks first: the warm pool shows its frame 0 and the main player takes it on the swipe, so
     * a swipe costs one `/api/v1/play`. The view model keeps owning it; null when it is not the next page.
     */
    internal suspend fun sharedPrefetch(request: PlayRequest): PlaySession? {
        // The warm pool can mount before the current card opens. Wait for its session
        // so opening it cannot discard a preload started against the previous card.
        resolveJob?.join()
        val key = prefetchKey(request)
        prefetched[key]?.let { return it }
        if (nextPrefetchRequest()?.let(::prefetchKey) != key) return null
        prefetchNext()
        if (preloadKey == key) preloadJob?.join()
        return prefetched[key]
    }

    /** Resolves the next episode, season, or feed card in the background so advance starts at once. */
    private fun prefetchNext() {
        if (playback.session?.isLive == true) return
        val next = nextPrefetchRequest() ?: return
        startPreload(next)
    }

    // Main-thread ownership. Manual selection joins the same job and consumes its cache entry.
    private fun startPreload(req: PlayRequest) {
        val c = client ?: return
        val key = prefetchKey(req)
        if (background || sleepTimer.state.isExpired || key in prefetched || key == preloadKey ||
            !episodeRetry.allowed(key, SystemClock.elapsedRealtime())
        ) return
        preloadJob?.cancel()
        preloadKey = key
        val active = playback.session?.sessionId
        preloadJob = viewModelScope.launch(start = CoroutineStart.LAZY) {
            try {
                if (req.source == Mode.HONGGUO) playback.lastReport?.join()
                // A skipped prefetch still owns the core session until its ID returns so it can be closed.
                val result = runCatching { withContext(NonCancellable) { c.play(req, active) } }
                if (!isActive || preloadJob !== coroutineContext[Job] || preloadKey != key || active != playback.session?.sessionId) {
                    result.getOrNull()?.let { closeCorePlayAsync(it.sessionId) }
                    return@launch
                }
                result.onSuccess {
                    episodeRetry.reset()
                    storePrefetched(key, it)
                }.onFailure { episodeRetry.failed(key, SystemClock.elapsedRealtime()) }
            } finally {
                if (preloadJob === coroutineContext[Job]) {
                    preloadJob = null
                    preloadKey = null
                }
            }
        }
        preloadJob?.start()
    }

    private fun storePrefetched(key: String, session: PlaySession) {
        prefetched.remove(key)?.let { previous ->
            if (previous.sessionId != session.sessionId) closeCorePlayAsync(previous.sessionId)
        }
        prefetched[key] = session
        while (prefetched.size > (if (lowRam) 1 else MAX_PREFETCHED)) {
            val iterator = prefetched.entries.iterator()
            if (!iterator.hasNext()) break
            val evicted = iterator.next().value
            iterator.remove()
            closeCorePlayAsync(evicted.sessionId)
        }
    }

    private fun closeCorePlayAsync(sessionId: String) {
        if (sessionId.isBlank()) return
        val c = client ?: return
        viewModelScope.launch { runCatching { c.closePlay(sessionId) } }
    }

    private fun clearPrefetched() {
        cancelEpisodePrefetch()
        playback.discardQueuedNext()
        val unused = prefetched.values.map { it.sessionId }
        prefetched.clear()
        unused.forEach(::closeCorePlayAsync)
    }

    // --- player comments & short drawer ---

    private fun resetComments() {
        commentsJob?.cancel()
        commentsJob = null
        comments = null
        replyThreads = ReplyThreads()
    }

    fun loadComments(force: Boolean = false) {
        val s = playback.session ?: return
        val c = client ?: return
        val targetId = commentTargetId(s)
        val key = commentSessionKey(s)
        val cur = comments
        if (!force && cur != null && cur.sessionKey == key && (cur.load is Load.Ready || cur.load == Load.Loading)) {
            return
        }
        commentsJob?.cancel()
        val pending = CommentsState(sessionKey = key, load = Load.Loading)
        comments = pending
        replyThreads = ReplyThreads(sessionKey = key)
        commentsJob = viewModelScope.launch {
            val result = runCatching { c.comments(s.source, targetId, "") }
            ensureActive()
            if (comments !== pending) return@launch
            comments = pending.copy(load = result.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }))
        }
    }

    fun loadMoreComments() {
        val s = playback.session ?: return
        val c = client ?: return
        val cur = comments ?: return
        val targetId = commentTargetId(s)
        val key = commentSessionKey(s)
        if (cur.sessionKey != key) return
        val pageNow = cur.load.valueOrNull ?: return
        if (!pageNow.hasMore || pageNow.nextCursor.isEmpty() || cur.loadingMore) return
        val pending = cur.copy(loadingMore = true, loadMoreError = null)
        comments = pending
        commentsJob = viewModelScope.launch {
            val result = runCatching { c.comments(s.source, targetId, pageNow.nextCursor) }
            ensureActive()
            if (comments !== pending) return@launch
            comments = result.fold(
                onSuccess = { next ->
                    pending.copy(load = Load.Ready(mergeCommentPage(pageNow, next)), loadingMore = false, loadMoreError = null)
                },
                onFailure = { err ->
                    pending.copy(loadingMore = false, loadMoreError = errorOf(err).message)
                },
            )
        }
    }

    fun shareCurrentVideo() {
        val s = playback.session ?: return
        val url = sessionShareUrl(s) ?: return showToast("这个视频没有可分享的网页链接", ToastLevel.WARN)
        runCatching { getApplication<Application>().startActivity(shareIntent(s.title, url)) }
            .onFailure { showToast("没有可以分享的应用", ToastLevel.ERROR) }
    }

    fun toggleCommentReplies(index: Int, comment: Comment) {
        val s = playback.session ?: return
        val key = replyThreadKey(index, comment)
        val sessionKey = commentSessionKey(s)
        val cur = replyThreads.takeIf { it.sessionKey == sessionKey } ?: ReplyThreads(sessionKey)
        val thread = cur.threads[key] ?: ReplyThread()
        replyThreads = cur.copy(threads = cur.threads + (key to thread.copy(expanded = !thread.expanded)))
        if (!thread.expanded && thread.page == null && needsReplyFetch(comment)) loadCommentReplies(index, comment)
    }

    /** Fetches the first page of a thread, or the next one once a page is in; a no-op while one is in flight. */
    fun loadCommentReplies(index: Int, comment: Comment) {
        val s = playback.session ?: return
        val c = client ?: return
        val key = replyThreadKey(index, comment)
        val sessionKey = commentSessionKey(s)
        val cur = replyThreads.takeIf { it.sessionKey == sessionKey } ?: return
        val thread = cur.threads[key] ?: return
        val base = thread.page
        if (thread.loading || (base != null && (!base.hasMore || base.nextCursor.isEmpty()))) return
        replyThreads = cur.copy(threads = cur.threads + (key to thread.copy(loading = true, error = null)))
        viewModelScope.launch {
            val result = runCatching { c.commentReplies(s.source, commentTargetId(s), comment.id, base?.nextCursor.orEmpty()) }
            val now = replyThreads.takeIf { it.sessionKey == sessionKey } ?: return@launch
            val t = now.threads[key] ?: return@launch
            val next = result.fold(
                { page -> t.copy(page = base?.let { mergeCommentPage(it, page) } ?: page, loading = false) },
                { err -> errorOf(err).let { t.copy(loading = false, error = it.message) } },
            )
            replyThreads = now.copy(threads = now.threads + (key to next))
        }
    }

    fun selectShortDrawerTab(tab: ShortDrawerTab) {
        shortDrawerTab = tab
        when (tab) {
            ShortDrawerTab.RELATED -> loadRelatedWorks()
            // The phone's comment sheet runs its own CommentsController: no second fetch here.
            ShortDrawerTab.COMMENTS -> if (!(touchRouting && inShortFeed) && (comments == null || comments?.load is Load.Failed)) loadComments()
            ShortDrawerTab.EPISODES -> Unit
        }
    }

    fun openShortDrawer(tab: ShortDrawerTab) {
        val st = remote as? RemoteState.ShortFeed ?: return
        selectShortDrawerTab(tab)
        if (st.phase == ShortPhase.SIDE_DRAWER) return
        intent(UiIntent.OpenShortDrawer)
    }

    fun openRelatedWorksDrawer() = openShortDrawer(ShortDrawerTab.RELATED)

    private fun clearShortDetail() {
        shortDetailJob?.cancel()
        shortDetailJob = null
        shortDetail = null
        shortDetailKey = null
    }

    fun loadRelatedWorks(force: Boolean = false) {
        val s = playback.session ?: return
        val key = s.source to s.id
        if (!force && shortDetailKey == key && (shortDetail is Load.Ready || shortDetail == Load.Loading)) return
        val cachedDetail = detail?.load?.valueOrNull
        val cachedCard = cachedDetail?.card ?: detail?.card
        if (!force && cachedDetail != null && cachedCard?.source == s.source && cachedCard.id == s.id) {
            shortDetailJob?.cancel()
            shortDetailKey = key
            shortDetail = Load.Ready(cachedDetail)
            return
        }
        val c = client ?: return
        shortDetailJob?.cancel()
        shortDetailKey = key
        shortDetail = Load.Loading
        shortDetailJob = viewModelScope.launch {
            val res = runCatching { c.detail(MediaCard(source = s.source, id = s.id)) }
            ensureActive()
            if (shortDetailKey != key) return@launch
            shortDetail = res.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) })
        }
    }

    /** Switches the active vertical drama player straight to a related version/season card (#399). */
    fun playRelatedCard(card: MediaCard) {
        if (card.reservationOnly()) {
            showToast("这部短剧还未上线")
            return
        }
        detailStore.syncDetailForSeriesSwitch(playback.session, card)
        val existing = playbackQueue?.cards.orEmpty()
        val idx = existing.indexOfFirst { it.source == card.source && it.id == card.id }
        playbackQueue = if (idx >= 0) playbackQueue?.copy(index = idx) else PlaybackQueue(listOf(card), 0, null)
        playOrigin = card
        shortDrawerTab = ShortDrawerTab.EPISODES
        clearShortDetail()
        resetComments()
        intent(UiIntent.PickedFromList)
        playback.prepareSwitch(card)
        resolve(queuedRequestFor(card))
    }

    /** Switches the active Hongguo drama player to another season from the episode drawer. */
    fun switchHongguoSeason(season: Season) {
        if (season.seriesId.isBlank() || season.seriesId == playback.session?.id) return
        if (season.upcoming) {
            showToast("${season.label.ifBlank { "该季" }}暂未上线")
            return
        }
        val card = shortDetail?.valueOrNull?.related?.firstOrNull {
            it.source == Mode.HONGGUO && it.id == season.seriesId
        } ?: MediaCard(
            source = Mode.HONGGUO,
            id = season.seriesId,
            title = season.title.ifBlank { season.label },
        )
        playRelatedCard(card)
    }

    /** Opens another Hongguo season from the detail screen's season picker. */
    fun openHongguoSeasonDetail(season: Season) {
        val currentId = detail?.load?.valueOrNull?.card?.id ?: detail?.card?.id.orEmpty()
        if (season.seriesId.isBlank() || season.seriesId == currentId) return
        if (season.upcoming) {
            showToast("${season.label.ifBlank { "该季" }}暂未上线")
            return
        }
        val card = detail?.load?.valueOrNull?.related?.firstOrNull {
            it.source == Mode.HONGGUO && it.id == season.seriesId
        } ?: MediaCard(
            source = Mode.HONGGUO,
            id = season.seriesId,
            title = season.title.ifBlank { season.label },
        )
        openDetail(card)
    }

    fun interact(action: InteractAction) {
        val s = playback.session ?: return
        val c = client ?: return
        val current = s.actions
        val target = when (action) {
            InteractAction.LIKE -> !current.liked
            InteractAction.COLLECT -> !current.collected
            InteractAction.FOLLOW -> !current.followed
            else -> true
        }
        viewModelScope.launch {
            val videoId = if (s.routes.any { it.id == "collection" && it.active }) commentTargetId(s) else s.id
            runCatching { c.interact(InteractRequest(s.source, videoId, action, target, authorIdOf(s))) }
                .onSuccess { a ->
                    if (playback.session?.sessionId == s.sessionId) playback.updateActions(a)
                    detailStore.syncDetailActionsIfMatches(s.source, s.id, a.collected, a.followed)
                    if (s.source == Mode.LIVE && action == InteractAction.FOLLOW) {
                        browseStore.invalidateMode(Mode.LIVE)
                        if (mode == Mode.LIVE) browseStore.loadChannels(Mode.LIVE)
                    }
                    showToast(actionToast(action, a))
                }
                .onFailure(::showError)
        }
    }

    internal fun authorIdOf(s: PlaySession): String =
        s.authorId.ifEmpty {
            playbackQueue?.current?.takeIf { it.id == s.id }?.creatorAuthorId
                ?: playOrigin?.takeIf { it.source == s.source && it.id == s.id }?.creatorAuthorId
                ?: ""
        }

    // --- live & recovery ---

    internal fun liveRequestFor(card: MediaCard): PlayRequest {
        val preferred = livePreferredQualityBySource[card.source]
            ?: playback.request?.takeIf { playback.session?.isLive == true && it.source == card.source }?.quality
        return requestFor(card).copy(quality = preferred.orEmpty())
    }

    private fun resetLiveRecoveryState() {
        liveRecoveryRoomKey = ""
        liveAutoDowngradeCount = 0
        liveFreshReconnectAttempted = false
    }

    private fun ensureLiveRecoveryRoom(session: PlaySession) {
        val key = "${session.source.id}|${session.id}"
        if (liveRecoveryRoomKey != key) {
            liveRecoveryRoomKey = key
            liveAutoDowngradeCount = 0
            liveFreshReconnectAttempted = false
        }
    }

    fun retryVod() {
        val request = playback.request ?: return
        if (playback.session?.isLive != false || playback.error == null) return
        playback.resetRecovery()
        recoverVod(request, recoveryPosition ?: (playback.positionMs() / 1000).toInt())
    }

    private fun recoverVod(request: PlayRequest, positionSec: Int): Boolean {
        if (background || client == null || resolveJob?.isActive == true || sleepTimer.state.isExpired ||
            (remote !is RemoteState.LongPlayer && remote !is RemoteState.ShortFeed)
        ) return false
        // Refresh the stream URL without consuming a prefetched copy of the failed session.
        prefetched.remove(prefetchKey(request))?.let { closeCorePlayAsync(it.sessionId) }
        val session = playback.session ?: return false
        val attempt = playback.recoveryAttempts
        val route = session.routes.firstOrNull { it.active }?.id ?: request.routeId
        val backup = session.routes.firstOrNull { route.isNotBlank() && it.id.isNotBlank() && it.id != route }
        val lower = nextLowerLiveQuality(session.qualities)
        val target = when {
            playback.decoderFailure -> request
            attempt == 1 && backup != null -> request.copy(routeId = backup.id)
            attempt >= 2 && lower != null && autoLowerQuality -> request.copy(quality = lower.id)
            else -> request
        }
        if (attempt >= 2 && lower != null && !autoLowerQuality) showToast("播放不稳定，可在菜单中降低画质")
        recoveryPosition = positionSec
        playback.prepareEpisodeSwitch()
        resolve(target, positionSec, recovering = true)
        return true
    }

    /** Refreshes a TVBox direct URL once after a transient HTTP or container failure (#1127). */
    internal fun onVodStreamError(error: PlaybackException, positionMs: Long): Boolean {
        val s = playback.session ?: return false
        val r = playback.request ?: return false
        if (s.source != Mode.TVBOX) return false
        playback.prepareSwitch(playOrigin)
        resolve(r, (positionMs.coerceAtLeast(0L) / 1000L).toInt())
        return true
    }

    internal fun onLivePlayerError(e: PlaybackException): Boolean {
        val s = playback.session ?: return false
        val r = playback.request ?: return false
        if (!s.isLive) return false
        ensureLiveRecoveryRoom(s)
        val next = nextLowerLiveQuality(s.qualities)
        if (next != null && liveAutoDowngradeCount < MAX_LIVE_AUTO_DOWNGRADES) {
            liveAutoDowngradeCount++
            showToast("直播流中断，已自动切换至${next.label}")
            playback.prepareSwitch(playOrigin)
            resolve(r.copy(quality = next.id), startAtSec = null)
            return true
        }
        if (!liveFreshReconnectAttempted) {
            liveFreshReconnectAttempted = true
            showToast("直播连接中断，正在自动重连…")
            playback.prepareSwitch(playOrigin)
            resolve(r, startAtSec = null)
            return true
        }
        return false
    }

    internal fun onLivePlayerStall(): Boolean {
        val s = playback.session ?: return false
        val r = playback.request ?: return false
        if (!s.isLive) return false
        ensureLiveRecoveryRoom(s)
        val next = nextLowerLiveQuality(s.qualities) ?: return false
        if (liveAutoDowngradeCount >= MAX_LIVE_AUTO_DOWNGRADES) return false
        liveAutoDowngradeCount++
        showToast("网络卡顿，已自动降低画质至${next.label}")
        resolve(r.copy(quality = next.id), startAtSec = null)
        return true
    }

    fun reconnectLive() {
        val r = playback.request ?: return
        resetLiveRecoveryState()
        playback.prepareSwitch(playOrigin)
        showToast("正在刷新重连直播…")
        resolve(r, startAtSec = null)
    }

    fun playLiveChannel(index: Int) {
        val l = liveList ?: return
        val card = l.flat.getOrNull(index) ?: return
        liveList = l.copy(index = index)
        playOrigin = card
        resetLiveRecoveryState()
        playback.resetLiveRecovery()
        resolve(liveRequestFor(card))
    }

    /** ↑↓, CH± or a swipe on live (#352): the channel's name shows at once, before its stream resolves. */
    private fun liveStep(delta: Int) {
        val l = liveList ?: return
        val i = l.step(delta) ?: return showToast("没有别的直播可以切换")
        val card = l.flat[i]
        showToast("${i + 1}/${l.flat.size}  " + listOf(card.author, card.title).filter { it.isNotEmpty() }.joinToString(" · "))
        playLiveChannel(i)
    }

    // ---------------------------------------------------------------- search & history (delegated to LibraryStore)

    fun openGlobalSearch() = libraryStore.openGlobalSearch()

    fun openSearchTab() = libraryStore.openSearchTab()

    fun openModeSearch(
        targetMode: Mode = mode,
        returnPage: Page = if (page == Page.SEARCH) libraryStore.returnPageOrDefault() else page,
    ) {
        if (!modeSupportsSearch(targetMode)) return
        if (remote !is RemoteState.Browse) {
            leaveOverlays()
        }
        libraryStore.openModeSearch(targetMode, returnPage)
    }

    fun exitModeSearch(): Boolean = libraryStore.exitModeSearch()

    fun setSearchText(text: String) = libraryStore.setSearchText(text)

    fun clearInput() = setSearchText("")

    fun submitSearch(query: String, allSources: Boolean = false) = libraryStore.submitSearch(query, allSources)

    fun retrySearch() = libraryStore.retrySearch()

    fun loadMoreSearch(section: SearchSection, retry: Boolean = false) = libraryStore.loadMoreSearch(section, retry)

    fun deleteRecent(query: String) = libraryStore.deleteRecent(query)

    fun refreshHistory(pulled: Boolean = false) = libraryStore.refreshHistory(pulled)

    internal fun syncHongguoCloud(force: Boolean = false) = libraryStore.syncHongguoCloud(force)

    fun deleteHongguoReservation(card: MediaCard) = libraryStore.deleteHongguoReservation(card)

    fun deleteHistory(card: MediaCard) = libraryStore.deleteHistory(card)

    internal fun historyPickKey(card: MediaCard) = libraryStore.historyPickKey(card)

    fun startHistoryPicks(first: MediaCard? = null) = libraryStore.startHistoryPicks(first)

    fun endHistoryPicks(afterDelete: Boolean = false) = libraryStore.endHistoryPicks(afterDelete)

    fun toggleHistoryPick(card: MediaCard) = libraryStore.toggleHistoryPick(card)

    fun toggleAllHistoryPicks() = libraryStore.toggleAllHistoryPicks()

    fun deletePickedHistory() = libraryStore.deletePickedHistory()

    // ---------------------------------------------------------------- app update (delegated to UpdateStore)

    fun checkUpdate() = updateStore.checkUpdate()

    fun downloadUpdate() = updateStore.downloadUpdate()

    fun cancelUpdate() = updateStore.cancelUpdate()

    fun installUpdate(force: Boolean = false) = updateStore.installUpdate(force)

    fun allowInstalls() = updateStore.allowInstalls()

    /** Back from background or system install-permission page (#505 D-3). */
    fun onResumed() {
        updateStore.onResumed()
        libraryStore.syncHongguoCloud(force = false)
    }

    // ---------------------------------------------------------------- settings, accounts & MyTV sources (delegated to AccountAndSourceStore)

    fun updateSettings(transform: (TvSettings) -> TvSettings) = accountStore.updateSettings(transform)

    fun isSignedIn(m: Mode = mode): Boolean = accountStore.isSignedIn(m)

    fun accountName(m: Mode = mode): String = accountStore.accountName(m)

    fun startLogin(m: Mode = mode) = accountStore.startLogin(m)

    fun closeLogin() = accountStore.closeLogin()

    fun openAccount(m: Mode) = accountStore.openAccount(m)

    fun logout(m: Mode) = accountStore.logout(m)

    fun closeModal() {
        intent(UiIntent.CloseModal)
    }

    fun refreshSources() = accountStore.refreshSources()

    fun addSource(
        kind: String,
        name: String,
        url: String,
        userAgent: String = "",
        onError: (String) -> Unit = ::showErrorMessage,
        onDone: () -> Unit = {},
    ) = accountStore.addSource(kind, name, url, userAgent, onError, onDone)

    private fun showErrorMessage(message: String) {
        if (message.isNotEmpty()) showToast(message, ToastLevel.ERROR)
    }

    fun activateSource(id: String) = accountStore.activateSource(id)

    fun addBuiltinCineFlowSource() = accountStore.addBuiltinCineFlowSource()

    fun deleteSource(id: String, kind: String) = accountStore.deleteSource(id, kind)

    // ---------------------------------------------------------------- lifecycle

    fun onStart() {
        started = true
        scheduleDailySleep()
        background = false
        val reopen = interruptedOpen ?: playback.reopenRequestAfterSuspend()
        interruptedOpen = null
        if (reopen != null) {
            if (!sleepTimer.state.isExpired) resolve(reopen.first, reopen.second, recovering = recoveryPosition != null)
        } else {
            playback.resume()
        }
    }

    fun onStop() {
        started = false
        background = true
        if (resolveJob?.isActive == true) {
            interruptedOpen = pendingOpen
            resolveJob?.cancel()
        }
        cancelEpisodePrefetch()
        playback.suspend(
            backgroundHoldMs = if (!showsTv && !lowRam) {
                PlaybackController.BACKGROUND_HOLD_MS
            } else {
                0L
            },
        )
        @Suppress("DEPRECATION")
        if (lowRam) trimMemory(android.content.ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW)
    }

    /** 上一个 / 下一个 in the background-playback notification act as the media keys would in the player. */
    private fun skipFromNotification(step: Int) {
        val key = if (step > 0) RemoteKey.NEXT else RemoteKey.PREVIOUS
        onKey(KeyInput(key, KeyPhase.DOWN))
        onKey(KeyInput(key, KeyPhase.UP))
    }

    fun trimMemory(level: Int) {
        CoreRuntime.trimMemory(level)
        val plan = planMemoryTrim(level)
        if (plan.clearPrefetched) clearPrefetched()
        // A video held in the background gives its player back once memory runs short (#1067).
        @Suppress("DEPRECATION")
        if (level >= android.content.ComponentCallbacks2.TRIM_MEMORY_MODERATE) playback.releaseBackgroundHold()
        when (plan.imageCache) {
            ImageTrimAction.NONE -> Unit
            ImageTrimAction.HALF -> imageLoader?.memoryCache?.let { mc -> mc.trimToSize(mc.size / 2) }
            ImageTrimAction.CLEAR -> imageLoader?.memoryCache?.clear()
        }
        if (plan.evictInactiveModes || plan.evictInactiveChannels) {
            val activeKey = channelId?.let { feedKey(mode, it) }
            val evict = feedKeysToEvict(
                keys = feeds.keys,
                activeMode = mode,
                activeFeedKey = activeKey,
                playingFeedKey = playbackQueue?.feedKey,
                evictInactiveChannels = plan.evictInactiveChannels || lowRam,
            )
            browseStore.evictFeeds(evict)
        }
    }

    override fun onCleared() {
        libraryStore.cancelBackgroundJobs()
        dailyJob?.cancel()
        eventsJob?.cancel()
        sleepTimer.clear()
        if (AudioPlaybackService.sessionPlayer === mediaSessionPlayer) AudioPlaybackService.sessionPlayer = null
        if (AudioPlaybackService.bitmapLoader === playback.bitmapLoader) AudioPlaybackService.bitmapLoader = null
        if (AudioPlaybackService.bitmapLoaderClient === mediaBitmapClient) AudioPlaybackService.bitmapLoaderClient = null
        playback.close()
        CoverImages.shutdown(imageLoader)
        imageLoader = null
        CoreRuntime.stop()
    }

    companion object {
        internal const val HONGGUO_CLOUD_SYNC_DEBOUNCE_MS = LibraryStore.HONGGUO_CLOUD_SYNC_DEBOUNCE_MS
    }
}
