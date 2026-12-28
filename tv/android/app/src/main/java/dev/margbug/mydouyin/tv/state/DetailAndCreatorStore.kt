package dev.margbug.mydouyin.tv.state

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.authorAvatarUrl
import dev.margbug.mydouyin.tv.core.creatorAuthorId
import dev.margbug.mydouyin.tv.core.isUserCard
import dev.margbug.mydouyin.tv.player.watchedEpisodeIds
import dev.margbug.mydouyin.tv.player.withWatched
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.CreatorUi
import dev.margbug.mydouyin.tv.ui.DetailUi
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.actionToast
import dev.margbug.mydouyin.tv.ui.errorOf
import dev.margbug.mydouyin.tv.ui.initialDetailGroup
import dev.margbug.mydouyin.tv.ui.phone.PhoneNavStack
import dev.margbug.mydouyin.tv.ui.phone.PhoneRoute
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.jsonPrimitive

/** Owns the active detail sheet and creator page state, route/episode selection, and follow/collect actions. */
internal class DetailAndCreatorStore(
    private val scope: CoroutineScope,
    private val clientProvider: () -> CoreClient?,
    private val browse: BrowseStore,
    private val touchRoutingProvider: () -> Boolean,
    private val phoneNav: PhoneNavStack,
    private val onBeginPhoneRoute: () -> Unit,
    private val dispatchIntent: (UiIntent) -> Unit,
    private val onPrefetchHongguoDetail: (Detail, MediaCard) -> Unit,
    private val onPlay: (PlayRequest, live: Boolean, startAtSec: Int?, origin: MediaCard) -> Unit,
    private val showToast: (String, ToastLevel) -> Unit,
    private val showError: (Throwable) -> Unit,
) {
    var detail by mutableStateOf<DetailUi?>(null)
        private set
    var creator by mutableStateOf<CreatorUi?>(null)
        private set

    fun restoreDetail(ui: DetailUi) {
        detail = ui
        dispatchIntent(UiIntent.OpenDetail)
        if (ui.load !is Load.Ready) fetchDetail(ui.card)
    }

    fun restoreCreator(ui: CreatorUi) {
        creator = ui
        dispatchIntent(UiIntent.OpenCreator)
        browse.ensureFeed(ui.source, ui.channel)
    }

    fun openDetail(card: MediaCard) {
        if (card.source !in Mode.available) return
        onBeginPhoneRoute()
        val ui = DetailUi(card)
        detail = ui
        if (touchRoutingProvider()) phoneNav.push(PhoneRoute.Detail(ui))
        dispatchIntent(UiIntent.OpenDetail)
        fetchDetail(card)
    }

    fun fetchDetail(card: MediaCard, closing: PlaySession? = null) {
        val c = clientProvider() ?: return
        scope.launch {
            val r = runCatching { c.detail(card) }
            val d = detail ?: return@launch
            if (d.card != card) return@launch
            detail = r.fold(
                { det ->
                    val routeId = det.resumeRouteId.ifEmpty { det.routes.firstOrNull()?.id.orEmpty() }
                    d.copy(load = Load.Ready(det), routeId = routeId, group = initialDetailGroup(det, routeId))
                },
                { d.copy(load = Load.Failed(errorOf(it))) },
            )
            r.onSuccess { det ->
                closing?.let(::syncDetailWatched)
                onPrefetchHongguoDetail(det, card)
            }
        }
    }

    fun syncDetailWatched(s: PlaySession) {
        val d = detail ?: return
        val det = d.load.valueOrNull ?: return
        val card = det.card ?: d.card
        if (card.source != s.source || card.id != s.id) return
        val ids = s.watchedEpisodeIds
        if (ids.isEmpty()) return
        detail = d.copy(load = Load.Ready(det.copy(routes = det.routes.map { it.copy(episodes = it.episodes.withWatched(ids)) })))
    }

    fun syncDetailForSeriesSwitch(previous: PlaySession?, next: MediaCard) {
        val currentDetail = detail ?: return
        val detailCard = currentDetail.load.valueOrNull?.card ?: currentDetail.card
        val matchesPrevious = previous != null && detailCard.source == previous.source && detailCard.id == previous.id
        if (matchesPrevious && (detailCard.source != next.source || detailCard.id != next.id)) {
            detail = DetailUi(next)
            fetchDetail(next)
        }
    }

    fun syncDetailActionsIfMatches(source: Mode, id: String, collected: Boolean, followed: Boolean) {
        val d = detail ?: return
        val det = d.load.valueOrNull ?: return
        val detCard = det.card ?: d.card
        if (detCard.source == source && detCard.id == id) {
            detail = d.copy(load = Load.Ready(det.copy(collected = collected, followed = followed)))
        }
    }

    fun selectRoute(routeId: String) {
        detail = detail?.copy(routeId = routeId, group = 0)
    }

    fun selectEpisodeGroup(group: Int) {
        detail = detail?.copy(group = group)
    }

    fun playFromDetail(episodeIndex: Int, resume: Boolean, routeId: String = detail?.routeId.orEmpty()) {
        val d = detail ?: return
        val det = d.load.valueOrNull ?: return
        val route = det.routes.firstOrNull { it.id == routeId } ?: det.routes.firstOrNull()
        val ep = route?.episodes?.firstOrNull { it.index == episodeIndex }
        val card = det.card ?: d.card
        if (card.source !in Mode.available) return
        val req = PlayRequest(
            card.source,
            card.id,
            routeId = route?.id.orEmpty(),
            episodeIndex = episodeIndex,
            episodeId = ep?.id.orEmpty(),
            extra = card.extra,
        )
        val start = when {
            !resume -> 0
            card.source == Mode.HONGGUO -> null
            else -> det.resumePositionSec
        }
        onPlay(req, card.isLive, start, card)
    }

    fun toggleDetailAction(action: InteractAction) {
        val d = detail ?: return
        val det = d.load.valueOrNull ?: return
        val card = det.card ?: d.card
        val target = when (action) {
            InteractAction.COLLECT -> !det.collected
            InteractAction.FOLLOW -> !det.followed
            else -> true
        }
        val c = clientProvider() ?: return
        scope.launch {
            runCatching { c.interact(InteractRequest(card.source, card.id, action, target, card.authorId)) }
                .onSuccess { a ->
                    detail = detail?.copy(load = Load.Ready(det.copy(collected = a.collected, followed = a.followed)))
                    showToast(actionToast(action, a), ToastLevel.INFO)
                }
                .onFailure(showError)
        }
    }

    fun openCreator(
        source: Mode,
        authorId: String,
        name: String = "",
        avatar: String = "",
        subtitle: String = "",
        followed: Boolean? = null,
    ) {
        val id = authorId.trim()
        if (id.isEmpty()) {
            showToast("暂无法打开该作者主页", ToastLevel.INFO)
            return
        }
        val ui = CreatorUi(
            source = source,
            authorId = id,
            initialName = name,
            initialAvatar = avatar,
            initialSubtitle = subtitle,
            followedOverride = followed,
        )
        onBeginPhoneRoute()
        creator = ui
        if (touchRoutingProvider()) phoneNav.push(PhoneRoute.Creator(ui))
        dispatchIntent(UiIntent.OpenCreator)
        browse.ensureFeed(source, ui.channel)
    }

    fun openCreator(card: MediaCard) {
        openCreator(
            source = card.source,
            authorId = card.creatorAuthorId,
            name = if (card.isUserCard) card.title.ifEmpty { card.author } else card.author.ifEmpty { card.title },
            avatar = card.authorAvatarUrl,
            subtitle = if (card.isUserCard) card.subtitle else "",
            followed = card.extra["followed"]?.jsonPrimitive?.booleanOrNull,
        )
    }

    fun reloadCreator() {
        val ui = creator ?: return
        browse.loadFeed(ui.source, ui.channel, emptyMap())
    }

    fun toggleCreatorFollow() {
        val ui = creator ?: return
        if (ui.followBusy) return
        val c = clientProvider() ?: return
        val key = browse.feedKey(ui.source, ui.channel)
        val heroFollowed = browse.feeds[key]?.load?.valueOrNull?.hero?.extra?.get("followed")?.jsonPrimitive?.booleanOrNull
        val currentlyFollowed = ui.followedOverride ?: heroFollowed ?: false
        val target = !currentlyFollowed
        creator = ui.copy(followBusy = true)
        scope.launch {
            runCatching { c.interact(InteractRequest(ui.source, "user:${ui.authorId}", InteractAction.FOLLOW, target, ui.authorId)) }
                .onSuccess { a ->
                    if (creator?.authorId == ui.authorId && creator?.source == ui.source) {
                        creator = creator?.copy(followedOverride = a.followed, followBusy = false)
                    }
                    browse.updateFeedHeroFollowed(key, a.followed)
                    showToast(actionToast(InteractAction.FOLLOW, a), ToastLevel.INFO)
                }
                .onFailure { e ->
                    if (creator?.authorId == ui.authorId && creator?.source == ui.source) {
                        creator = creator?.copy(followBusy = false)
                    }
                    showError(e)
                }
        }
    }
}
