package dev.margbug.mydouyin.tv.ui

import android.content.ComponentCallbacks2
import android.content.SharedPreferences
import android.content.pm.ActivityInfo
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.ErrorAction
import dev.margbug.mydouyin.tv.core.ErrorDetail
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QrStart
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.SearchSection
import dev.margbug.mydouyin.tv.core.Shelf
import dev.margbug.mydouyin.tv.core.SuggestResponse
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.isUserCard
import dev.margbug.mydouyin.tv.remote.OpenAction
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.openActionFor
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive

/** A value fetched from the core. */
sealed interface Load<out T> {
    data object Loading : Load<Nothing>
    data class Ready<T>(val value: T) : Load<T>
    data class Failed(val error: ErrorDetail) : Load<Nothing>
}

val <T> Load<T>.valueOrNull: T? get() = (this as? Load.Ready)?.value

sealed interface CoreUi {
    data object Starting : CoreUi
    data object Ready : CoreUi
    data class Missing(val reason: String) : CoreUi
    data class Failed(val message: String) : CoreUi
    /** The last start killed the process (#224); [report] is CoreRuntime.previousCrash's. */
    data class Crashed(val report: String) : CoreUi
}

/** Content panes reachable from the rail; a channel's own kind decides how [FEED] renders. */
enum class Page { FEED, SEARCH, HISTORY, SETTINGS }

internal fun errorOf(e: Throwable): ErrorDetail =
    (e as? CoreException)?.detail ?: ErrorDetail(code = "io", message = e.message ?: "网络错误", action = ErrorAction.RETRY)

data class FeedState(
    val load: Load<FeedPage> = Load.Loading,
    val filter: Map<String, String> = emptyMap(),
    val loadingMore: Boolean = false,
    /** Why the last next page did not come; null once another is asked for. */
    val loadMoreError: String? = null,
    val switchingSite: String? = null,
    val loadingShelves: Set<String> = emptySet(),
    val failedShelves: Set<String> = emptySet(),
    /** A first page is being re-fetched behind the one on screen. */
    val refreshing: Boolean = false,
    /** The page a new filter replaces: its filter rows stay up, focus and all, while the next loads (#1162). */
    val previous: FeedPage? = null,
)

// The core puts the effective site first, including after automatic failover.
internal fun FeedState.libraryFilter(key: String? = null, value: String = ""): Map<String, String> {
    if (key == "site") return mapOf("site" to value)
    val site = load.valueOrNull?.filters?.firstOrNull { it.key == "site" }?.options?.firstOrNull()?.value
    val pinned = if (site == null) filter else filter + ("site" to site)
    return if (key == null) pinned else pinned + (key to value)
}

internal fun FeedState.beginShelf(row: Shelf): FeedState? {
    val page = load.valueOrNull ?: return null
    if (!row.hasMore || row.cursor.isEmpty() || row.id in loadingShelves || page.shelves.none { it === row }) return null
    // Keep the retry button mounted while loading so the remote focus stays in the row.
    return copy(loadingShelves = loadingShelves + row.id)
}

// Merge into the latest page so concurrent rows survive. A reload replaces the row objects.
internal fun FeedState.finishShelf(row: Shelf, next: FeedPage?): FeedState {
    val page = load.valueOrNull ?: return this
    if (row.id !in loadingShelves || page.shelves.none { it === row }) return this
    val done = copy(loadingShelves = loadingShelves - row.id)
    if (next == null) return done.copy(failedShelves = failedShelves + row.id)
    val items = dedupCards(row.items, next.items)
    val updated = next.shelves.firstOrNull { it.id == row.id } ?: row.copy(
        items = items,
        hasMore = items.size > row.items.size && next.hasMore && next.nextCursor.isNotEmpty() && next.nextCursor != row.cursor,
        cursor = next.nextCursor,
    )
    return done.copy(
        failedShelves = failedShelves - row.id,
        load = Load.Ready(page.copy(shelves = page.shelves.map { if (it === row) updated else it })),
    )
}

data class CommentsState(
    val sessionKey: String = "",
    val load: Load<CommentPage> = Load.Loading,
    val loadingMore: Boolean = false,
    val loadMoreError: String? = null,
)

