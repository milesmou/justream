package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.ErrorAction
import dev.margbug.mydouyin.tv.core.ErrorDetail
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.phone.CAST_AUTHOR_PREFIX
import dev.margbug.mydouyin.tv.ui.theme.Glyph
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import dev.margbug.mydouyin.tv.ui.theme.TvDims
import java.util.Locale
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonPrimitive

/** What stands under an author's works, and the button beside it, if any. */
internal data class WorksFooter(val text: String, val action: String? = null, val reloads: Boolean = false)

/**
 * How far an author's works have loaded (#1459), so the list never just stops when a page fails or ends short.
 */
internal fun worksFooter(source: Mode, state: FeedState, signedIn: Boolean): WorksFooter {
    val page = state.load.valueOrNull ?: return WorksFooter("")
    val shown = page.items.size
    val total = page.hero?.extra?.get("works")?.jsonPrimitive?.intOrNull?.takeIf { it >= shown }
    val progress = if (total != null) "已加载 $shown/$total" else "已加载 $shown 个"
    return when {
        state.loadingMore -> WorksFooter("正在加载更多作品…（$progress）")
        page.hasMore && state.loadMoreError != null -> WorksFooter("加载失败：${state.loadMoreError}（$progress）", "点击重试")
        page.hasMore -> WorksFooter(progress, "加载更多作品")
        total != null && total > shown -> WorksFooter(
            "已加载 $shown 个，作者共 $total 个作品，暂未返回更多" + if (signedIn) "" else "，可登录后再试",
            "重新加载", reloads = true,
        )
        else -> WorksFooter("没有更多作品了")
    }
}

private fun creatorUsesNameSearch(ui: CreatorUi): Boolean =
    ui.source != Mode.BILI || ui.authorId.startsWith(CAST_AUTHOR_PREFIX)

