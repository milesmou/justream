package dev.margbug.mydouyin.tv.state

import android.os.SystemClock
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.HistoryFailure
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.SearchSection
import dev.margbug.mydouyin.tv.core.SuggestResponse
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.hongguoReservationOnline
import dev.margbug.mydouyin.tv.core.hongguoSubscribeItemId
import dev.margbug.mydouyin.tv.core.isHongguoReservation
import dev.margbug.mydouyin.tv.ui.FOCUS_FIRST
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.SearchSubmission
import dev.margbug.mydouyin.tv.ui.SearchUi
import dev.margbug.mydouyin.tv.ui.errorOf
import dev.margbug.mydouyin.tv.ui.mergeSectionPage
import dev.margbug.mydouyin.tv.ui.modeSupportsSearch
import dev.margbug.mydouyin.tv.ui.searchQueueFeedKey
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch

/** Owns cross-platform search, suggestions/recents, watch history, batch deletion, and Hongguo cloud sync. */
internal class LibraryStore(
    private val scope: CoroutineScope,
    private val clientProvider: () -> CoreClient?,
    private val activeMode: () -> Mode,
    private val activePage: () -> Page,
    private val showPage: (Page) -> Unit,
    private val onEnterLockedSearch: (returnPage: Page, restoreKey: String?) -> Unit,
    private val onExitLockedSearch: (destPage: Page, restoreKey: String) -> Unit,
    private val currentCardFocusKey: (Page) -> String?,
    private val onAppendSearchQueue: (feedKey: String, items: List<MediaCard>) -> Unit,
    private val onRefreshHongguoTrackFeed: () -> Unit,
    private val onPruneHongguoTrackFilter: (filterValue: String, predicate: (MediaCard) -> Boolean) -> Unit,
    private val onEndHistoryPicksFocus: (afterDelete: Boolean) -> Unit,
    private val showToast: (String, ToastLevel) -> Unit,
    private val showError: (Throwable) -> Unit,
) {
    // --- search ---
    var search by mutableStateOf(SearchUi())
        private set
    var searchFieldFocused: Boolean = false
    private var searchReturnPage: Page? = null
    private var searchReturnFocusKey: String? = null
    private var suggestJob: Job? = null
    private var searchJob: Job? = null

    // --- history ---
    var history by mutableStateOf<Load<List<MediaCard>>>(Load.Loading)
        private set
    var historyModes by mutableStateOf<List<Mode>>(emptyList())
        private set
    var historyFailed by mutableStateOf<List<HistoryFailure>>(emptyList())
        private set
    var historyPulled by mutableStateOf(false)
        private set
    var historyPicks by mutableStateOf<Set<String>?>(null)
        private set
    var cloudSyncClockMs: () -> Long = { SystemClock.elapsedRealtime() }

    private var historyJob: Job? = null
    private var lastHongguoCloudSyncMs: Long = Long.MIN_VALUE
    private var hongguoCloudSyncJob: Job? = null

    fun resetSearchForModeSwitch() {
        searchJob?.cancel()
        suggestJob?.cancel()
        searchReturnPage = null
        searchReturnFocusKey = null
        search = search.copy(suggest = SuggestResponse(), submission = null, lockedMode = null)
    }

    fun clearSearchLock() {
        searchReturnPage = null
        searchReturnFocusKey = null
        if (search.lockedMode != null) search = search.copy(lockedMode = null)
    }

    fun clearHistoryPicks() {
        historyPicks = null
    }

    fun openGlobalSearch() {
        searchReturnPage = null
        searchReturnFocusKey = null
        if (search.lockedMode != null) {
            searchJob?.cancel()
            suggestJob?.cancel()
            search = search.copy(lockedMode = null, submission = null, suggest = SuggestResponse())
        }
        showPage(Page.SEARCH)
    }

    fun openSearchTab() {
        clearSearchLock()
        showPage(Page.SEARCH)
    }

    fun returnPageOrDefault(): Page = searchReturnPage ?: Page.FEED

    fun cancelBackgroundJobs() {
        hongguoCloudSyncJob?.cancel()
    }

    fun openModeSearch(targetMode: Mode, returnPage: Page) {
        if (!modeSupportsSearch(targetMode)) return
        val resolvedReturn = if (activePage() == Page.SEARCH) (searchReturnPage ?: Page.FEED) else returnPage
        searchJob?.cancel()
        suggestJob?.cancel()
        val restoreKey = if (resolvedReturn == Page.FEED || resolvedReturn == Page.HISTORY) {
            currentCardFocusKey(resolvedReturn)
        } else {
            null
        }
        searchReturnPage = resolvedReturn
        searchReturnFocusKey = restoreKey
        search = SearchUi(lockedMode = targetMode)
        onEnterLockedSearch(resolvedReturn, restoreKey)
        loadSuggest(immediate = true)
    }

    fun exitModeSearch(): Boolean {
        if (activePage() != Page.SEARCH || search.lockedMode == null) return false
        searchJob?.cancel()
        suggestJob?.cancel()
        val dest = searchReturnPage ?: Page.FEED
        val restore = searchReturnFocusKey
        searchReturnPage = null
        searchReturnFocusKey = null
        search = search.copy(lockedMode = null)
        onExitLockedSearch(dest, restore ?: FOCUS_FIRST)
        return true
    }

    fun setSearchText(text: String) {
        if (text == search.text) return
        searchJob?.cancel()
        search = search.copy(text = text, submission = null)
        loadSuggest()
    }

    fun loadSuggest(immediate: Boolean = false) {
        val c = clientProvider() ?: return
        val q = search.text
        val targetMode = search.lockedMode ?: activeMode()
        suggestJob?.cancel()
        suggestJob = scope.launch {
            if (!immediate) delay(250)
            runCatching { c.suggest(q, targetMode) }.onSuccess {
                ensureActive()
                if ((search.lockedMode ?: activeMode()) == targetMode) {
                    search = search.withSuggest(it)
                }
            }
        }
    }

    fun submitSearch(query: String, allSources: Boolean = false) {
        val q = query.trim()
        if (q.isEmpty()) return
        val targetMode = search.lockedMode ?: if (allSources) null else activeMode()
        runSearch(SearchSubmission(q, targetMode))
    }

    fun retrySearch() {
        search.submission?.let { runSearch(SearchSubmission(it.query, it.mode)) }
    }

    private fun runSearch(submission: SearchSubmission) {
        val c = clientProvider() ?: return
        val current = search.submission
        if (current?.load == Load.Loading && current.query == submission.query && current.mode == submission.mode) return
        suggestJob?.cancel()
        searchJob?.cancel()
        search = search.copy(submission = submission)
        searchJob = scope.launch {
            val result = runCatching { c.search(submission.query, submission.mode) }
            ensureActive()
            val load = result.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) })
            val recent = (listOf(submission.query) + search.suggest.recent).distinct().take(20)
            search = search.copy(submission = submission.copy(load = load), suggest = search.suggest.copy(recent = recent))
        }
    }

    fun loadMoreSearch(section: SearchSection, retry: Boolean = false) {
        val c = clientProvider() ?: return
        val sub = search.submission ?: return
        val ready = sub.load.valueOrNull ?: return
        val key = section.sectionKey
        val latest = ready.sections.firstOrNull { it.sectionKey == key } ?: return
        if (latest.nextCursor.isEmpty() || latest.nextCursor != section.nextCursor || key in sub.loadingMoreKeys) return
        if (latest.error.isNotEmpty() && !retry) return
        val owner = searchJob
        search = search.copy(submission = sub.copy(loadingMoreKeys = sub.loadingMoreKeys + key))
        val query = sub.query
        val mode = sub.mode
        val cursor = latest.nextCursor
        scope.launch {
            val result = runCatching { c.search(query, latest.source, cursor) }
            val curSub = search.submission ?: return@launch
            if (owner !== searchJob || curSub.query != query || curSub.mode != mode) return@launch
            val curReady = curSub.load.valueOrNull
            val nextKeys = curSub.loadingMoreKeys - key
            if (curReady == null) {
                search = search.copy(submission = curSub.copy(loadingMoreKeys = nextKeys))
                return@launch
            }
            val sections = result.getOrNull()?.sections.orEmpty()
            val nextSection = sections.firstOrNull { it.sectionKey == key }
                ?: sections.singleOrNull()?.takeIf { it.source == latest.source && (it.error.isNotEmpty() || latest.kind.isEmpty()) }
                ?: latest.copy(items = emptyList(), error = result.exceptionOrNull()?.let { errorOf(it).message } ?: "未收到下一页，请重试", errorCode = "")
            val merged = curReady.mergeSectionPage(key, nextSection)
            search = search.copy(submission = curSub.copy(load = Load.Ready(merged), loadingMoreKeys = nextKeys))
            onAppendSearchQueue(searchQueueFeedKey(query, key), nextSection.items)
        }
    }

    fun loadMoreSearchByFeedKey(feedKey: String) {
        val sub = search.submission ?: return
        val ready = sub.load.valueOrNull ?: return
        val section = ready.sections.firstOrNull { searchQueueFeedKey(sub.query, it.sectionKey) == feedKey } ?: return
        loadMoreSearch(section)
    }

    fun hasMoreSearchForFeedKey(feedKey: String): Boolean {
        val sub = search.submission ?: return false
        val ready = sub.load.valueOrNull ?: return false
        return ready.sections.firstOrNull { searchQueueFeedKey(sub.query, it.sectionKey) == feedKey }?.nextCursor?.isNotEmpty() == true
    }

    fun deleteRecent(query: String) {
        val c = clientProvider() ?: return
        scope.launch {
            runCatching { c.deleteRecent(query) }.onSuccess { loadSuggest() }.onFailure(showError)
        }
    }

    fun refreshHistory(pulled: Boolean = false) {
        val c = clientProvider() ?: return
        historyJob?.cancel()
        val job = scope.launch {
            val local = async { runCatching { c.history(remote = false) } }
            val remote = async { runCatching { c.history() } }
            val localResult = local.await()
            ensureActive()
            localResult.onSuccess {
                historyModes = it.modes
                historyFailed = it.failed
                history = Load.Ready(it.items)
            }.onFailure { history = Load.Failed(errorOf(it)) }
            remote.await().onSuccess {
                ensureActive()
                historyModes = it.modes
                historyFailed = it.failed
                history = Load.Ready(it.items)
            }
        }
        historyJob = job
        historyPulled = pulled
        job.invokeOnCompletion { if (historyJob === job) historyPulled = false }
    }

    fun refreshHongguoHistory() {
        refreshHistory()
        onRefreshHongguoTrackFeed()
    }

    fun syncHongguoCloud(force: Boolean = false) {
        val c = clientProvider() ?: return
        if (hongguoCloudSyncJob?.isActive == true) return
        val now = cloudSyncClockMs()
        if (!force && lastHongguoCloudSyncMs != Long.MIN_VALUE && now - lastHongguoCloudSyncMs < HONGGUO_CLOUD_SYNC_DEBOUNCE_MS) return
        lastHongguoCloudSyncMs = now
        hongguoCloudSyncJob = scope.launch {
            val status = runCatching { c.authStatus() }.getOrNull() ?: return@launch
            if (status.modes[Mode.HONGGUO.id]?.signedIn != true) return@launch
            val synced = runCatching { c.syncHongguo() }.isSuccess
            if (!synced) return@launch
            refreshHongguoHistory()
        }
    }

    fun deleteHongguoReservation(card: MediaCard) {
        if (!card.isHongguoReservation) return
        val c = clientProvider() ?: return
        val online = card.hongguoReservationOnline
        val itemId = card.hongguoSubscribeItemId
        scope.launch {
            runCatching { c.deleteHongguoReservation(itemId = itemId, seriesId = card.id, online = online) }
                .onSuccess {
                    onPruneHongguoTrackFilter("reservations") { it.id == card.id || it.hongguoSubscribeItemId == itemId }
                    showToast(if (online) "已从「已上线」移除「${card.title}」" else "已取消预约「${card.title}」", ToastLevel.INFO)
                }
                .onFailure(showError)
        }
    }

    fun deleteHistory(card: MediaCard) = deleteHistory(listOf(card))

    private fun deleteHistory(cards: List<MediaCard>, done: () -> Unit = {}) {
        val c = clientProvider() ?: return
        scope.launch {
            val deleted = mutableListOf<MediaCard>()
            val failure = cards.firstNotNullOfOrNull { card ->
                runCatching { c.deleteHistory(card.source, card.id) }
                    .onSuccess { deleted += card }
                    .exceptionOrNull()
            }
            val gone = deleted.mapTo(HashSet(), ::historyPickKey)
            history = history.valueOrNull?.let { list -> Load.Ready(list.filterNot { historyPickKey(it) in gone }) } ?: history
            historyPicks = historyPicks?.minus(gone)
            val hongguo = deleted.filter { it.source == Mode.HONGGUO }.mapTo(HashSet()) { it.id }
            if (hongguo.isNotEmpty()) {
                onPruneHongguoTrackFilter("recent") { it.id in hongguo }
            }
            if (failure != null) return@launch showError(failure)
            showToast(
                if (deleted.size == 1) "已删除「${deleted[0].title}」的观看记录" else "已删除 ${deleted.size} 条观看记录",
                ToastLevel.INFO,
            )
            done()
        }
    }

    fun historyPickKey(card: MediaCard) = "${card.source.id}:${card.id}"

    fun startHistoryPicks(first: MediaCard? = null) {
        historyPicks = setOfNotNull(first?.let(::historyPickKey))
    }

    fun endHistoryPicks(afterDelete: Boolean = false) {
        if (historyPicks == null) return
        historyPicks = null
        onEndHistoryPicksFocus(afterDelete)
    }

    fun toggleHistoryPick(card: MediaCard) {
        val picks = historyPicks ?: return
        val key = historyPickKey(card)
        historyPicks = if (key in picks) picks - key else picks + key
    }

    fun toggleAllHistoryPicks() {
        val picks = historyPicks ?: return
        val all = history.valueOrNull.orEmpty().mapTo(LinkedHashSet(), ::historyPickKey)
        historyPicks = if (picks.containsAll(all)) emptySet() else all
    }

    fun deletePickedHistory() {
        val picks = historyPicks ?: return
        val cards = history.valueOrNull.orEmpty().filter { historyPickKey(it) in picks }.distinctBy(::historyPickKey)
        if (cards.isEmpty()) return showToast("请先选择要删除的记录", ToastLevel.INFO)
        deleteHistory(cards) { endHistoryPicks(afterDelete = true) }
    }

    companion object {
        internal const val HONGGUO_CLOUD_SYNC_DEBOUNCE_MS = 45_000L
    }
}