/** Second-level replies under one loaded comment; [page] is what the core paged in, null until first fetched. */
data class ReplyThread(
    val expanded: Boolean = false,
    val page: CommentPage? = null,
    val loading: Boolean = false,
    val error: String? = null,
)

/** Reply threads of one comment list, keyed by [replyThreadKey]; a new [sessionKey] starts empty. */
data class ReplyThreads(val sessionKey: String = "", val threads: Map<String, ReplyThread> = emptyMap())

/** Matches the comment list's item key, so a thread stays with its row as later pages append. */
internal fun replyThreadKey(index: Int, comment: Comment) = "${comment.id}:$index"

/** Inline previews are the whole thread only when the core sent every reply along with the comment. */
internal fun needsReplyFetch(comment: Comment) = comment.id.isNotBlank() && comment.replyCount > comment.replies.size

/** Collection history uses the series ID, but comments and actions target the playing video. */
internal fun commentTargetId(session: PlaySession): String {
    val epId = session.episodes.firstOrNull { it.index == session.currentEpisodeIndex }?.id?.trim().orEmpty()
    if (epId.isEmpty()) return session.id
    return when (session.source) {
        Mode.HONGGUO -> if (session.id.isEmpty()) session.id else "${session.id}:$epId"
        Mode.BILI -> if (epId.startsWith("ep") || epId.startsWith("BV", ignoreCase = true)) epId else session.id
        else -> session.id
    }
}

internal fun commentSessionKey(session: PlaySession): String =
    "${session.sessionId}|${session.source.id}|${commentTargetId(session)}"

internal fun mergeCommentPage(base: CommentPage, next: CommentPage): CommentPage {
    val seen = base.items.mapTo(HashSet(base.items.size + next.items.size)) { it.id }
    val fresh = next.items.filter { it.id.isEmpty() || seen.add(it.id) }
    val items = if (fresh.isEmpty()) base.items else base.items + fresh
    val nextCursor = next.nextCursor
    val hasMore = next.hasMore && nextCursor.isNotEmpty() && nextCursor != base.nextCursor
    return CommentPage(items = items, nextCursor = nextCursor, hasMore = hasMore)
}

enum class ShortDrawerTab(val label: String) { EPISODES("选集"), RELATED("相关作品"), COMMENTS("评论") }

data class DetailUi(val card: MediaCard, val load: Load<Detail> = Load.Loading, val routeId: String = "", val group: Int = 0)

/** Computes the initial episode/chapter group so DetailScreen opens on the resumed chapter's range. */
internal fun initialDetailGroup(det: Detail, routeId: String = det.resumeRouteId): Int {
    val resolvedRouteId = routeId.ifEmpty { det.routes.firstOrNull()?.id.orEmpty() }
    val episodes = (det.routes.firstOrNull { it.id == resolvedRouteId } ?: det.routes.firstOrNull())?.episodes.orEmpty()
    if (episodes.isEmpty()) return 0
    val pos = episodes.indexOfFirst { it.index == det.resumeEpisodeIndex }
    val targetIndex = if (pos >= 0) pos else det.resumeEpisodeIndex.coerceAtLeast(0)
    val maxGroup = ((episodes.size - 1) / EPISODES_PER_GROUP).coerceAtLeast(0)
    return (targetIndex / EPISODES_PER_GROUP).coerceIn(0, maxGroup)
}

data class CreatorUi(
    val source: Mode,
    val authorId: String,
    val initialName: String = "",
    val initialAvatar: String = "",
    val initialSubtitle: String = "",
    val followedOverride: Boolean? = null,
    val followBusy: Boolean = false,
) {
    val channel: String get() = "author:$authorId"
}

internal const val PREF_HONGGUO_LIST = "hongguoList"
internal const val PREF_HONGGUO_PROGRESS_HIDDEN = "hongguoProgressHidden"
internal const val PREF_EMBEDDED_SUBTITLE = "embeddedSubtitle"

internal const val PREF_TOUCH_ORIENTATION = "touchOrientation"
internal const val PREF_TV_PLAYER_CLOCK = "tvPlayerClock"
internal const val PREF_DEVICE_UI_MODE = "deviceUiMode"

