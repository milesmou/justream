package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.commentTargetId
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/** Hongguo splits a drama's comments into the whole series (剧评) and the playing episode (第X集). */
internal enum class CommentScope { SERIES, EPISODE }

/** What a read-only comments surface loads. */
internal data class CommentTarget(
    val mode: Mode,
    val itemId: String,
    val episodeId: String = "",
    val episodeNumber: Int = 0,
    val seedCount: Long = 0,
) {
    val hasEpisodeTab: Boolean get() = mode == Mode.HONGGUO && episodeId.isNotBlank()

    fun idFor(scope: CommentScope): String =
        if (scope == CommentScope.EPISODE && hasEpisodeTab) "$itemId:$episodeId" else itemId
}

/** The comment target of the playing session; Hongguo opens on the episode. */
internal fun commentTargetFor(session: PlaySession): CommentTarget {
    if (session.source == Mode.HONGGUO) {
        val ep = session.episodes.firstOrNull { it.index == session.currentEpisodeIndex }
        return CommentTarget(
            mode = session.source,
            itemId = session.id,
            episodeId = ep?.id?.trim().orEmpty(),
            episodeNumber = session.currentEpisodeIndex + 1,
            seedCount = session.actions.commentCount,
        )
    }
    return CommentTarget(session.source, commentTargetId(session), seedCount = session.actions.commentCount)
}

/** One tab's loaded read-only comments page. */
internal data class CommentThread(
    val items: List<Comment> = emptyList(),
    val total: Long = 0,
    val nextCursor: String = "",
    val hasMore: Boolean = false,
    val loading: Boolean = false,
    val loadedOnce: Boolean = false,
    val error: String? = null,
)

/** 按热度 orders by likes, 按时间 keeps the site's order; pinned comments always lead. */
internal fun orderComments(items: List<Comment>, byTime: Boolean): List<Comment> {
    val (pinned, normal) = items.partition { it.pinned }
    return pinned + if (byTime) normal else normal.sortedByDescending { it.likeCount }
}

/** Lightweight read-only controller for phone hot comments (sheet & inline player tab). */
internal class CommentsController(
    private val core: CoreClient,
    private val scope: CoroutineScope,
    val target: CommentTarget,
    initialScope: CommentScope = if (target.hasEpisodeTab) CommentScope.EPISODE else CommentScope.SERIES,
    @Suppress("UNUSED_PARAMETER") private val onMessage: (String) -> Unit = {},
) {
    var activeScope by mutableStateOf(if (target.hasEpisodeTab) initialScope else CommentScope.SERIES)
        private set
    var threads by mutableStateOf(mapOf(CommentScope.SERIES to CommentThread(), CommentScope.EPISODE to CommentThread()))
        private set
    var sortByTime by mutableStateOf(false)
        private set

    private val jobs = mutableMapOf<CommentScope, Job>()

    val thread: CommentThread get() = threads.getValue(activeScope)
    val displayed: List<Comment> get() = orderComments(thread.items, sortByTime)

    fun countFor(tab: CommentScope): Long {
        val t = threads.getValue(tab)
        val loaded = maxOf(t.total, t.items.size.toLong())
        return if (loaded > 0) loaded else if (tab == CommentScope.SERIES && !target.hasEpisodeTab) target.seedCount else 0L
    }

    private fun update(tab: CommentScope, transform: (CommentThread) -> CommentThread) {
        threads = threads + (tab to transform(threads.getValue(tab)))
    }

    fun ensureLoaded() {
        val t = thread
        if (!t.loadedOnce && !t.loading) load(activeScope, reset = true)
    }

    fun selectScope(tab: CommentScope) {
        if (!target.hasEpisodeTab || tab == activeScope) return
        activeScope = tab
        ensureLoaded()
    }

    fun toggleSort() {
        sortByTime = !sortByTime
    }

    fun reload() = load(activeScope, reset = true)

    fun loadMore() {
        val t = thread
        if (t.loading || !t.hasMore || t.nextCursor.isEmpty()) return
        load(activeScope, reset = false)
    }

    private fun load(tab: CommentScope, reset: Boolean) {
        jobs[tab]?.cancel()
        val cursor = if (reset) "" else threads.getValue(tab).nextCursor
        update(tab) { it.copy(loading = true, error = null) }
        jobs[tab] = scope.launch {
            try {
                val page = core.comments(target.mode, target.idFor(tab), cursor)
                update(tab) { cur ->
                    val merged = if (reset) page.items else {
                        val seen = cur.items.mapTo(HashSet(cur.items.size)) { it.id }
                        cur.items + page.items.filter { it.id.isEmpty() || seen.add(it.id) }
                    }
                    cur.copy(
                        items = merged,
                        total = maxOf(page.total, cur.total, merged.size.toLong()),
                        nextCursor = page.nextCursor,
                        hasMore = page.hasMore && page.nextCursor.isNotEmpty(),
                        loading = false,
                        loadedOnce = true,
                        error = null,
                    )
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                update(tab) { it.copy(loading = false, loadedOnce = true, error = e.message ?: "评论加载失败") }
            }
        }
    }
}
