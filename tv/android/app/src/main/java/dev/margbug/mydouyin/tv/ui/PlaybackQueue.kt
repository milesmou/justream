package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.episodeIndex
import dev.margbug.mydouyin.tv.core.isDynamicPostCard
import dev.margbug.mydouyin.tv.core.isUserCard
import dev.margbug.mydouyin.tv.remote.OpenAction
import dev.margbug.mydouyin.tv.remote.openActionFor

internal sealed interface EndOfPlaybackAction {
    data object None : EndOfPlaybackAction
    data class Episode(val index: Int) : EndOfPlaybackAction
    data class NextCard(val card: MediaCard, val seasonTransition: Boolean) : EndOfPlaybackAction
    data object ShortQueueNext : EndOfPlaybackAction
    data object ShowLastEpisodeToast : EndOfPlaybackAction
}

internal fun PlaySession.nextEpisode(): Episode? {
    if (source == Mode.TVBOX && episodes.firstOrNull()?.issueNumber != null) {
        return episodes.firstOrNull { it.index > currentEpisodeIndex && !it.isVarietyCut }
    }
    val pos = episodes.indexOfFirst { it.index == currentEpisodeIndex }
    return if (pos >= 0) {
        episodes.getOrNull(pos + 1)
    } else {
        episodes.firstOrNull { it.index > currentEpisodeIndex }
    }
}

internal fun PlaySession.playableNextCard(): MediaCard? = nextCard?.takeIf { next ->
    !next.reservationOnly() &&
        !(next.source == source && next.id == id && next.episodeIndex == currentEpisodeIndex)
}

internal fun prefetchKey(r: PlayRequest): String =
    "${r.source.id}|${r.id}|${r.routeId}|${r.episodeIndex}|${r.episodeId}|${r.quality}|${r.audioQuality}|${r.audioTrack}"

internal fun nextPrefetchRequest(
    session: PlaySession?,
    request: PlayRequest?,
    queue: PlaybackQueue?,
    queuedRequest: (MediaCard) -> PlayRequest,
): PlayRequest? {
    if (session != null) {
        if (session.episodes.size > 1) {
            val nextEp = session.nextEpisode()
            if (nextEp != null && request != null) {
                return request.copy(episodeIndex = nextEp.index, episodeId = nextEp.id)
            }
        }
        session.playableNextCard()?.let { return if (it.isLive) null else queuedRequest(it) }
    }
    val next = queue?.cards?.getOrNull(queue.index + 1) ?: return null
    return if (next.isLive) null else queuedRequest(next)
}

internal fun nextPlaybackAfterEnd(
    session: PlaySession,
    isShortFeed: Boolean,
    autoplayNext: Boolean,
): EndOfPlaybackAction {
    val nextEp = session.nextEpisode()
    val playableNextCard = session.playableNextCard()
    if (isShortFeed) {
        if (nextEp != null) return EndOfPlaybackAction.Episode(nextEp.index)
        if (autoplayNext && playableNextCard != null) {
            return EndOfPlaybackAction.NextCard(
                card = playableNextCard,
                seasonTransition = playableNextCard.source == session.source && playableNextCard.id != session.id,
            )
        }
        return if (session.episodes.size > 1) EndOfPlaybackAction.ShowLastEpisodeToast else EndOfPlaybackAction.ShortQueueNext
    }
    if (!autoplayNext && session.routes.none { it.id == "collection" && it.active }) return EndOfPlaybackAction.None
    if (nextEp != null) return EndOfPlaybackAction.Episode(nextEp.index)
    if (playableNextCard != null) {
        return EndOfPlaybackAction.NextCard(
            card = playableNextCard,
            seasonTransition = playableNextCard.source == session.source && playableNextCard.id != session.id,
        )
    }
    return EndOfPlaybackAction.None
}

internal const val HONGGUO_PRELOAD_NUMERATOR = 3L
internal const val HONGGUO_PRELOAD_DENOMINATOR = 5L

/**
 * Returns the next-episode [PlayRequest] once a Hongguo episode reaches 60% of its duration,
 * or null if preloading does not apply or there is no next episode in the current season.
 */