/** Local presentation mode; [AUTO] keeps the existing device and input based TV detection. */
enum class DeviceUiMode(val id: String, val label: String) {
    AUTO("auto", "自动"),
    TV("tv", "电视"),
    MOBILE("mobile", "移动端");

    fun isTv(detectedTv: Boolean): Boolean = when (this) {
        AUTO -> detectedTv
        TV -> true
        MOBILE -> false
    }

    companion object {
        fun fromId(id: String?): DeviceUiMode = entries.firstOrNull { it.id == id } ?: AUTO
        fun next(current: DeviceUiMode): DeviceUiMode = entries[(current.ordinal + 1) % entries.size]
    }
}

enum class TouchScreenOrientation(val id: String, val label: String) {
    AUTO("auto", "自动"),
    PORTRAIT("portrait", "默认竖屏"),
    LANDSCAPE("landscape", "默认横屏");

    fun baseActivityOrientation(): Int = when (this) {
        AUTO -> ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        PORTRAIT -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT
        LANDSCAPE -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
    }

    companion object {
        fun fromId(id: String?): TouchScreenOrientation = entries.firstOrNull { it.id == id } ?: AUTO
        fun next(cur: TouchScreenOrientation): TouchScreenOrientation = entries[(cur.ordinal + 1) % entries.size]
    }
}

enum class TvPlayerClockMode(val id: String, val label: String) {
    OFF("off", "不显示"),
    WITH_CONTROLS("controls", "随操作显示");

    companion object {
        fun fromId(id: String?): TvPlayerClockMode = entries.firstOrNull { it.id == id } ?: WITH_CONTROLS
        fun next(cur: TvPlayerClockMode): TvPlayerClockMode = entries[(cur.ordinal + 1) % entries.size]
    }
}

internal fun loadTouchOrientation(prefs: SharedPreferences): TouchScreenOrientation =
    TouchScreenOrientation.fromId(prefs.getString(PREF_TOUCH_ORIENTATION, null))

internal fun loadTvPlayerClockMode(prefs: SharedPreferences): TvPlayerClockMode =
    TvPlayerClockMode.fromId(prefs.getString(PREF_TV_PLAYER_CLOCK, null))

internal fun loadDeviceUiMode(prefs: SharedPreferences): DeviceUiMode =
    DeviceUiMode.fromId(prefs.getString(PREF_DEVICE_UI_MODE, null))

internal fun MediaCard.reservationOnly() = extra["reservationOnly"] == JsonPrimitive(true)

/** Where a touch tap on a card goes (iOS `MediaCard.destination` and `player`). */
internal enum class PhoneCardRoute { CREATOR, LIVE_PLAYER, DETAIL, SHORT_FEED, LONG_PLAYER }

internal fun phoneCardRouteFor(card: MediaCard): PhoneCardRoute = when {
    card.isUserCard -> PhoneCardRoute.CREATOR
    card.isLive || card.source == Mode.LIVE -> PhoneCardRoute.LIVE_PLAYER
    card.isCollection -> PhoneCardRoute.DETAIL
    card.source == Mode.HONGGUO -> PhoneCardRoute.SHORT_FEED
    card.source == Mode.BILI ||
        card.source == Mode.RENREN || card.source == Mode.TVBOX -> PhoneCardRoute.LONG_PLAYER
    else -> when (openActionFor(card)) {
        OpenAction.CREATOR -> PhoneCardRoute.CREATOR
        OpenAction.LIVE_PLAYER -> PhoneCardRoute.LIVE_PLAYER
        OpenAction.SHORT_FEED -> PhoneCardRoute.SHORT_FEED
        OpenAction.LONG_PLAYER -> PhoneCardRoute.LONG_PLAYER
        OpenAction.DETAIL -> PhoneCardRoute.DETAIL
    }
}

/** The layer a touch page chain starts from: players and modals return to it. */
internal tailrec fun phoneChainRoot(state: RemoteState): RemoteState = when (state) {
    is RemoteState.Modal -> phoneChainRoot(state.returnTo)
    is RemoteState.LongPlayer -> phoneChainRoot(state.returnTo)
    is RemoteState.ShortFeed -> phoneChainRoot(state.returnTo)
    else -> state
}

