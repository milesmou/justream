package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.CreatorUi
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.FeedState
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.MediaCardView
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.nearGridEnd
import dev.margbug.mydouyin.tv.ui.valueOrNull
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import dev.margbug.mydouyin.tv.ui.theme.accentOf
import dev.margbug.mydouyin.tv.ui.theme.onAccentInkOf
import java.util.Locale
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull

/**
 * Adaptive Light/Dark phone creator profile screen:
 * subtle mode-tinted top banner, 68dp circular avatar, 3-column tabular stats card,
 * follow + LIVE action row, and responsive 2-column (landscape) / 3-column (vertical) works grid.
 */
@Composable
internal fun PhoneCreatorScreen(
    vm: AppViewModel,
    ui: CreatorUi,
    blocked: Boolean,
) {
    val outerTokens = MyDouyinColors.current
    val modeInfo = vm.modeInfo(ui.source)
    val accent = accentOf(ui.source, modeInfo, darkTheme = outerTokens.isDark)
    val onAccent = onAccentInkOf(ui.source, darkTheme = outerTokens.isDark)

    MyDouyinTvTheme(accent = accent, darkTheme = outerTokens.isDark, onAccent = onAccent) {
        val tokens = MyDouyinColors.current
        val key = vm.feedKey(ui.source, ui.channel)
        val state = vm.feeds[key] ?: FeedState(Load.Loading)
        val page = state.load.valueOrNull
        val hero = page?.hero
        val liveCard = page?.shelves?.firstOrNull { it.id == "live" }?.items?.firstOrNull()
        val items = page?.items.orEmpty()

        val name = hero?.title?.ifEmpty { null } ?: ui.initialName.ifEmpty { "创作者" }
        val avatarUrl = hero?.let { LocalCoverUrl.current(it) }?.ifEmpty { null }
            ?: ui.initialAvatar.takeIf { it.isNotEmpty() }?.let { vm.imageUrl(it, ui.source) }.orEmpty()
        val handle = hero?.extra?.get("handle")?.jsonPrimitive?.contentOrNull.orEmpty()
        val place = hero?.extra?.get("place")?.jsonPrimitive?.contentOrNull.orEmpty()
        val signature = hero?.extra?.get("signature")?.jsonPrimitive?.contentOrNull.orEmpty()
        val followers = hero?.extra?.get("followers")?.jsonPrimitive?.longOrNull ?: 0L
        val liked = hero?.extra?.get("liked")?.jsonPrimitive?.longOrNull ?: 0L
        val works = hero?.extra?.get("works")?.jsonPrimitive?.longOrNull ?: 0L
        val canFollow = hero?.extra?.get("canFollow")?.jsonPrimitive?.booleanOrNull == true
        val followed = ui.followedOverride ?: hero?.extra?.get("followed")?.jsonPrimitive?.booleanOrNull ?: false

        val handlePrefix = if (ui.source == Mode.DOUYIN) "抖音号 " else "ID "
        val identityLine = listOfNotNull(
            handle.takeIf { it.isNotEmpty() }?.let { "$handlePrefix$it" },
            place.takeIf { it.isNotEmpty() }?.let { "IP属地 $it" },
        ).joinToString(" · ")

        val aspect = when {
            ui.source == Mode.BILI || ui.source == Mode.YOUTUBE -> Aspect.LANDSCAPE
            ui.source.vertical -> Aspect.VERTICAL
            items.isNotEmpty() && items.first().aspect == Aspect.LANDSCAPE -> Aspect.LANDSCAPE
            else -> Aspect.VERTICAL
        }
        val columns = if (aspect == Aspect.LANDSCAPE) 2 else 3
        val gridState = rememberLazyGridState()

        if (page != null && page.hasMore && items.size < 6) {
            LaunchedEffect(key, page.nextCursor) {
                vm.loadMore(ui.source, ui.channel)
            }
        }
        if (page != null && page.hasMore) {
            LaunchedEffect(gridState, key, page.nextCursor, columns, items.size) {
                snapshotFlow {
                    val layout = gridState.layoutInfo
                    val lastItemIndex = layout.visibleItemsInfo.lastOrNull()?.index
                    val offset = 1 // header span item
                    val cardIndex = lastItemIndex?.let { it - offset }
                    nearGridEnd(cardIndex, items.size, columns)
                }.collect { nearEnd ->
                    if (nearEnd) vm.loadMore(ui.source, ui.channel)
                }
            }
        }

        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(tokens.canvas)
                .focusProperties { onEnter = { if (blocked) cancelFocusChange() } },
        ) {
            // Subtle mode-accent top atmospheric tint behind the profile header
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(210.dp)
                    .background(
                        Brush.verticalGradient(
                            0.0f to accent.copy(alpha = if (tokens.isDark) 0.22f else 0.13f),
                            0.6f to accent.copy(alpha = if (tokens.isDark) 0.07f else 0.04f),
                            1.0f to Color.Transparent,
                        ),
                    ),
            )

            LazyVerticalGrid(
                columns = GridCells.Fixed(columns),
                state = gridState,
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(if (columns == 2) 12.dp else 10.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                item(key = "phone_creator_header", span = { GridItemSpan(maxLineSpan) }) {
                    PhoneCreatorHeader(
                        source = ui.source,
                        modeInfo = modeInfo,
                        apiBaseUrl = vm.client?.endpoint?.apiBaseUrl,
                        name = name,
                        avatarUrl = avatarUrl,
                        identityLine = identityLine,
                        fallbackSubtitle = ui.initialSubtitle,
                        signature = signature,
                        followers = followers,
                        liked = liked,
                        works = if (works > 0L) works else items.size.toLong(),
                        canFollow = canFollow,
                        followed = followed,
                        followBusy = ui.followBusy,
                        liveCard = liveCard,
                        worksLoadedCount = items.size,
                        hasMore = page?.hasMore == true,
                        accent = accent,
                        onAccent = onAccent,
                        onBack = { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) },
                        onToggleFollow = vm::toggleCreatorFollow,
                        onOpenLive = { card -> vm.openCard(card, listOf(card)) },
                    )
                }

                when (val load = state.load) {
                    Load.Loading -> item(key = "creator_loading", span = { GridItemSpan(maxLineSpan) }) {
                        StatusMessage("正在加载创作者作品…")
                    }
                    is Load.Failed -> item(key = "creator_error", span = { GridItemSpan(maxLineSpan) }) {
                        ErrorPane(vm, load.error, autoFocus = false, retry = vm::reloadCreator)
                    }
                    is Load.Ready -> {
                        if (items.isEmpty()) {
                            item(key = "creator_empty", span = { GridItemSpan(maxLineSpan) }) {
                                StatusMessage("该用户暂无可播放的视频作品")
                            }
                        } else {
                            itemsIndexed(items, key = { i, c -> "${c.source.id}:${c.id}:$i" }) { i, card ->
                                val focusKey = "$key/creator/${card.id}/$i"
                                MediaCardView(
                                    card = card,
                                    aspect = aspect,
                                    width = null,
                                    onClick = { vm.openCard(card, items, key) },
                                    onLongClick = { vm.openCardMenu(card, focusKey, items, key) },
                                )
                            }

                            if (load.value.hasMore || state.loadingMore) {
                                item(key = "creator_more", span = { GridItemSpan(maxLineSpan) }) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(vertical = 10.dp),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        if (state.loadingMore) {
                                            Text(
                                                text = "正在加载更多作品…",
                                                style = MaterialTheme.typography.bodySmall,
                                                color = tokens.textSecondary,
                                            )
                                        } else {
                                            PhoneSecondaryButton(
                                                label = "加载更多作品",
                                                onClick = { vm.loadMore(ui.source, ui.channel) },
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                item(key = "creator_bottom_nav", span = { GridItemSpan(maxLineSpan) }) {
                    Spacer(
                        Modifier
                            .fillMaxWidth()
                            .navigationBarsPadding()
                            .height(16.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun PhoneCreatorHeader(
    source: Mode,
    modeInfo: ModeInfo,
    apiBaseUrl: String?,
    name: String,
    avatarUrl: String,
    identityLine: String,
    fallbackSubtitle: String,
    signature: String,
    followers: Long,
    liked: Long,
    works: Long,
    canFollow: Boolean,
    followed: Boolean,
    followBusy: Boolean,
    liveCard: MediaCard?,
    worksLoadedCount: Int,
    hasMore: Boolean,
    accent: Color,
    onAccent: Color,
    onBack: () -> Unit,
    onToggleFollow: () -> Unit,
    onOpenLive: (MediaCard) -> Unit,
) {
    val tokens = MyDouyinColors.current
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .statusBarsPadding()
            .padding(top = 8.dp, bottom = 4.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        // Top navigation bar with back button
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            PhoneIconButton(
                icon = PhoneIcons.ArrowLeft,
                contentDescription = "返回",
                onClick = onBack,
                size = 40.dp,
                iconSize = 20.dp,
                containerColor = tokens.surface.copy(alpha = if (tokens.isDark) 0.85f else 0.92f),
                borderColor = tokens.hairline,
                tint = tokens.textPrimary,
            )

            // Mode pill badge
            Row(
                modifier = Modifier
                    .clip(CircleShape)
                    .background(accent.copy(alpha = if (tokens.isDark) 0.18f else 0.11f))
                    .border(1.dp, accent.copy(alpha = 0.34f), CircleShape)
                    .padding(horizontal = 10.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                ModeIcon(
                    mode = source,
                    info = modeInfo,
                    apiBaseUrl = apiBaseUrl,
                    modifier = Modifier
                        .size(16.dp)
                        .clip(RoundedCornerShape(4.dp)),
                )
                Text(
                    text = modeInfo.label,
                    style = MaterialTheme.typography.labelSmall.copy(
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                    ),
                    color = accent,
                    maxLines = 1,
                )
            }
        }

        // Profile identity row: 68dp avatar + 22sp bold name + handle/location
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Cover(
                url = avatarUrl,
                modifier = Modifier
                    .size(68.dp)
                    .clip(CircleShape)
                    .border(1.5.dp, accent.copy(alpha = 0.38f), CircleShape),
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = name,
                    style = MaterialTheme.typography.headlineSmall.copy(
                        fontSize = 22.sp,
                        lineHeight = 27.sp,
                        fontWeight = FontWeight.Bold,
                    ),
                    color = tokens.textPrimary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                val metaText = identityLine.ifEmpty { fallbackSubtitle }
                if (metaText.isNotEmpty()) {
                    Text(
                        text = metaText,
                        style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                        color = tokens.textSecondary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }

        // Signature bio (max 3 lines)
        if (signature.isNotBlank()) {
            Text(
                text = signature,
                style = MaterialTheme.typography.bodyMedium.copy(
                    fontSize = 13.5.sp,
                    lineHeight = 19.sp,
                ),
                color = tokens.textSecondary,
                maxLines = 3,
                overflow = TextOverflow.Ellipsis,
            )
        }

        // 3-column tabular stats PhoneCard
        if (followers > 0L || liked > 0L || works > 0L) {
            PhoneCard(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(MyDouyinRadius.group),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    CreatorStatColumn(
                        value = if (followers > 0L) formatCreatorCount(followers) else "—",
                        label = "粉丝",
                        modifier = Modifier.weight(1f),
                    )
                    Box(Modifier.width(1.dp).height(26.dp).background(tokens.hairline))
                    CreatorStatColumn(
                        value = if (liked > 0L) formatCreatorCount(liked) else "—",
                        label = "获赞",
                        modifier = Modifier.weight(1f),
                    )
                    Box(Modifier.width(1.dp).height(26.dp).background(tokens.hairline))
                    CreatorStatColumn(
                        value = if (works > 0L) formatCreatorCount(works) else "—",
                        label = "作品",
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }

        // Action row: Follow button + emerald LIVE pill
        if (canFollow || liveCard != null) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (canFollow) {
                    val label = when {
                        followBusy -> "处理中…"
                        followed -> "已关注"
                        else -> "+ 关注"
                    }
                    if (followed) {
                        PhoneSecondaryButton(
                            label = label,
                            onClick = onToggleFollow,
                            modifier = Modifier.weight(1f),
                            height = 42.dp,
                        )
                    } else {
                        PhonePrimaryButton(
                            label = label,
                            onClick = onToggleFollow,
                            modifier = Modifier.weight(1f),
                            accent = accent,
                            onAccent = onAccent,
                            height = 42.dp,
                        )
                    }
                }
                if (liveCard != null) {
                    val emerald = Color(0xFF10B981)
                    Row(
                        modifier = Modifier
                            .then(if (canFollow) Modifier else Modifier.fillMaxWidth())
                            .height(42.dp)
                            .clip(CircleShape)
                            .background(emerald)
                            .clickable(role = Role.Button) { onOpenLive(liveCard) }
                            .padding(horizontal = 16.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(7.dp, Alignment.CenterHorizontally),
                    ) {
                        Box(
                            Modifier
                                .size(7.dp)
                                .clip(CircleShape)
                                .background(Color.White),
                        )
                        Text(
                            text = "LIVE 直播中",
                            style = MaterialTheme.typography.labelLarge.copy(
                                fontSize = 13.5.sp,
                                fontWeight = FontWeight.Bold,
                            ),
                            color = Color.White,
                            maxLines = 1,
                        )
                    }
                }
            }
        }

        // Works section heading
        if (worksLoadedCount > 0) {
            val suffix = if (hasMore) "+" else ""
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = "作品",
                    style = MaterialTheme.typography.titleMedium.copy(
                        fontSize = 16.sp,
                        fontWeight = FontWeight.SemiBold,
                    ),
                    color = tokens.textPrimary,
                )
                Text(
                    text = "$worksLoadedCount$suffix",
                    style = MaterialTheme.typography.labelMedium.copy(
                        fontSize = 13.sp,
                        fontFeatureSettings = "tnum",
                    ),
                    color = tokens.textTertiary,
                )
            }
        }
    }
}

@Composable
private fun CreatorStatColumn(
    value: String,
    label: String,
    modifier: Modifier = Modifier,
) {
    val tokens = MyDouyinColors.current
    Column(
        modifier = modifier,
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Text(
            text = value,
            style = MaterialTheme.typography.titleMedium.copy(
                fontSize = 16.sp,
                fontWeight = FontWeight.Bold,
                fontFeatureSettings = "tnum",
            ),
            color = tokens.textPrimary,
            maxLines = 1,
        )
        Text(
            text = label,
            style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.5.sp),
            color = tokens.textTertiary,
            maxLines = 1,
        )
    }
}

private fun formatCreatorCount(n: Long): String = when {
    n >= 100_000_000L -> String.format(Locale.US, "%.1f亿", n / 100_000_000.0)
    n >= 10_000L -> String.format(Locale.US, "%.1f万", n / 10_000.0)
    else -> n.toString()
}