/** Unified creator profile header and paginated works grid for TV, tablet, and phone. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun CreatorScreen(vm: AppViewModel, blocked: Boolean) {
    val ui = vm.creator ?: return
    val isTv = LocalIsTv.current
    val compactPhone = !isTv && LocalTouchLayout.current == TouchLayout.Phone
    val key = vm.feedKey(ui.source, ui.channel)
    val nameSearch = creatorUsesNameSearch(ui)
    val state = vm.feeds[key] ?: FeedState(Load.Loading)

    var searchAttempt by remember(key) { mutableIntStateOf(0) }
    val searchLoad by produceState<Load<List<MediaCard>>>(Load.Loading, nameSearch, ui.source, ui.initialName, searchAttempt) {
        if (!nameSearch) return@produceState
        value = Load.Loading
        val client = vm.client
        val query = ui.initialName.trim()
        value = when {
            query.isEmpty() -> Load.Ready(emptyList())
            client == null -> Load.Failed(ErrorDetail(code = "io", message = "核心尚未就绪", action = ErrorAction.RETRY))
            else -> runCatching { client.search(query, ui.source) }.fold(
                { r -> Load.Ready((r.sections.firstOrNull { it.source == ui.source } ?: r.sections.firstOrNull())?.items.orEmpty()) },
                { e ->
                    if (e is CancellationException) throw e
                    Load.Failed(ErrorDetail(code = "io", message = e.message ?: "搜索失败", action = ErrorAction.RETRY))
                },
            )
        }
    }

    val page = if (nameSearch) null else state.load.valueOrNull
    val hero = page?.hero
    val liveCard = page?.shelves?.firstOrNull { it.id == "live" }?.items?.firstOrNull()
    val items = if (nameSearch) searchLoad.valueOrNull.orEmpty() else page?.items.orEmpty()
    val effectiveLoad: Load<*> = if (nameSearch) searchLoad else state.load
    val firstFocus = remember(key) { FocusRequester() }

    val name = hero?.title?.ifEmpty { null } ?: ui.initialName.ifEmpty { "创作者" }
    val avatarUrl = hero?.let { LocalCoverUrl.current(it) }?.ifEmpty { null }
        ?: ui.initialAvatar.takeIf { it.isNotEmpty() }?.let { vm.client?.imageUrl(it, ui.source) ?: it }.orEmpty()
    val handle = hero?.extra?.get("handle")?.jsonPrimitive?.contentOrNull.orEmpty()
    val place = hero?.extra?.get("place")?.jsonPrimitive?.contentOrNull.orEmpty()
    val signature = hero?.extra?.get("signature")?.jsonPrimitive?.contentOrNull.orEmpty()
    val followers = hero?.extra?.get("followers")?.jsonPrimitive?.intOrNull ?: 0
    val liked = hero?.extra?.get("liked")?.jsonPrimitive?.intOrNull ?: 0
    val works = hero?.extra?.get("works")?.jsonPrimitive?.intOrNull ?: 0
    val canFollow = !nameSearch && hero?.extra?.get("canFollow")?.jsonPrimitive?.booleanOrNull == true
    val followed = ui.followedOverride ?: hero?.extra?.get("followed")?.jsonPrimitive?.booleanOrNull ?: false

    val statLine = formatCreatorStats(followers, liked, works).ifEmpty { ui.initialSubtitle }
    val identityLine = listOfNotNull(
        handle.takeIf { it.isNotEmpty() }?.let { "账号 $it" },
        place.takeIf { it.isNotEmpty() }?.let { "IP属地：$it" },
    ).joinToString("  ·  ")

    val aspect = if (ui.source.vertical) Aspect.VERTICAL else Aspect.LANDSCAPE
    val retry: () -> Unit = if (nameSearch) ({ searchAttempt += 1 }) else vm::reloadCreator

    Box(
        Modifier.fillMaxSize().background(TvColors.ground)
            .focusProperties { onEnter = { if (blocked) cancelFocusChange() } }
            .focusGroup(),
    ) {
        BoxWithConstraints(
            when {
                isTv -> Modifier.fillMaxSize().padding(horizontal = TvDims.overscanH, vertical = TvDims.overscanV)
                compactPhone -> Modifier.fillMaxSize().safeDrawingPadding().padding(horizontal = 12.dp)
                else -> Modifier.fillMaxSize().safeDrawingPadding().padding(horizontal = 16.dp)
            },
        ) {
            val columns = when {
                isTv -> if (aspect == Aspect.LANDSCAPE) 4 else 6
                compactPhone -> if (aspect == Aspect.LANDSCAPE) 2 else 3
                else -> tabletColumns(maxWidth - 12.dp, cardWidth(aspect), 14.dp).coerceAtLeast(3)
            }
            val grid = rememberLazyGridState()
            if (!nameSearch && page != null && page.hasMore && items.size < 6) {
                LaunchedEffect(key, page.nextCursor) { vm.loadMore(ui.source, ui.channel) }
            }
            if (!isTv && !nameSearch && page != null && page.hasMore) {
                LaunchedEffect(grid, key, page.nextCursor, columns, items.size) {
                    snapshotFlow {
                        val lastItemIndex = grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index
                        val cardIndex = lastItemIndex?.let { it - 1 } // header span item
                        nearGridEnd(cardIndex, items.size, columns)
                    }.collect { nearEnd ->
                        if (nearEnd) vm.loadMore(ui.source, ui.channel)
                    }
                }
            }
            CompositionLocalProvider(LocalBringIntoViewSpec provides PivotSpec(0.38f)) {
                LazyVerticalGrid(
                    columns = GridCells.Fixed(columns),
                    state = grid,
                    modifier = Modifier.fillMaxSize().focusRestorer(),
                    contentPadding = PaddingValues(top = if (isTv) 12.dp else 8.dp, bottom = if (isTv) 120.dp else 28.dp),
                    horizontalArrangement = Arrangement.spacedBy(if (isTv) 16.dp else 10.dp),
                    verticalArrangement = Arrangement.spacedBy(if (compactPhone) 12.dp else 16.dp),
                ) {
                    item(key = "creator-header", span = { GridItemSpan(maxLineSpan) }) {
                        CreatorHeader(
                            isTv = isTv,
                            compactPhone = compactPhone,
                            name = name,
                            avatarUrl = avatarUrl,
                            identityLine = identityLine,
                            statLine = statLine,
                            signature = signature,
                            canFollow = canFollow,
                            followed = followed,
                            followBusy = ui.followBusy,
                            liveCard = liveCard,
                            worksCount = items.size,
                            totalWorks = works,
                            hasMore = page?.hasMore == true,
                            firstFocus = if (items.isEmpty()) firstFocus else null,
                            onBack = { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) },
                            onToggleFollow = vm::toggleCreatorFollow,
                            onOpenLive = { card -> vm.openCard(card, listOf(card)) },
                        )
                    }
                    when (effectiveLoad) {
                        Load.Loading -> item(key = "creator-loading", span = { GridItemSpan(maxLineSpan) }) {
                            StatusMessage("正在加载创作者作品…")
                        }
                        is Load.Failed -> item(key = "creator-error", span = { GridItemSpan(maxLineSpan) }) {
                            ErrorPane(vm, effectiveLoad.error, autoFocus = isTv, retry = retry)
                        }
                        is Load.Ready -> {
                            if (items.isEmpty()) {
                                item(key = "creator-empty", span = { GridItemSpan(maxLineSpan) }) {
                                    StatusMessage("该用户暂无可播放的视频作品")
                                }
                            } else {
                                val feedKeyOrNull = if (nameSearch) null else key
                                itemsIndexed(items, key = { i, c -> "${c.source.id}:${c.id}:$i" }) { i, card ->
                                    val focusKey = "$key/creator/${card.id}/$i"
                                    MediaCardView(
                                        card = card,
                                        aspect = aspect,
                                        width = null,
                                        modifier = if (isTv && i == 0) Modifier.focusRequester(firstFocus) else Modifier,
                                        onClick = { vm.openCard(card, items, feedKeyOrNull) },
                                        onLongClick = { vm.openCardMenu(card, focusKey, items, feedKeyOrNull) },
                                        onFocused = {
                                            vm.onCardFocused(card, focusKey, items, feedKeyOrNull)
                                            if (isTv && !nameSearch && nearGridEnd(i, items.size, columns)) vm.loadMore(ui.source, ui.channel)
                                        },
                                        restoreFocus = vm.restoreFocusKey == focusKey,
                                        onRestored = { vm.restoreFocusKey = null },
                                    )
                                }
                                if (!nameSearch) {
                                    item(key = "creator-more", span = { GridItemSpan(maxLineSpan) }) {
                                        val footer = worksFooter(ui.source, state, vm.isSignedIn(ui.source))
                                        Column(
                                            Modifier.fillMaxWidth().padding(vertical = 12.dp),
                                            horizontalAlignment = Alignment.CenterHorizontally,
                                            verticalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            Text(footer.text, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                                            footer.action?.let {
                                                PillButton(it, { if (footer.reloads) vm.reloadCreator() else vm.loadMore(ui.source, ui.channel) })
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    if (isTv) LaunchedEffect(key, items.isNotEmpty(), blocked) {
        if (!blocked && vm.restoreFocusKey == null) {
            withFrameNanos { }
            runCatching { firstFocus.requestFocus() }
        }
    }
}

@Composable
private fun CreatorHeader(
    isTv: Boolean,
    compactPhone: Boolean,
    name: String,
    avatarUrl: String,
    identityLine: String,
    statLine: String,
    signature: String,
    canFollow: Boolean,
    followed: Boolean,
    followBusy: Boolean,
    liveCard: MediaCard?,
    worksCount: Int,
    totalWorks: Int,
    hasMore: Boolean,
    firstFocus: FocusRequester?,
    onBack: () -> Unit,
    onToggleFollow: () -> Unit,
    onOpenLive: (MediaCard) -> Unit,
) {
    Column(Modifier.fillMaxWidth().padding(bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(if (compactPhone) 10.dp else 12.dp)) {
        if (!isTv) {
            PillButton("返回", onBack, leading = Glyph.Back)
        }
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(if (compactPhone) 12.dp else 16.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Cover(
                avatarUrl,
                Modifier.size(when {
                    isTv -> 76.dp
                    compactPhone -> 56.dp
                    else -> 64.dp
                }).clip(CircleShape),
            )
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(name, style = MaterialTheme.typography.headlineSmall, color = TvColors.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (identityLine.isNotEmpty()) {
                    Text(identityLine, style = MaterialTheme.typography.bodySmall, color = TvColors.textFaint, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (statLine.isNotEmpty()) {
                    Text(statLine, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (signature.isNotEmpty()) {
                    Text(signature, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim, maxLines = 2, overflow = TextOverflow.Ellipsis)
                }
            }
        }
        val hasActions = canFollow || liveCard != null
        if (hasActions) {
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = if (isTv) Modifier.focusRestorer() else Modifier) {
                if (liveCard != null) {
                    val liveMod = if (firstFocus != null) Modifier.focusRequester(firstFocus) else Modifier
                    PillButton("正在直播 · 进入直播间", { onOpenLive(liveCard) }, liveMod, selected = true, leading = Glyph.LiveDot)
                }
                if (canFollow) {
                    val followMod = if (firstFocus != null && liveCard == null) Modifier.focusRequester(firstFocus) else Modifier
                    val label = when {
                        followBusy -> "处理中…"
                        followed -> "已关注"
                        else -> "+ 关注"
                    }
                    PillButton(label, onToggleFollow, followMod, selected = followed)
                }
            }
        }
        if (worksCount > 0 || totalWorks > 0) {
            val countText = when {
                totalWorks > 0 -> formatCountCN(totalWorks)
                hasMore -> "$worksCount+"
                else -> worksCount.toString()
            }
            Row(
                Modifier.padding(top = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("作品", style = MaterialTheme.typography.titleLarge, color = TvColors.text, fontWeight = FontWeight.SemiBold)
                Text(countText, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
            }
        }
    }
}

internal fun formatCreatorStats(followers: Int, liked: Int, works: Int): String = listOfNotNull(
    followers.takeIf { it > 0 }?.let { "${formatCountCN(it)} 粉丝" },
    liked.takeIf { it > 0 }?.let { "${formatCountCN(it)} 获赞" },
    works.takeIf { it > 0 }?.let { "$it 作品" },
).joinToString("  ·  ")

internal fun formatCountCN(n: Int): String = when {
    n >= 100_000_000 -> String.format(Locale.US, "%.1f亿", n / 100_000_000.0)
    n >= 10_000 -> String.format(Locale.US, "%.1f万", n / 10_000.0)
    else -> n.toString()
}
