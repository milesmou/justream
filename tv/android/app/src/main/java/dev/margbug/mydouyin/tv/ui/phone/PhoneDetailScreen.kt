package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.core.creatorAuthorId
import dev.margbug.mydouyin.tv.image.downloadCover
import dev.margbug.mydouyin.tv.player.shareIntent
import dev.margbug.mydouyin.tv.player.shareUrl
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.DetailUi
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.MediaCardView
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.WATCHED_LABEL
import dev.margbug.mydouyin.tv.ui.buildDetailEpisodeGroups
import dev.margbug.mydouyin.tv.ui.formatTime
import dev.margbug.mydouyin.tv.ui.reservationOnly
import dev.margbug.mydouyin.tv.ui.valueOrNull
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.detailMoodCanvasFor
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import dev.margbug.mydouyin.tv.ui.theme.accentOf
import dev.margbug.mydouyin.tv.ui.theme.onAccentInkOf
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive

private data class DetailSeasonChoice(
    val id: String,
    val label: String,
    val card: MediaCard,
    val isCurrent: Boolean,
    val upcoming: Boolean,
)

private fun parseDetailSeasons(card: MediaCard): List<DetailSeasonChoice> {
    val raw = card.extra["seasons"] as? JsonArray
    if (raw != null && raw.size >= 2) {
        val parsed = raw.mapIndexedNotNull { idx, elem ->
            val obj = elem as? JsonObject ?: return@mapIndexedNotNull null
            val sid = obj["id"]?.jsonPrimitive?.contentOrNull.orEmpty()
            if (sid.isEmpty()) return@mapIndexedNotNull null
            val title = obj["title"]?.jsonPrimitive?.contentOrNull.orEmpty().ifEmpty { card.title }
            val label = obj["label"]?.jsonPrimitive?.contentOrNull.orEmpty().ifEmpty { "第 ${idx + 1} 季" }
            val current = obj["current"]?.jsonPrimitive?.booleanOrNull == true || sid == card.id
            val upcoming = obj["upcoming"]?.jsonPrimitive?.booleanOrNull == true
            val cover = obj["cover"]?.jsonPrimitive?.contentOrNull.orEmpty().ifEmpty { if (current) card.cover else "" }
            DetailSeasonChoice(
                id = sid,
                label = label,
                card = MediaCard(
                    source = card.source,
                    id = sid,
                    title = title,
                    cover = cover,
                    aspect = card.aspect,
                    badge = label,
                ),
                isCurrent = current,
                upcoming = upcoming,
            )
        }
        if (parsed.size >= 2) return parsed
    }
    return emptyList()
}

private fun resolveNextSeasonCard(card: MediaCard, det: Detail, seasons: List<DetailSeasonChoice>): MediaCard? {
    if (seasons.size >= 2) {
        val curIdx = seasons.indexOfFirst { it.isCurrent }
        if (curIdx >= 0) {
            seasons.drop(curIdx + 1).firstOrNull { !it.upcoming && it.id != card.id }?.let { return it.card }
        }
        seasons.firstOrNull { !it.isCurrent && !it.upcoming && it.id != card.id }?.let { return it.card }
    }
    return det.related.firstOrNull { rel ->
        rel.id != card.id &&
            !rel.reservationOnly() &&
            (rel.extra["adaptationKind"]?.jsonPrimitive?.contentOrNull == "season" ||
                (rel.badge.contains("季") && rel.subtitle.contains("同系列")))
    }
}