/**
 * On a phone a single short video starts over at its end instead of moving on (iOS: shorts loop like
 * the apps they come from); dramas, series with a next card and live rooms keep advancing.
 */
internal fun loopsOnPhone(session: PlaySession): Boolean =
    !session.isLive && session.episodes.size <= 1 && session.source != Mode.HONGGUO && session.playableNextCard() == null

/** Live channels the player can step through with ↑↓, CH± or the channel list. */
data class LiveList(val groups: List<Pair<String, List<MediaCard>>>, val index: Int) {
    val flat: List<MediaCard> = groups.flatMap { it.second }

    /** The channel [delta] away, round past either end as a TV's channels go; null with no other channel. */
    fun step(delta: Int): Int? {
        val n = flat.size
        return if (n < 2) null else ((index + delta) % n + n) % n
    }
}

data class SearchUi(
    val text: String = "",
    val suggest: SuggestResponse = SuggestResponse(),
    val submission: SearchSubmission? = null,
    /** When non-null, search is locked strictly to this single platform (#469). */
    val lockedMode: Mode? = null,
) {
    /** The core answers a typed query without hot words; keep the last ones for [candidates]. */
    fun withSuggest(r: SuggestResponse) = copy(suggest = if (r.hot.isEmpty()) r.copy(hot = suggest.hot) else r)

    /** Words offered next to the keyboard: the source's suggestions, then recent and hot words matching [text]. */
    fun candidates(): List<String> =
        (suggest.suggestions + (suggest.recent + suggest.hot).filter { SearchInitials.matches(text, it) }).distinct()
}

data class SearchSubmission(
    val query: String,
    val mode: Mode?,
    val load: Load<SearchResponse> = Load.Loading,
    val loadingMoreKeys: Set<String> = emptySet(),
)

/** The core's answer for a list's cursor whose pager it no longer keeps. */
internal fun Throwable?.isCursorExpired(): Boolean = (this as? CoreException)?.detail?.code == "cursor_expired"

internal fun dedupCards(base: List<MediaCard>, extra: List<MediaCard>): List<MediaCard> {
    if (extra.isEmpty()) return base
    val seen = base.mapTo(HashSet(base.size + extra.size)) { "${it.source.id}:${it.id}" }
    val fresh = extra.filter { seen.add("${it.source.id}:${it.id}") }
    return if (fresh.isEmpty()) base else base + fresh
}

internal const val BILI_HOME_REFRESH_CAP = 700

/** Puts a freshly fetched B站首页推荐 batch above the cards already loaded in this session. */
internal fun mergeBiliHomeRefresh(previous: FeedPage, fresh: FeedPage, cap: Int = BILI_HOME_REFRESH_CAP): FeedPage {
    val head = dedupCards(emptyList(), fresh.items)
    val merged = dedupCards(head, previous.items).take(cap.coerceAtLeast(0))
    return fresh.copy(items = merged)
}

internal fun SearchSection.mergePage(next: SearchSection): SearchSection =
    copy(
        items = dedupCards(items, next.items),
        nextCursor = if (next.error.isNotEmpty() && next.nextCursor.isEmpty()) nextCursor else next.nextCursor,
        error = next.error,
        errorCode = next.errorCode,
    )

internal fun SearchResponse.mergeSectionPage(sectionKey: String, next: SearchSection): SearchResponse =
    copy(
        sections = sections.map { sec ->
            if (sec.sectionKey == sectionKey) sec.mergePage(next) else sec
        },
    )

internal fun searchQueueFeedKey(query: String, sectionKey: String): String = "search:$sectionKey|$query"

data class LoginUi(val mode: Mode, val start: Load<QrStart> = Load.Loading, val message: String = "", val retry: Boolean = false)

/** Shared QR / device-code login presentation state consumed by both TV and touch login modals. */
internal data class QrLoginPresentation(
    val qrCodeContent: String,
    val userCode: String,
    val verificationUrl: String,
    val hintText: String,
    val statusMessage: String,
    val showRefresh: Boolean,
    val isError: Boolean,
)

