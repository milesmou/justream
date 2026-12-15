package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.LocalCompactTouch
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.modeAccentFor
import dev.margbug.mydouyin.tv.ui.modeSupportsSearch
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive

internal val PhoneDockBottomClearance = 104.dp

@Composable
internal fun PhoneShell(
    vm: AppViewModel,
    content: @Composable () -> Unit,
) {
    val tokens = MyDouyinColors.current
    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(tokens.canvas),
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding(),
        ) {
            if (vm.page == Page.FEED) {
                PhoneBrowseHeader(vm)
            }
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
            ) {
                // Always composed, so switching pages keeps ContentPane's saved feed scroll positions.
                PhoneFeedGestures(
                    enabled = vm.page == Page.FEED,
                    refreshing = vm.page == Page.FEED && vm.browseRefreshing,
                    onRefresh = vm::refreshCurrentBrowseList,
                    onSwipeTab = { vm.stepChannel(it) },
                ) {
                    CompositionLocalProvider(LocalCompactTouch provides true, content = content)
                }
            }
        }

        // Subtle bottom gradient veil extending through the navigation bar inset so scrolled feeds fade cleanly behind the dock.
        Box(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .fillMaxWidth()
                .background(
                    Brush.verticalGradient(
                        colors = listOf(
                            Color.Transparent,
                            tokens.canvas.copy(alpha = 0.72f),
                            tokens.canvas.copy(alpha = 0.96f),
                        ),
                    ),
                )
                .navigationBarsPadding()
                .height(84.dp),
        )

        PhoneFloatingDock(
            vm = vm,
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .navigationBarsPadding()
                .padding(horizontal = 14.dp, vertical = 8.dp),
        )

        vm.dm?.let { PhoneDmScreen(vm, it) }
    }
}

@Composable
private fun PhoneBrowseHeader(vm: AppViewModel) {
    val tokens = MyDouyinColors.current
    val info = vm.modeInfo()
    val accent = LocalAccent.current
    val channels = vm.channels.valueOrNull.orEmpty()
    val apiBaseUrl = vm.client?.endpoint?.apiBaseUrl

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(tokens.headerFrosted),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(52.dp)
                .padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            PhoneModePill(
                mode = vm.mode,
                label = info.label,
                apiBaseUrl = apiBaseUrl,
                info = info,
                accent = accent,
                onClick = { vm.intent(UiIntent.OpenModePicker) },
            )

            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxHeight(),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (channels.size > 1) {
                    val listState = rememberLazyListState()
                    LaunchedEffect(vm.mode, vm.channelId, channels) {
                        val index = channels.indexOfFirst { it.id == vm.channelId }
                        val layout = listState.layoutInfo
                        val item = layout.visibleItemsInfo.firstOrNull { it.index == index }
                        if (index >= 0 && (item == null || item.offset < 0 || item.offset + item.size > layout.viewportEndOffset)) {
                            listState.scrollToItem(index)
                        }
                    }
                    LazyRow(
                        state = listState,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        itemsIndexed(channels, key = { i, tab -> "${tab.id}:$i" }) { _, tab ->
                            val active = vm.channelId == tab.id
                            Column(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(10.dp))
                                    .semantics { selected = active }
                                    .clickable(role = Role.Tab) { vm.selectChannel(tab) }
                                    .padding(horizontal = 8.dp, vertical = 6.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.Center,
                            ) {
                                Text(
                                    text = tab.title,
                                    style = MaterialTheme.typography.labelLarge.copy(
                                        fontSize = 14.sp,
                                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                                    ),
                                    color = if (active) tokens.textPrimary else tokens.textSecondary,
                                    maxLines = 1,
                                )
                                Spacer(Modifier.height(3.dp))
                                Box(
                                    modifier = Modifier
                                        .size(width = 18.dp, height = 2.5.dp)
                                        .clip(CircleShape)
                                        .background(if (active) accent else Color.Transparent),
                                )
                            }
                        }
                    }
                }
            }

            Row(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (vm.mode == Mode.HONGGUO) {
                    val target = if (vm.hongguoList) "网格" else "列表"
                    Box(
                        modifier = Modifier
                            .height(34.dp)
                            .clip(CircleShape)
                            .background(tokens.surface)
                            .border(1.dp, tokens.hairline, CircleShape)
                            .semantics { contentDescription = "切换到$target" }
                            .clickable(role = Role.Button, onClick = vm::toggleHongguoLayout)
                            .padding(horizontal = 10.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = target,
                            style = MaterialTheme.typography.labelMedium.copy(
                                fontSize = 12.sp,
                                fontWeight = FontWeight.SemiBold,
                            ),
                            color = tokens.textPrimary,
                            maxLines = 1,
                        )
                    }
                }
                if (vm.mode == Mode.DOUYIN) {
                    PhoneIconButton(
                        icon = PhoneIcons.Message,
                        contentDescription = "私信",
                        onClick = vm::openDms,
                        size = 34.dp,
                        iconSize = 16.dp,
                    )
                }
                PhoneIconButton(
                    icon = PhoneIcons.Refresh,
                    contentDescription = "刷新",
                    onClick = vm::refreshCurrentBrowseList,
                    size = 34.dp,
                    iconSize = 16.dp,
                )
                PhoneIconButton(
                    icon = PhoneIcons.Search,
                    contentDescription = "搜索",
                    onClick = {
                        if (modeSupportsSearch(vm.mode, info)) vm.openModeSearch() else vm.openGlobalSearch()
                    },
                    size = 34.dp,
                    iconSize = 16.dp,
                )
            }
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.hairline),
        )
    }
}