/**
 * Cinema-dark phone media detail screen grounded in iOS MediaDetailViewController:
 * full-bleed 300dp hero dissolving into a mode-tinted canvas, responsive typography,
 * 46dp primary CTA + glass action circles, expandable synopsis, 5-column episode tiles,
 * and portrait related works shelf.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun PhoneDetailScreen(
    vm: AppViewModel,
    ui: DetailUi,
    blocked: Boolean,
    episodesReversed: Boolean,
    onToggleEpisodeOrder: () -> Unit,
) {
    val det = ui.load.valueOrNull
    val card = det?.card ?: ui.card
    val moodBg = detailMoodCanvasFor(card.source)
    val accent = accentOf(card.source, vm.modeInfo(card.source), darkTheme = true)
    val onAccent = onAccentInkOf(card.source, darkTheme = true)

    MyDouyinTvTheme(accent = accent, darkTheme = true, onAccent = onAccent) {
        val tokens = MyDouyinColors.current
        val listState = rememberLazyListState()
        val showCollapsedBar by remember {
            derivedStateOf {
                listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 180
            }
        }
        val topBarBg by animateColorAsState(
            targetValue = if (showCollapsedBar) moodBg.copy(alpha = 0.92f) else Color.Transparent,
            animationSpec = tween(180),
            label = "detailTopBarBg",
        )
        var synopsisExpanded by rememberSaveable(ui.card.source.id, ui.card.id) { mutableStateOf(false) }

        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(moodBg)
                .focusProperties { onEnter = { if (blocked) cancelFocusChange() } },
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize(),
                verticalArrangement = Arrangement.spacedBy(18.dp),
            ) {
                item("hero_header") {
                    DetailHeroHeader(
                        card = card,
                        det = det,
                        moodBg = moodBg,
                    )
                }

                when (val load = ui.load) {
                    Load.Loading -> item("loading") {
                        StatusMessage("加载详情…", Modifier.padding(horizontal = 16.dp))
                    }
                    is Load.Failed -> item("error") {
                        Box(Modifier.padding(horizontal = 16.dp)) {
                            ErrorPane(vm, load.error, autoFocus = false) { vm.openDetail(ui.card) }
                        }
                    }
                    is Load.Ready -> phoneDetailBody(
                        vm = vm,
                        ui = ui,
                        det = load.value,
                        card = card,
                        synopsisExpanded = synopsisExpanded,
                        onToggleSynopsis = { synopsisExpanded = !synopsisExpanded },
                        episodesReversed = episodesReversed,
                        onToggleEpisodeOrder = onToggleEpisodeOrder,
                    )
                }

                item("bottom_nav_spacer") {
                    Spacer(
                        Modifier
                            .fillMaxWidth()
                            .navigationBarsPadding()
                            .height(16.dp),
                    )
                }
            }

            // Overlaid top action bar with statusBarsPadding()
            Row(
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .fillMaxWidth()
                    .background(topBarBg)
                    .statusBarsPadding()
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                PhoneIconButton(
                    icon = PhoneIcons.ArrowLeft,
                    contentDescription = "返回",
                    onClick = { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) },
                    size = 40.dp,
                    iconSize = 20.dp,
                    containerColor = Color(0x73000000),
                    borderColor = Color(0x33FFFFFF),
                    tint = Color.White,
                )
                Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                    androidx.compose.animation.AnimatedVisibility(
                        visible = showCollapsedBar,
                        enter = fadeIn(tween(160)),
                        exit = fadeOut(tween(140)),
                    ) {
                        Text(
                            text = card.title,
                            style = MaterialTheme.typography.titleSmall.copy(
                                fontSize = 15.sp,
                                fontWeight = FontWeight.SemiBold,
                            ),
                            color = tokens.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                val shareLink = shareUrl(card.source, card.id)
                if (shareLink != null) {
                    val context = LocalContext.current
                    PhoneIconButton(
                        icon = PhoneIcons.Share,
                        contentDescription = "分享",
                        onClick = { runCatching { context.startActivity(shareIntent(card.title, shareLink)) } },
                        size = 40.dp,
                        iconSize = 19.dp,
                        containerColor = Color(0x73000000),
                        borderColor = Color(0x33FFFFFF),
                        tint = Color.White,
                    )
                }
                if (card.cover.isNotBlank()) {
                    PhoneIconButton(
                        icon = PhoneIcons.Download,
                        contentDescription = "保存封面",
                        onClick = { vm.downloadCover(vm.coverUrl(card)) },
                        size = 40.dp,
                        iconSize = 19.dp,
                        containerColor = Color(0x73000000),
                        borderColor = Color(0x33FFFFFF),
                        tint = Color.White,
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DetailHeroHeader(
    card: MediaCard,
    det: Detail?,
    moodBg: Color,
) {
    val tokens = MyDouyinColors.current
    Box(Modifier.fillMaxWidth()) {
        // Full-bleed 300dp top hero artwork dissolving into moodBg
        Box(Modifier.fillMaxWidth().height(300.dp)) {
            Cover(
                url = LocalCoverUrl.current(card),
                modifier = Modifier.fillMaxSize(),
                contentScale = ContentScale.Crop,
            )
            Box(
                Modifier
                    .fillMaxSize()
                    .background(
                        Brush.verticalGradient(
                            0.00f to Color(0x8A000000),
                            0.28f to Color.Transparent,
                            0.46f to moodBg.copy(alpha = 0.24f),
                            0.72f to moodBg.copy(alpha = 0.78f),
                            0.90f to moodBg.copy(alpha = 0.96f),
                            1.00f to moodBg,
                        ),
                    ),
            )
        }

        // Responsive full-width title & metadata overlapping the dissolved lower hero
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 202.dp, start = 16.dp, end = 16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            val eyebrowParts = listOfNotNull(
                card.author.takeIf { (card.source == Mode.FANQIE || card.source == Mode.XIMALAYA) && it.isNotEmpty() },
                det?.year?.takeIf { it.isNotEmpty() },
                det?.area?.takeIf { it.isNotEmpty() },
                card.badge.takeIf { it.isNotEmpty() },
            )
            if (card.score.isNotEmpty() || eyebrowParts.isNotEmpty()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    if (card.score.isNotEmpty()) {
                        Text(
                            text = "★ ${card.score}",
                            style = MaterialTheme.typography.labelMedium.copy(
                                fontSize = 12.5.sp,
                                fontWeight = FontWeight.SemiBold,
                                fontFeatureSettings = "tnum",
                            ),
                            color = tokens.scoreGold,
                            maxLines = 1,
                        )
                    }
                    if (eyebrowParts.isNotEmpty()) {
                        val prefix = if (card.score.isNotEmpty()) "· " else ""
                        Text(
                            text = prefix + eyebrowParts.joinToString(" · "),
                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                            color = tokens.textSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                    }
                }
            }

            Text(
                text = card.title,
                style = MaterialTheme.typography.headlineSmall.copy(
                    fontSize = 24.sp,
                    lineHeight = 30.sp,
                    fontWeight = FontWeight.Bold,
                ),
                color = tokens.textPrimary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.fillMaxWidth(),
            )

            val tags = det?.tags.orEmpty().filter { it.isNotBlank() }.take(6)
            if (tags.isNotEmpty()) {
                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    tags.forEach { tag ->
                        Text(
                            text = tag,
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.5.sp),
                            color = tokens.textSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier
                                .clip(RoundedCornerShape(MyDouyinRadius.badge))
                                .background(Color(0x1AFFFFFF))
                                .border(1.dp, Color(0x1EFFFFFF), RoundedCornerShape(MyDouyinRadius.badge))
                                .padding(horizontal = 8.dp, vertical = 3.dp),
                        )
                    }
                }
            }
        }
    }
}

private fun LazyListScope.phoneDetailBody(
    vm: AppViewModel,
    ui: DetailUi,
    det: Detail,
    card: MediaCard,
    synopsisExpanded: Boolean,
    onToggleSynopsis: () -> Unit,
    episodesReversed: Boolean,
    onToggleEpisodeOrder: () -> Unit,
) {
    val collectionRoute = biliCollectionRoute(card, det)
    val routes = if (collectionRoute == null) det.routes else det.routes - collectionRoute
    val route = routes.firstOrNull { it.id == ui.routeId } ?: routes.firstOrNull()
    val episodes = route?.episodes.orEmpty()
    val resumeEp = episodes.firstOrNull { it.index == det.resumeEpisodeIndex }
    val source = card.source
    val collection = card.isCollection && episodes.size > 1
    val book = source == Mode.FANQIE
    val audio = source == Mode.XIMALAYA
    val canResume = resumeEp != null && if (book) det.resumeRouteId.isNotEmpty() else det.resumePositionSec > 0
    val seasons = parseDetailSeasons(card)
    val nextSeasonCard = resolveNextSeasonCard(card, det, seasons)

    // Primary action row: 46dp PhonePrimaryButton + circular 46dp glass action buttons
    item("actions") {
        val accent = LocalAccent.current
        val onAccent = MyDouyinColors.onAccent
        val primaryLabel = when {
            book && canResume -> "续读 ${resumeEp.title.ifEmpty { "第${resumeEp.index + 1}章" }}"
            book -> "开始阅读"
            audio && canResume -> "续听 ${resumeEp.title.ifEmpty { "第${resumeEp.index + 1}期" }} ${formatTime(det.resumePositionSec.toLong())}"
            audio && resumeEp != null && det.resumeEpisodeIndex > 0 -> "收听 ${resumeEp.title.ifEmpty { "第${resumeEp.index + 1}期" }}"
            audio -> "开始收听"
            collection && canResume -> "继续播放 第${resumeEp.index + 1}集 ${formatTime(det.resumePositionSec.toLong())}"
            collection && det.resumeEpisodeIndex > 0 -> "从第${det.resumeEpisodeIndex + 1}集连播"
            collection -> "▶ 全部播放"
            canResume -> "续播 ${resumeEp.title.ifEmpty { "第${resumeEp.index + 1}集" }} ${formatTime(det.resumePositionSec.toLong())}"
            else -> "开始播放"
        }
        val primaryIcon = when {
            book -> PhoneIcons.BookOpen
            audio -> PhoneIcons.Headphones
            else -> PhoneIcons.Play
        }
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                PhonePrimaryButton(
                    label = primaryLabel,
                    onClick = {
                        vm.playFromDetail(
                            episodeIndex = resumeEp?.index ?: episodes.firstOrNull()?.index ?: 0,
                            resume = canResume,
                        )
                    },
                    modifier = Modifier.weight(1f),
                    accent = accent,
                    onAccent = onAccent,
                    leadingIcon = primaryIcon,
                    height = 46.dp,
                )

                if (det.canCollect) {
                    val collectDesc = when {
                        book -> if (det.collected) "移出书架" else "加入书架"
                        audio -> if (det.collected) "取消订阅" else "订阅"
                        else -> if (det.collected) "取消收藏" else "收藏"
                    }
                    PhoneIconButton(
                        icon = if (det.collected) PhoneIcons.StarFilled else PhoneIcons.Star,
                        contentDescription = collectDesc,
                        onClick = { vm.toggleDetailAction(InteractAction.COLLECT) },
                        size = 46.dp,
                        iconSize = 20.dp,
                        containerColor = if (det.collected) accent.copy(alpha = 0.22f) else Color(0x1EFFFFFF),
                        borderColor = if (det.collected) accent.copy(alpha = 0.55f) else Color(0x30FFFFFF),
                        tint = if (det.collected) accent else Color.White,
                    )
                }

                if (det.canFollow) {
                    val followDesc = if (source == Mode.LIVE) {
                        if (det.followed) "已关注" else "关注主播"
                    } else {
                        if (det.followed) "已追剧" else "追剧"
                    }
                    PhoneIconButton(
                        icon = if (det.followed) PhoneIcons.HeartFilled else PhoneIcons.Heart,
                        contentDescription = followDesc,
                        onClick = { vm.toggleDetailAction(InteractAction.FOLLOW) },
                        size = 46.dp,
                        iconSize = 20.dp,
                        containerColor = if (det.followed) accent.copy(alpha = 0.22f) else Color(0x1EFFFFFF),
                        borderColor = if (det.followed) accent.copy(alpha = 0.55f) else Color(0x30FFFFFF),
                        tint = if (det.followed) accent else Color.White,
                    )
                }

                if (card.creatorAuthorId.isNotEmpty()) {
                    PhoneIconButton(
                        icon = PhoneIcons.User,
                        contentDescription = "作者主页",
                        onClick = { vm.openCreator(card) },
                        size = 46.dp,
                        iconSize = 20.dp,
                        containerColor = Color(0x1EFFFFFF),
                        borderColor = Color(0x30FFFFFF),
                        tint = Color.White,
                    )
                }

                if (nextSeasonCard != null) {
                    PhoneIconButton(
                        icon = PhoneIcons.ArrowUpRight,
                        contentDescription = "下一季",
                        onClick = { vm.openDetail(nextSeasonCard) },
                        size = 46.dp,
                        iconSize = 20.dp,
                        containerColor = Color(0x1EFFFFFF),
                        borderColor = Color(0x30FFFFFF),
                        tint = Color.White,
                    )
                }
            }

            if ((collection && (canResume || det.resumeEpisodeIndex > 0)) || canResume) {
                val restartLabel = when {
                    collection -> "从头全部播放"
                    book -> "从第一章读"
                    audio -> "从第一期听"
                    else -> "从头播放"
                }
                PhoneSecondaryButton(
                    label = restartLabel,
                    onClick = { vm.playFromDetail(episodes.firstOrNull()?.index ?: 0, resume = false) },
                    height = 34.dp,
                    containerColor = Color(0x18FFFFFF),
                    contentColor = MyDouyinColors.current.textSecondary,
                )
            }
        }
    }

    // Multi-season strip if core provides seasons metadata
    if (seasons.size >= 2) {
        item("seasons") {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                DetailSectionHeader("季数", modifier = Modifier.padding(horizontal = 16.dp))
                LazyRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    contentPadding = PaddingValues(horizontal = 16.dp),
                ) {
                    itemsIndexed(seasons, key = { i, s -> "${s.id}:$i" }) { _, season ->
                        PhoneChip(
                            label = if (season.upcoming) "${season.label} · 待上线" else season.label,
                            selected = season.isCurrent,
                            onClick = {
                                if (!season.isCurrent) {
                                    if (season.upcoming) vm.showToast("这一季还未上线")
                                    else vm.openDetail(season.card)
                                }
                            },
                        )
                    }
                }
            }
        }
    }

    // Expandable synopsis + actors/anchors line
    if (det.description.isNotBlank() || det.actors.isNotEmpty()) {
        item("synopsis") {
            val tokens = MyDouyinColors.current
            val accent = LocalAccent.current
            var hasOverflow by remember(det.description) { mutableStateOf(false) }
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (det.description.isNotBlank()) {
                    Text(
                        text = det.description,
                        style = MaterialTheme.typography.bodyMedium.copy(
                            fontSize = 13.5.sp,
                            lineHeight = 20.sp,
                        ),
                        color = tokens.textSecondary,
                        maxLines = if (synopsisExpanded) Int.MAX_VALUE else 3,
                        overflow = TextOverflow.Ellipsis,
                        onTextLayout = { layout ->
                            if (!synopsisExpanded) {
                                hasOverflow = layout.hasVisualOverflow
                            }
                        },
                    )
                    if (hasOverflow || synopsisExpanded) {
                        Text(
                            text = if (synopsisExpanded) "收起" else "展开",
                            style = MaterialTheme.typography.labelMedium.copy(
                                fontSize = 13.sp,
                                fontWeight = FontWeight.SemiBold,
                            ),
                            color = accent,
                            modifier = Modifier
                                .clip(RoundedCornerShape(6.dp))
                                .clickable(role = Role.Button, onClick = onToggleSynopsis)
                                .padding(vertical = 2.dp, horizontal = 2.dp),
                        )
                    }
                }
                if (det.actors.isNotEmpty()) {
                    val roleLabel = when (source) {
                        Mode.XIMALAYA -> "主播："
                        Mode.FANQIE -> "作者："
                        else -> "主演："
                    }
                    Text(
                        text = roleLabel + det.actors.take(8).joinToString(" / "),
                        style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                        color = tokens.textTertiary,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }

    // 播放线路 horizontal PhoneChip selector
    if (routes.size > 1) {
        item("routes") {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                DetailSectionHeader(
                    title = if (audio) "选集区间" else "播放线路",
                    modifier = Modifier.padding(horizontal = 16.dp),
                )
                LazyRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    contentPadding = PaddingValues(horizontal = 16.dp),
                ) {
                    itemsIndexed(routes, key = { i, r -> "${r.id}:$i" }) { _, r ->
                        PhoneChip(
                            label = "${r.name.ifEmpty { r.id }} (${r.episodes.size})",
                            selected = r.id == route?.id,
                            onClick = { vm.selectRoute(r.id) },
                        )
                    }
                }
            }
        }
    }

    // 选集 / 目录 section
    if (episodes.size > 1) {
        val episodeGroups = buildDetailEpisodeGroups(episodes, reversed = episodesReversed)
        val safeGroup = ui.group.coerceIn(0, (episodeGroups.size - 1).coerceAtLeast(0))
        val shown = episodeGroups.getOrNull(safeGroup)?.episodes.orEmpty()

        item("episodes_header") {
            val tokens = MyDouyinColors.current
            val countUnit = when {
                book -> "章"
                audio -> "期"
                else -> "集"
            }
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    DetailSectionHeader("${if (book) "目录" else "选集"} · 共 ${episodes.size} $countUnit")
                    PhoneChip(
                        label = if (episodesReversed) "倒序" else "正序",
                        selected = episodesReversed,
                        onClick = onToggleEpisodeOrder,
                    )
                }

                if (episodeGroups.size > 1) {
                    val groupRowState = rememberLazyListState()
                    LaunchedEffect(safeGroup, episodeGroups.size, episodesReversed) {
                        if (safeGroup in episodeGroups.indices) {
                            groupRowState.scrollToItem(safeGroup)
                        }
                    }
                    LazyRow(
                        state = groupRowState,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        contentPadding = PaddingValues(horizontal = 16.dp),
                    ) {
                        itemsIndexed(episodeGroups, key = { i, g -> "${g.label}:$i" }) { g, group ->
                            PhoneChip(
                                label = group.label,
                                selected = g == safeGroup,
                                onClick = { vm.selectEpisodeGroup(g) },
                            )
                        }
                    }
                }
            }
        }

        if (book) {
            itemsIndexed(shown, key = { i, ep -> "phone_book_ch:${ep.index}:${ep.id}:$i" }) { _, ep ->
                val here = canResume && ep.index == det.resumeEpisodeIndex
                PhoneChapterRow(
                    episode = ep,
                    active = here,
                    onClick = { vm.playFromDetail(ep.index, resume = here) },
                )
            }
        } else {
            val rows = shown.chunked(5)
            itemsIndexed(rows, key = { rowIdx, row -> "phone_ep_row:$safeGroup:$episodesReversed:$rowIdx:${row.first().index}" }) { _, rowEpisodes ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    rowEpisodes.forEach { ep ->
                        val isResume = canResume && ep.index == det.resumeEpisodeIndex
                        val highlighted = isResume || (!canResume && det.resumeEpisodeIndex > 0 && ep.index == det.resumeEpisodeIndex)
                        PhoneEpisodeTile(
                            episode = ep,
                            active = highlighted,
                            onClick = { vm.playFromDetail(ep.index, resume = isResume) },
                            modifier = Modifier.weight(1f),
                        )
                    }
                    repeat(5 - rowEpisodes.size) {
                        Spacer(Modifier.weight(1f))
                    }
                }
            }
        }
    }

    if (collectionRoute != null) {
        item("bili_collection") {
            BiliCollectionSection(collectionRoute, playingId = (det.card ?: card).id) { ep ->
                vm.playFromDetail(ep.index, resume = false, routeId = collectionRoute.id)
            }
        }
    }

    // 相关作品 horizontal LazyRow
    if (det.related.isNotEmpty()) {
        item("related") {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                DetailSectionHeader(
                    title = if (source == Mode.HONGGUO) "相关作品" else "相关推荐",
                    modifier = Modifier.padding(horizontal = 16.dp),
                )
                LazyRow(
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    contentPadding = PaddingValues(horizontal = 16.dp),
                ) {
                    itemsIndexed(det.related, key = { i, c -> "${c.source.id}:${c.id}:$i" }) { i, rel ->
                        val key = "related/${rel.id}/$i"
                        MediaCardView(
                            card = rel,
                            aspect = Aspect.PORTRAIT,
                            width = 108.dp,
                            onClick = { vm.openCard(rel, det.related) },
                            onLongClick = { vm.openCardMenu(rel, key, det.related, null) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun DetailSectionHeader(title: String, modifier: Modifier = Modifier) {
    Text(
        text = title,
        style = MaterialTheme.typography.titleMedium.copy(
            fontSize = 16.sp,
            fontWeight = FontWeight.SemiBold,
        ),
        color = MyDouyinColors.current.textPrimary,
        modifier = modifier,
    )
}

@Composable
private fun PhoneEpisodeTile(
    episode: Episode,
    active: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val shape = RoundedCornerShape(MyDouyinRadius.tile)
    val watched = episode.watched && !active
    val bg = when {
        active -> accent.copy(alpha = 0.24f)
        watched -> accent.copy(alpha = 0.10f)
        else -> Color(0x16FFFFFF)
    }
    val border = when {
        active -> accent.copy(alpha = 0.72f)
        watched -> accent.copy(alpha = 0.32f)
        else -> Color(0x1EFFFFFF)
    }
    val fullTitle = episode.title.ifEmpty { "第${episode.index + 1}集" }
    val compactLabel = compactEpisodeTileLabel(episode)
    Box(
        modifier = modifier
            .height(42.dp)
            .clip(shape)
            .background(bg)
            .border(1.dp, border, shape)
            .semantics {
                contentDescription = fullTitle
                selected = active
                if (episode.watched) stateDescription = WATCHED_LABEL
            }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 4.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = compactLabel,
            style = MaterialTheme.typography.labelMedium.copy(
                fontSize = 12.5.sp,
                fontWeight = if (active) FontWeight.Bold else FontWeight.Medium,
                fontFeatureSettings = "tnum",
            ),
            color = if (active || watched) accent else tokens.textPrimary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

private fun compactEpisodeTileLabel(ep: Episode): String {
    val raw = ep.title.trim()
    if (raw.isEmpty()) return "${ep.index + 1}"
    val stripped = raw
        .removePrefix("第")
        .removeSuffix("集")
        .removeSuffix("期")
        .trim()
    if (stripped.isNotEmpty() && stripped.all { it.isDigit() }) {
        return stripped
    }
    return raw
}

@Composable
private fun PhoneChapterRow(
    episode: Episode,
    active: Boolean,
    onClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val shape = RoundedCornerShape(MyDouyinRadius.tile)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp)
            .clip(shape)
            .background(if (active) accent.copy(alpha = 0.20f) else Color(0x14FFFFFF))
            .border(1.dp, if (active) accent.copy(alpha = 0.50f) else Color(0x18FFFFFF), shape)
            .semantics { selected = active }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = "${episode.index + 1}",
            style = MaterialTheme.typography.labelMedium.copy(
                fontSize = 12.5.sp,
                fontFeatureSettings = "tnum",
            ),
            color = if (active) accent else tokens.textTertiary,
            maxLines = 1,
        )
        Text(
            text = episode.title.ifEmpty { "第${episode.index + 1}章" },
            style = MaterialTheme.typography.bodyMedium.copy(
                fontSize = 14.sp,
                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
            ),
            color = tokens.textPrimary,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (active) {
            Text(
                text = "正在读",
                style = MaterialTheme.typography.labelSmall.copy(
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.SemiBold,
                ),
                color = accent,
                maxLines = 1,
                modifier = Modifier
                    .clip(CircleShape)
                    .background(accent.copy(alpha = 0.16f))
                    .padding(horizontal = 8.dp, vertical = 2.dp),
            )
        }
    }
}

/** Bili's 合集 route (#699): it gets its own section, so the 线路 chips and 选集 keep only the 分P. */
private fun biliCollectionRoute(card: MediaCard, det: Detail): Route? =
    det.routes.firstOrNull { it.id == "season" && it.episodes.size > 1 }?.takeIf { card.source == Mode.BILI }