internal fun qrLoginPresentation(login: LoginUi): QrLoginPresentation {
    val ready = (login.start as? Load.Ready)?.value
    val code = ready?.let { it.qrUrl.ifEmpty { it.verificationUrl } }.orEmpty()
    return QrLoginPresentation(
        qrCodeContent = if (login.retry) "" else code,
        userCode = ready?.userCode.orEmpty(),
        verificationUrl = ready?.verificationUrl.orEmpty(),
        hintText = ready?.hint?.ifEmpty { "打开对应 App 扫一扫" } ?: "打开对应 App 扫一扫",
        statusMessage = login.message.ifEmpty { if (code.isEmpty()) "正在获取二维码…" else "等待扫码…" },
        showRefresh = login.retry || login.start is Load.Failed,
        isError = login.retry || login.start is Load.Failed,
    )
}

internal fun collectKey(card: MediaCard): String = "${card.source.id}:${card.id}"

internal fun collectToastFor(source: Mode, collected: Boolean, title: String): String {
    val verb = when (source) {
        Mode.HONGGUO, Mode.RENREN, Mode.TVBOX -> if (collected) "已加入追剧" else "已取消追剧"
        else -> if (collected) "已加入收藏" else "已移出收藏"
    }
    return if (title.isBlank()) verb else "$verb「$title」"
}

internal fun actionToast(action: InteractAction, a: PlayActions): String = when (action) {
    InteractAction.LIKE -> if (a.liked) "已点赞" else "已取消点赞"
    InteractAction.COLLECT -> if (a.collected) "已收藏" else "已取消收藏"
    InteractAction.FOLLOW -> if (a.followed) "已关注" else "已取消关注"
    InteractAction.COIN -> "已投币"
    InteractAction.TRIPLE -> "三连成功"
}

data class ToastUi(val message: String, val level: ToastLevel, val id: Long)

/** 3 s, longer for a message with steps to follow (#221's WebView guide), up to 10 s. */
internal fun toastDurationMs(message: String): Long = (message.length * 100L).coerceIn(3_000L, 10_000L)

/** Error code of MyTV calls made before any subscription is added (HTTP 409). */
const val NEED_SOURCE = "need_source"

internal const val BUILTIN_CINEFLOW_URL = "builtin://cineflow"
internal const val BUILTIN_CINEFLOW_NAME = "CineFlow 内置源"

/** [AppViewModel.restoreFocusKey] value asking the page's first card to take focus once it exists. */
const val FOCUS_FIRST = "\u0000first"

internal fun startupMode(
    defaultMode: Mode,
    modes: List<ModeInfo>,
    hiddenModes: Set<Mode> = emptySet(),
): Mode {
    val supported = modes.map { it.id }
    val available = supported.filter { it !in hiddenModes }.ifEmpty { supported }
    return defaultMode.takeIf { it in available }
        ?: available.firstOrNull()
        ?: Mode.HONGGUO
}

/** Builds a D-pad channel switcher list, grouping Mode.LIVE rooms by their subscription group when >1 group exists. */
internal fun liveListFor(card: MediaCard, list: List<MediaCard>): LiveList {
    val lives = list.filter { it.isLive || it.source == Mode.LIVE }
        .let { if (it.any { c -> c.source == card.source && c.id == card.id }) it else listOf(card) + it }
        .distinctBy { "${it.source.id}:${it.id}" }
    val groupNames = lives.map { it.extra["group"]?.jsonPrimitive?.contentOrNull.orEmpty() }
    val distinctNonEmpty = groupNames.filter { it.isNotEmpty() }.distinct()
    val groups = if (distinctNonEmpty.size > 1) {
        val grouped = LinkedHashMap<String, MutableList<MediaCard>>()
        lives.forEachIndexed { i, c ->
            val g = groupNames[i].ifEmpty { "其他" }
            grouped.getOrPut(g) { mutableListOf() }.add(c)
        }
        grouped.entries.map { it.key to it.value.toList() }
    } else {
        listOf("" to lives)
    }
    val flatIndex = groups.flatMap { it.second }.indexOfFirst { it.source == card.source && it.id == card.id }.coerceAtLeast(0)
    return LiveList(groups, flatIndex)
}