@Composable
private fun PhoneModePill(
    mode: Mode,
    label: String,
    apiBaseUrl: String?,
    info: ModeInfo,
    accent: Color,
    onClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    Row(
        modifier = Modifier
            .height(36.dp)
            .clip(CircleShape)
            .background(tokens.surface)
            .border(1.dp, tokens.hairline, CircleShape)
            .semantics { contentDescription = "切换平台，当前$label" }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(start = 7.dp, end = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        ModeIcon(
            mode = mode,
            info = info,
            apiBaseUrl = apiBaseUrl,
            modifier = Modifier
                .size(22.dp)
                .clip(RoundedCornerShape(6.dp)),
        )
        Text(
            text = label,
            style = MaterialTheme.typography.labelLarge.copy(
                fontSize = 13.5.sp,
                fontWeight = FontWeight.SemiBold,
            ),
            color = tokens.textPrimary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 84.dp),
        )
        Box(
            modifier = Modifier
                .size(5.dp)
                .clip(CircleShape)
                .background(accent),
        )
        PhoneIcon(
            icon = PhoneIcons.ChevronDown,
            contentDescription = null,
            modifier = Modifier.size(14.dp),
            tint = tokens.textSecondary,
        )
    }
}

private enum class DockTab(
    val label: String,
    val page: Page,
    val icon: ImageVector,
) {
    DISCOVER("发现", Page.FEED, PhoneIcons.Discover),
    SEARCH("搜索", Page.SEARCH, PhoneIcons.Search),
    LIBRARY("片库", Page.HISTORY, PhoneIcons.Library),
    SETTINGS("设置", Page.SETTINGS, PhoneIcons.Settings),
}

@Composable
private fun PhoneFloatingDock(
    vm: AppViewModel,
    modifier: Modifier = Modifier,
) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val dockShape = RoundedCornerShape(MyDouyinRadius.dock)
    val shadowTint = if (tokens.isDark) Color(0xA6000000) else tokens.cardShadow
    val audioSession = vm.playback.session
    val showAudioOrb = vm.hasMinimizedAudio && audioSession != null

    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(62.dp)
            .shadow(
                elevation = 10.dp,
                shape = dockShape,
                ambientColor = shadowTint,
                spotColor = shadowTint,
            )
            .clip(dockShape)
            .background(tokens.dockSurface)
            .border(1.dp, tokens.dockBorder, dockShape)
            .pointerInput(Unit) { detectTapGestures {} },
    ) {
        // Subtle specular top edge sheen matching frosted iOS glass dock.
        Box(
            modifier = Modifier
                .align(Alignment.TopCenter)
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.dockTopSpecular.copy(alpha = if (tokens.isDark) 0.25f else 0.70f)),
        )

        Row(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = 6.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Row(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxHeight(),
                horizontalArrangement = Arrangement.spacedBy(2.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                DockTab.entries.forEach { tab ->
                    val active = when (tab) {
                        DockTab.DISCOVER -> vm.page == Page.FEED
                        DockTab.SEARCH -> vm.page == Page.SEARCH
                        DockTab.LIBRARY -> vm.page == Page.HISTORY
                        DockTab.SETTINGS -> vm.page == Page.SETTINGS || vm.page == Page.COMPANION
                    }
                    DockTabItem(
                        tab = tab,
                        active = active,
                        accent = accent,
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight(),
                        onClick = {
                            when (tab) {
                                DockTab.DISCOVER -> vm.showPage(Page.FEED)
                                DockTab.SEARCH -> {
                                    if (vm.page == Page.SEARCH) {
                                        vm.showPage(Page.SEARCH)
                                    } else {
                                        val info = vm.modeInfo()
                                        if (modeSupportsSearch(vm.mode, info)) {
                                            vm.openModeSearch()
                                        } else {
                                            vm.openGlobalSearch()
                                        }
                                    }
                                }
                                DockTab.LIBRARY -> vm.showPage(Page.HISTORY)
                                DockTab.SETTINGS -> vm.showPage(Page.SETTINGS)
                            }
                        },
                    )
                }
            }

            if (audioSession != null && vm.hasMinimizedAudio) {
                Spacer(Modifier.width(4.dp))
                Box(
                    modifier = Modifier
                        .width(1.dp)
                        .height(26.dp)
                        .background(tokens.hairlineStrong),
                )
                Spacer(Modifier.width(8.dp))
                DockAudioControls(
                    vm = vm,
                    session = audioSession,
                )
            }
        }
    }
}