internal fun nextHongguoEpisodeRequest(
    session: PlaySession?,
    request: PlayRequest?,
    positionMs: Long,
    durationMs: Long,
): PlayRequest? {
    if (session == null || request == null) return null
    if (session.source != Mode.HONGGUO || session.isLive) return null
    if (durationMs <= 0L || positionMs < durationMs * HONGGUO_PRELOAD_NUMERATOR / HONGGUO_PRELOAD_DENOMINATOR) return null
    val pos = session.episodes.indexOfFirst { it.index == session.currentEpisodeIndex }
    val nextEp = if (pos >= 0) {
        session.episodes.getOrNull(pos + 1)
    } else {
        session.episodes.firstOrNull { it.index > session.currentEpisodeIndex }
    } ?: return null
    return request.copy(episodeIndex = nextEp.index, episodeId = nextEp.id)
}

/**
 * True when ExoPlayer may seamlessly transition into a pre-queued next episode at EOF
 * without violating sleep timer ("播完本集"), autoplay preference, or outro-skip rules.
 */
internal fun canSeamlessAutoAdvance(
    session: PlaySession?,
    isShortFeed: Boolean,
    autoplayNext: Boolean,
    skipIntroOutro: Boolean,
    sleepTimerState: SleepTimerState,
): Boolean {
    if (session == null || session.isLive) return false
    if (sleepTimerState is SleepTimerState.EndOfEpisode || sleepTimerState.isExpired) return false
    if (!isShortFeed && !autoplayNext) return false
    if (skipIntroOutro && session.skipOutroSec > 0) return false
    return true
}

/**
 * Returns the target episode [PlayRequest] to warm in the background as soon as a Hongguo
 * detail page loads, matching the primary Play/Resume button in [DetailScreen].
 */
internal fun hongguoDetailPreloadRequest(detail: Detail, fallbackCard: MediaCard): PlayRequest? {
    val card = detail.card ?: fallbackCard
    if (card.source != Mode.HONGGUO || card.isLive || card.reservationOnly()) return null
    val routeId = detail.resumeRouteId.ifEmpty { detail.routes.firstOrNull()?.id.orEmpty() }
    val route = detail.routes.firstOrNull { it.id == routeId } ?: detail.routes.firstOrNull() ?: return null
    val episodes = route.episodes
    if (episodes.isEmpty()) return null
    val targetEp = episodes.firstOrNull { it.index == detail.resumeEpisodeIndex } ?: episodes.first()
    return PlayRequest(
        source = card.source,
        id = card.id,
        routeId = route.id,
        episodeIndex = targetEp.index,
        episodeId = targetEp.id,
        extra = card.extra,
    )
}

/** The feed being watched. Its queue grows as more cards load. */
data class PlaybackQueue(val cards: List<MediaCard>, val index: Int, val feedKey: String?) {
    val current: MediaCard get() = cards[index]

    fun step(delta: Int): PlaybackQueue? = (index + delta).takeIf { it in cards.indices }?.let { copy(index = it) }

    fun append(items: List<MediaCard>): PlaybackQueue {
        val action = openActionFor(current)
        val seen = cards.mapTo(HashSet(cards.size)) { "${it.source.id}:${it.id}" }
        val playable = items.filter {
            !it.reservationOnly() && !it.isUserCard && !it.isDynamicPostCard &&
                (action != OpenAction.LONG_PLAYER || openActionFor(it) == action) &&
                seen.add("${it.source.id}:${it.id}")
        }
        return copy(cards = cards + playable)
    }
}

internal const val MAX_PREFETCHED = 2

internal class EpisodeRetry {
    private val delays = longArrayOf(3_000, 10_000, 30_000)
    private var key: String? = null
    private var failures = 0
    private var nextAttempt = 0L

    fun allowed(target: String, now: Long) = key != target || (failures <= delays.size && now >= nextAttempt)

    fun failed(target: String, now: Long) {
        if (target != key) reset()
        key = target
        nextAttempt = now + (delays.getOrNull(failures++) ?: 0L)
    }

    fun reset() {
        key = null
        failures = 0
        nextAttempt = 0L
    }
}