internal const val MAX_LIVE_AUTO_DOWNGRADES = 4
internal const val MAX_UNDECODABLE_SKIPS = 3

/** Picks the next lower quality tier from a finest-first live quality list, or null at the lowest tier. */
internal fun nextLowerLiveQuality(qualities: List<QualityOption>): QualityOption? {
    if (qualities.size < 2) return null
    val activeIdx = qualities.indexOfFirst { it.active }
    return if (activeIdx >= 0) qualities.getOrNull(activeIdx + 1) else qualities.getOrNull(1)
}

private val qualityLines = Regex("""(?<!\d)(\d{3,4})(?!\d)""")

/** The lines a quality label names ("高清 1080P", "720p60", "normal_540_0", "4K 超清"), or null. */
private fun qualityLinesOf(label: String): Int? {
    qualityLines.find(label)?.let { return it.groupValues[1].toInt() }
    val upper = label.uppercase()
    return when {
        "8K" in upper -> 4320
        "4K" in upper -> 2160
        "2K" in upper -> 1440
        else -> null
    }
}

/**
 * The finest of an on-demand title's [qualities] with fewer lines than the active one, or null when
 * none is known to be lower. VOD lists come in each source's own order.
 * An active label naming no lines takes [playingLines], the decoded stream's (#930).
 */
internal fun lowerResolutionQuality(qualities: List<QualityOption>, playingLines: Int? = null): QualityOption? {
    val active = qualities.firstOrNull { it.active }?.let { qualityLinesOf(it.label) ?: playingLines } ?: return null
    return qualities
        .mapNotNull { q -> qualityLinesOf(q.label)?.takeIf { it < active }?.let { q to it } }
        .maxByOrNull { it.second }?.first
}

internal enum class ImageTrimAction { NONE, HALF, CLEAR }

internal data class MemoryTrimPlan(
    val imageCache: ImageTrimAction,
    val clearPrefetched: Boolean,
    val evictInactiveModes: Boolean,
    val evictInactiveChannels: Boolean,
)

/**
 * Maps Android `ComponentCallbacks2` levels to concrete cache drops. Note that foreground pressure
 * constants (`TRIM_MEMORY_RUNNING_LOW = 10`, `TRIM_MEMORY_RUNNING_CRITICAL = 15`) sit numerically
 * below `TRIM_MEMORY_UI_HIDDEN = 20`, so a plain `>= UI_HIDDEN` check misses foreground OOM pressure.
 */
@Suppress("DEPRECATION")
internal fun planMemoryTrim(level: Int): MemoryTrimPlan = when {
    level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_CRITICAL -> MemoryTrimPlan(
        imageCache = ImageTrimAction.CLEAR,
        clearPrefetched = true,
        evictInactiveModes = true,
        evictInactiveChannels = true,
    )
    level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW -> MemoryTrimPlan(
        imageCache = ImageTrimAction.HALF,
        clearPrefetched = true,
        evictInactiveModes = true,
        evictInactiveChannels = false,
    )
    else -> MemoryTrimPlan(
        imageCache = ImageTrimAction.NONE,
        clearPrefetched = false,
        evictInactiveModes = false,
        evictInactiveChannels = false,
    )
}

internal fun feedKeysToEvict(
    keys: Set<String>,
    activeMode: Mode,
    activeFeedKey: String?,
    playingFeedKey: String?,
    evictInactiveChannels: Boolean,
): List<String> {
    val activePrefix = "${activeMode.id}/"
    return keys.filter { key ->
        if (key == activeFeedKey || key == playingFeedKey) {
            false
        } else if (evictInactiveChannels) {
            true
        } else {
            !key.startsWith(activePrefix)
        }
    }
}

/** Channels that support platform search. */
internal fun modeSupportsSearch(mode: Mode): Boolean = mode in Mode.entries

internal fun modeSearchButtonLabel(info: ModeInfo): String = "搜索${info.label}"

/** Modes with a direct QR / device-code login flow on TV; others use phone cookie import or companion sync. */
internal fun modeSupportsQrLogin(mode: Mode): Boolean {
    if (mode == Mode.TVBOX || mode == Mode.LIVE) {
        return false
    }
    return mode in Mode.entries
}