@Composable
private fun DockTabItem(
    tab: DockTab,
    active: Boolean,
    accent: Color,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val capsuleShape = RoundedCornerShape(26.dp)
    val bgColor by animateColorAsState(
        targetValue = if (active) tokens.dockHighlight else Color.Transparent,
        animationSpec = tween(160),
        label = "dockTabBg",
    )
    val contentColor by animateColorAsState(
        targetValue = if (active) accent else tokens.textSecondary,
        animationSpec = tween(160),
        label = "dockTabFg",
    )
    Column(
        modifier = modifier
            .clip(capsuleShape)
            .background(bgColor)
            .semantics {
                selected = active
            }
            .clickable(role = Role.Tab, onClick = onClick),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        PhoneIcon(
            icon = tab.icon,
            contentDescription = null,
            modifier = Modifier.size(20.dp),
            tint = contentColor,
        )
        Spacer(Modifier.height(2.dp))
        Text(
            text = tab.label,
            style = MaterialTheme.typography.labelSmall.copy(
                fontSize = 10.5.sp,
                lineHeight = 12.sp,
                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
            ),
            color = contentColor,
            maxLines = 1,
        )
    }
}

@Composable
private fun DockAudioControls(
    vm: AppViewModel,
    session: PlaySession,
) {
    val tokens = MyDouyinColors.current
    val audioAccent = modeAccentFor(Mode.XIMALAYA, null, tokens.isDark)
    val playing = vm.playback.isPlaying
    var progress by remember(session.sessionId) { mutableFloatStateOf(0.04f) }

    LaunchedEffect(session.sessionId, playing) {
        fun sampleProgress(): Float {
            val dur = vm.playback.durationMs()
            val pos = vm.playback.positionMs()
            return if (dur > 0L) (pos.toFloat() / dur.toFloat()).coerceIn(0.04f, 1f) else 0.04f
        }
        progress = sampleProgress()
        while (isActive && playing) {
            delay(1_000)
            progress = sampleProgress()
        }
    }

    val trackColor = if (tokens.isDark) Color(0x29FFFFFF) else Color(0x1A000000)
    val directCover = LocalCoverUrl.current(
        MediaCard(
            source = session.source,
            id = session.id,
            title = session.title,
            cover = session.cover,
        ),
    )
    val coverUrl = directCover.ifBlank { vm.sessionCoverUrl(session) }

    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
        modifier = Modifier.padding(end = 2.dp),
    ) {
        Box(
            modifier = Modifier
                .size(40.dp)
                .clip(CircleShape)
                .semantics {
                    contentDescription = "展开播放器：${session.title.ifBlank { "后台听书" }}，长按关闭"
                }
                .combinedClickable(
                    role = Role.Button,
                    onClick = vm::reopenAudioPlayer,
                    onLongClick = vm::stopBackgroundAudio,
                ),
            contentAlignment = Alignment.Center,
        ) {
            Canvas(modifier = Modifier.fillMaxSize()) {
                val strokePx = 2.2.dp.toPx()
                val inset = strokePx / 2f
                val arcSize = Size(size.width - strokePx, size.height - strokePx)
                val topLeft = Offset(inset, inset)
                val stroke = Stroke(width = strokePx, cap = StrokeCap.Round)
                drawArc(
                    color = trackColor,
                    startAngle = -90f,
                    sweepAngle = 360f,
                    useCenter = false,
                    topLeft = topLeft,
                    size = arcSize,
                    style = stroke,
                )
                drawArc(
                    color = audioAccent,
                    startAngle = -90f,
                    sweepAngle = 360f * progress,
                    useCenter = false,
                    topLeft = topLeft,
                    size = arcSize,
                    style = stroke,
                )
            }
            Cover(
                url = coverUrl,
                modifier = Modifier
                    .size(32.dp)
                    .clip(CircleShape),
            )
        }

        Box(
            modifier = Modifier
                .size(34.dp)
                .clip(CircleShape)
                .background(audioAccent.copy(alpha = if (tokens.isDark) 0.22f else 0.14f))
                .semantics { contentDescription = if (playing) "暂停播放" else "继续播放" }
                .clickable(role = Role.Button) { vm.playback.togglePlayPause() },
            contentAlignment = Alignment.Center,
        ) {
            PhoneIcon(
                icon = if (playing) PhoneIcons.Pause else PhoneIcons.Play,
                contentDescription = null,
                modifier = Modifier.size(16.dp),
                tint = audioAccent,
            )
        }
    }
}