/** 合集 · title · count, then every video in it, the one on this page marked and scrolled into view. */
@Composable
private fun BiliCollectionSection(route: Route, playingId: String, onPlay: (Episode) -> Unit) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val playing = route.episodes.indexOfFirst { it.id == playingId }
    val list = rememberLazyListState(initialFirstVisibleItemIndex = playing.coerceAtLeast(0))
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        val title = route.name.removePrefix("合集·").takeIf { it != route.name && it.isNotBlank() }
        DetailSectionHeader(
            listOfNotNull("合集", title, "共 ${route.episodes.size} 个").joinToString(" · "),
            Modifier.padding(horizontal = 16.dp),
        )
        LazyRow(state = list, horizontalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(horizontal = 16.dp)) {
            itemsIndexed(route.episodes, key = { i, ep -> "collection:${ep.id}:$i" }) { i, ep ->
                val here = i == playing
                val shape = RoundedCornerShape(MyDouyinRadius.tile)
                Column(
                    Modifier
                        .width(168.dp)
                        .clip(shape)
                        .background(if (here) accent.copy(alpha = 0.24f) else Color(0x16FFFFFF))
                        .border(1.dp, if (here) accent.copy(alpha = 0.72f) else Color(0x1EFFFFFF), shape)
                        .semantics { selected = here }
                        .clickable(role = Role.Button) { onPlay(ep) }
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        if (here) "${i + 1} · 正在看" else "${i + 1}",
                        style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.sp),
                        color = if (here) accent else tokens.textTertiary,
                    )
                    Text(
                        ep.title.ifEmpty { "第${i + 1}个" },
                        style = MaterialTheme.typography.bodySmall.copy(fontSize = 13.sp),
                        color = tokens.textPrimary,
                        maxLines = 2,
                        minLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}
