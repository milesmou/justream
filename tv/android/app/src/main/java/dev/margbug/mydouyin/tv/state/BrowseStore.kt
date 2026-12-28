package dev.margbug.mydouyin.tv.state

import android.content.SharedPreferences
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.Shelf
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.ui.BILI_HOME_REFRESH_CAP
import dev.margbug.mydouyin.tv.ui.FeedState
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.ModeGroup
import dev.margbug.mydouyin.tv.ui.ModeGroupMemory
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.beginShelf
import dev.margbug.mydouyin.tv.ui.dedupCards
import dev.margbug.mydouyin.tv.ui.errorOf
import dev.margbug.mydouyin.tv.ui.finishShelf
import dev.margbug.mydouyin.tv.ui.isCursorExpired
import dev.margbug.mydouyin.tv.ui.libraryFilter
import dev.margbug.mydouyin.tv.ui.mergeBiliHomeRefresh
import dev.margbug.mydouyin.tv.ui.theme.TvDims
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** Owns mode selection, channel tabs, paginated feeds, discover shelves, and hero spotlight. */
internal class BrowseStore(
    private val scope: CoroutineScope,
    private val prefs: SharedPreferences,
    private val clientProvider: () -> CoreClient?,
    private val hiddenModesProvider: () -> Set<Mode>,
    private val playingFeedKeyProvider: () -> String?,
    private val onAppendFeedQueue: (feedKey: String, items: List<MediaCard>) -> Unit,
    private val onModeChangedResetSearch: () -> Unit,
    private val onClearSearchLock: () -> Unit,
    private val onRefreshSources: () -> Unit,
    private val onResetCardFocus: () -> Unit,
    private val showToast: (String, ToastLevel) -> Unit,
    private val showError: (Throwable) -> Unit,
) {
    var modes by mutableStateOf(Mode.available.map { ModeInfo(it) })
        private set
    var mode by mutableStateOf(Mode.HONGGUO)
        private set
    private var groupMemory by mutableStateOf(
        ModeGroupMemory.decode(prefs.all["groupModes"] as? String),
    )
    var channels by mutableStateOf<Load<List<ChannelTab>>>(Load.Loading)
        private set
    var channelId by mutableStateOf<String?>(null)
        private set
    var page by mutableStateOf(Page.FEED)
        private set
    val feeds = mutableStateMapOf<String, FeedState>()
    var hero by mutableStateOf<MediaCard?>(null)
        private set
    var browseRefreshGeneration by mutableIntStateOf(0)
        private set

    private var channelsJob: Job? = null
    private var heroJob: Job? = null

    fun selectPage(next: Page) {
        page = next
    }

    fun bumpRefreshGeneration() {
        browseRefreshGeneration++
    }

    suspend fun loadModes() {
        val c = clientProvider() ?: return
        runCatching { c.modes() }.onSuccess { list ->
            val byId = list.associateBy { it.id }
            modes = Mode.available.map { byId[it] ?: ModeInfo(it) }
        }
    }

    fun modeInfo(m: Mode = mode): ModeInfo = modes.firstOrNull { it.id == m } ?: ModeInfo(m)

    fun primaryMode(group: ModeGroup): Mode = groupMemory.primaryMode(group, mode, hiddenModesProvider())

    fun chooseMode(m: Mode) {
        if (modes.none { it.id == m } || m in hiddenModesProvider()) return
        groupMemory = groupMemory.remember(m)
        prefs.edit().putString("groupModes", groupMemory.encode()).apply()
        selectMode(m)
    }

    fun selectMode(m: Mode) {
        if (m !in Mode.available) return
        groupMemory = groupMemory.remember(m)
        if (m != mode) {
            onModeChangedResetSearch()
        }
        if (m != mode || channels !is Load.Ready) {
            mode = m
            hero = null
            channelId = null
            loadChannels(m)
        }
        onResetCardFocus()
        page = Page.FEED
    }

    fun loadChannels(m: Mode) {
        val c = clientProvider() ?: return
        channelsJob?.cancel()
        channels = Load.Loading
        channelsJob = scope.launch {
            val result = runCatching { c.channels(m) }
            ensureActive()
            channels = result.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) })
            val list = channels.valueOrNull.orEmpty()
            if (channelId == null || list.none { it.id == channelId }) {
                list.firstOrNull()?.let { selectChannel(it, showFeed = false) }
            }
        }
    }

    fun currentChannel(): ChannelTab? = channels.valueOrNull?.firstOrNull { it.id == channelId }

    fun selectChannel(tab: ChannelTab, showFeed: Boolean = true) {
        channelId = tab.id
        if (showFeed) {
            onClearSearchLock()
            page = Page.FEED
        }
        onResetCardFocus()
        hero = null
        when (tab.kind) {
            ChannelKind.SOURCES -> onRefreshSources()
            else -> ensureFeed(mode, tab.id)
        }
    }

    fun feedKey(m: Mode, channel: String) = "${m.id}/$channel"

    fun ensureFeed(m: Mode, channel: String) {
        val key = feedKey(m, channel)
        val st = feeds[key]
        if (st == null || st.load is Load.Failed || (m == Mode.HONGGUO && channel == "track")) {
            loadFeed(m, channel, st?.filter ?: emptyMap())
        }
    }

    fun reloadFeed() {
        val ch = channelId ?: return
        val st = feeds[feedKey(mode, ch)]
        if (st?.load is Load.Ready) refreshFeed(mode, ch) else loadFeed(mode, ch, st?.filter ?: emptyMap())
    }

    private fun refreshFeed(m: Mode, channel: String) {
        val c = clientProvider() ?: return
        val key = feedKey(m, channel)
        val st = feeds[key] ?: return
        if (st.refreshing) return
        val previous = st.load.valueOrNull
        feeds[key] = st.copy(refreshing = true, loadingMore = false)
        scope.launch {
            val r = runCatching { c.feed(m, channel, "", st.filter) }
            val now = feeds[key]?.takeIf { it.refreshing } ?: return@launch
            feeds[key] = r.fold(
                {
                    val page = if (m == Mode.BILI && channel == "home" && st.filter.isEmpty() && previous != null) {
                        mergeBiliHomeRefresh(previous, it)
                    } else {
                        it
                    }
                    FeedState(Load.Ready(page), now.filter)
                },
                {
                    showError(it)
                    now.copy(refreshing = false)
                },
            )
        }
    }

    val browseRefreshing: Boolean
        get() = currentChannel()?.let { feeds[feedKey(mode, it.id)] }?.refreshing == true

    fun stepChannel(step: Int): Boolean {
        val tabs = channels.valueOrNull.orEmpty()
        val at = tabs.indexOfFirst { it.id == channelId }
        val next = tabs.getOrNull(at + step)?.takeIf { at >= 0 } ?: return false
        selectChannel(next)
        return true
    }

    fun setFilter(key: String, value: String) {
        val ch = channelId ?: return
        val state = feeds[feedKey(mode, ch)] ?: FeedState()
        if (state.switchingSite != null) return
        val filter = when {
            mode == Mode.TVBOX && ch == "library" -> state.libraryFilter(key, value)
            mode == Mode.BILI && ch == "pgc" && key == "type" && value != (state.filter[key] ?: "1") ->
                mapOf(key to value)
            else -> state.filter + (key to value)
        }
        loadFeed(mode, ch, filter)
    }

    fun loadFeed(m: Mode, channel: String, filter: Map<String, String>) {
        val c = clientProvider() ?: return
        val key = feedKey(m, channel)
        val library = m == Mode.TVBOX && channel == "library"
        val previous = feeds[key]?.takeIf { library && it.load is Load.Ready }
        val site = filter["site"]?.takeIf { previous != null && filter.size == 1 }
        val shown = feeds[key]
        val pending = if (site != null && previous != null) {
            previous.copy(loadingMore = true, switchingSite = site)
        } else FeedState(Load.Loading, filter, previous = shown?.load?.valueOrNull ?: shown?.previous)
        if (feeds[key] == pending) return
        feeds[key] = pending
        scope.launch {
            val query = if (m == Mode.TVBOX && channel == "discover") filter + ("lazy" to "1") else filter
            val r = runCatching { c.feed(m, channel, "", query) }
            if (feeds[key] === pending) {
                if (site != null && previous != null && r.isFailure) {
                    feeds[key] = previous.copy(loadingMore = false)
                    if (mode == m && channelId == channel) showToast("切换失败，已保留原片源", ToastLevel.INFO)
                    return@launch
                }
                val applied = if (library && filter.size == 1 && r.isSuccess) filter - "site" else filter
                feeds[key] = FeedState(r.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }), applied)
                if (site != null && r.isSuccess) {
                    feeds.remove(feedKey(m, "discover"))
                    val winner = r.getOrNull()?.filters?.firstOrNull { it.key == "site" }?.options?.firstOrNull()
                    if (winner != null && winner.value != site && mode == m && channelId == channel) {
                        showToast("所选站点暂不可用，当前使用 ${winner.label}", ToastLevel.INFO)
                    }
                }
            }
        }
    }

    fun loadDiscoverShelf(key: String, row: Shelf) {
        val c = clientProvider() ?: return
        if (key != feedKey(Mode.TVBOX, "discover")) return
        feeds[key] = feeds[key]?.beginShelf(row) ?: return
        scope.launch {
            val next = runCatching { c.feed(Mode.TVBOX, "discover", row.cursor) }.getOrNull()
            feeds[key]?.let { feeds[key] = it.finishShelf(row, next) }
        }
    }

    fun loadMore(m: Mode, channel: String) {
        val c = clientProvider() ?: return
        val key = feedKey(m, channel)
        val st = feeds[key] ?: return
        val pageNow = st.load.valueOrNull ?: return
        if (!pageNow.hasMore || st.loadingMore || st.refreshing) return
        val pending = st.copy(loadingMore = true, loadMoreError = null)
        feeds[key] = pending
        scope.launch {
            val filter = if (m == Mode.TVBOX && channel == "library") st.libraryFilter() else st.filter
            var fetched = runCatching { c.feed(m, channel, pageNow.nextCursor, filter) }
            if (fetched.exceptionOrNull().isCursorExpired()) {
                fetched = runCatching { c.feed(m, channel, "", filter) }
            }
            val next = fetched.getOrNull()
            if (next == null && key == playingFeedKeyProvider()) fetched.exceptionOrNull()?.let(showError)
            val current = feeds[key] ?: return@launch
            val base = current.load.valueOrNull ?: return@launch
            if (current !== pending) {
                val heroUpdated = base.hero != pageNow.hero
                if (!heroUpdated || !current.loadingMore || base.nextCursor != pageNow.nextCursor) return@launch
            }
            val merged = if (next == null) base else {
                val items = dedupCards(base.items, next.items)
                val boundedItems = if (m == Mode.BILI && channel == "home" && st.filter.isEmpty()) {
                    items.take(BILI_HOME_REFRESH_CAP)
                } else {
                    items
                }
                base.copy(
                    items = boundedItems,
                    nextCursor = next.nextCursor,
                    hasMore = next.hasMore,
                )
            }
            feeds[key] = current.copy(load = Load.Ready(merged), loadingMore = false, loadMoreError = fetched.exceptionOrNull()?.let { errorOf(it).message })
            if (next != null && next.items.isNotEmpty()) onAppendFeedQueue(key, next.items)
        }
    }

    fun invalidateMode(m: Mode) {
        feeds.keys.filter { it.startsWith("${m.id}/") }.forEach(feeds::remove)
        if (m == mode && page == Page.FEED) channelId?.let { ensureFeed(m, it) }
    }

    fun scheduleHero(card: MediaCard) {
        heroJob?.cancel()
        heroJob = scope.launch {
            delay(TvDims.HERO_DEBOUNCE_MS)
            hero = card
        }
    }

    fun refreshHongguoTrackIfActive() {
        if (page == Page.FEED && mode == Mode.HONGGUO && channelId == "track") {
            val key = feedKey(Mode.HONGGUO, "track")
            loadFeed(Mode.HONGGUO, "track", feeds[key]?.filter ?: emptyMap())
        }
    }

    fun pruneHongguoTrackFilter(filterValue: String, removePredicate: (MediaCard) -> Boolean) {
        val key = feedKey(Mode.HONGGUO, "track")
        feeds[key]?.let { st ->
            val ready = st.load.valueOrNull
            if (ready != null && st.filter["track"] == filterValue) {
                feeds[key] = st.copy(
                    load = Load.Ready(ready.copy(items = ready.items.filterNot(removePredicate))),
                )
            }
        }
    }

    fun updateModeSignedIn(target: Mode, signedIn: Boolean) {
        modes = modes.map {
            if (it.id == target) it.copy(signedIn = signedIn, needsLogin = !signedIn && it.needsLogin) else it
        }
    }

    fun evictFeeds(keys: List<String>) {
        keys.forEach(feeds::remove)
    }

    fun updateFeedHeroFollowed(key: String, followed: Boolean) {
        feeds[key]?.let { st ->
            val p = st.load.valueOrNull
            val h = p?.hero
            if (h != null) {
                val nextExtra = buildJsonObject {
                    h.extra.forEach { (k, v) -> put(k, v) }
                    put("followed", followed)
                }
                feeds[key] = st.copy(load = Load.Ready(p.copy(hero = h.copy(extra = nextExtra))))
            }
        }
    }
}
