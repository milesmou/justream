package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.formatTime
import dev.margbug.mydouyin.tv.ui.sleepTimerSettingsSummary
import dev.margbug.mydouyin.tv.ui.designsystem.CinemaColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSlider
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import dev.margbug.mydouyin.tv.ui.theme.accentOf
import dev.margbug.mydouyin.tv.ui.theme.onAccentInkOf
import kotlinx.coroutines.delay

/**
 * Full-screen dark cinema audio player for Ximalaya on Android phones:
 * warm coral atmospheric wash into #15161C, minimize-to-orb top bar, 236dp square artwork,
 * live scrubber, 5-button transport row (-15s / prev / 64dp play-pause / next / +30s),
 * 4-pill utility bar, and inline PhoneBottomSheet episode picker.
 */
@Composable
internal fun PhoneAudioPlayerScreen(
    vm: AppViewModel,
    session: PlaySession,
) {
    val pb = vm.playback
    val modeInfo = vm.modeInfo(Mode.XIMALAYA)
    val accent = accentOf(Mode.XIMALAYA, modeInfo, darkTheme = true)
    val onAccent = onAccentInkOf(Mode.XIMALAYA, darkTheme = true)
    val baseBg = CinemaColors.surface // #15161C

    MyDouyinTvTheme(accent = accent, darkTheme = true, onAccent = onAccent) {
        val tokens = MyDouyinColors.current
        var showEpisodeSheet by remember { mutableStateOf(false) }

        var positionMs by remember(session.sessionId) { mutableLongStateOf(pb.positionMs()) }
        var durationMs by remember(session.sessionId) { mutableLongStateOf(pb.durationMs()) }
        var seekRevision by remember(session.sessionId) { mutableIntStateOf(0) }

        LaunchedEffect(session.sessionId, seekRevision) {
            while (true) {
                positionMs = pb.positionMs()
                durationMs = pb.durationMs()
                delay(250)
            }
        }

        val episodes = session.episodes
        val currentListPos = episodes.indexOfFirst { it.index == session.currentEpisodeIndex }
        val currentEp = episodes.getOrNull(currentListPos)
        val prevEp = if (currentListPos > 0) episodes[currentListPos - 1] else null
        val nextEp = if (currentListPos >= 0 && currentListPos < episodes.lastIndex) episodes[currentListPos + 1] else null

        val coverUrl = vm.sessionCoverUrl(session)
        val albumTitle = session.title.ifBlank { vm.playOrigin?.title.orEmpty() }.ifBlank { "喜马拉雅" }
        val episodeTitle = session.subtitle.ifBlank { currentEp?.title.orEmpty() }
            .takeIf { it != albumTitle }
            .orEmpty()
        val subtitleLine = listOf(session.author, episodeTitle)
            .filter { it.isNotBlank() }
            .joinToString(" · ")

        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(baseBg),
        ) {
            // Subtle warm coral top atmospheric gradient dissolving into #15161C
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(360.dp)
                    .background(
                        Brush.verticalGradient(
                            0.00f to accent.copy(alpha = 0.28f),
                            0.45f to accent.copy(alpha = 0.10f),
                            1.00f to baseBg,
                        ),
                    ),
            )

            BoxWithConstraints(
                modifier = Modifier
                    .fillMaxSize()
                    .statusBarsPadding()
                    .navigationBarsPadding(),
            ) {
                val artSize = minOf(236.dp, (maxWidth - 72.dp).coerceAtLeast(156.dp), (maxHeight * 0.34f).coerceAtLeast(156.dp))
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .verticalScroll(rememberScrollState())
                        .padding(horizontal = 20.dp, vertical = 10.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    // Top bar: minimize (ChevronDown), mode badge pill, close (Close)
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        PhoneIconButton(
                            icon = PhoneIcons.ChevronDown,
                            contentDescription = "收起播放",
                            onClick = vm::minimizeAudioPlayer,
                            size = 40.dp,
                            iconSize = 20.dp,
                            containerColor = Color(0x1EFFFFFF),
                            borderColor = Color(0x2BFFFFFF),
                            tint = Color.White,
                        )

                        Row(
                            modifier = Modifier
                                .weight(1f, fill = false)
                                .padding(horizontal = 10.dp)
                                .clip(CircleShape)
                                .background(Color(0x1AFFFFFF))
                                .border(1.dp, Color(0x28FFFFFF), CircleShape)
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(7.dp),
                        ) {
                            ModeIcon(
                                mode = Mode.XIMALAYA,
                                info = modeInfo,
                                apiBaseUrl = vm.client?.endpoint?.apiBaseUrl,
                                modifier = Modifier
                                    .size(18.dp)
                                    .clip(RoundedCornerShape(4.dp)),
                            )
                            Text(
                                text = "喜马拉雅 · 后台播放中",
                                style = MaterialTheme.typography.labelMedium.copy(
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.SemiBold,
                                ),
                                color = tokens.textPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }

                        PhoneIconButton(
                            icon = PhoneIcons.Close,
                            contentDescription = "关闭播放",
                            onClick = {
                                vm.stopBackgroundAudio()
                                if (vm.remote is RemoteState.LongPlayer) {
                                    vm.intent(UiIntent.ClosePlayer)
                                }
                            },
                            size = 40.dp,
                            iconSize = 18.dp,
                            containerColor = Color(0x1EFFFFFF),
                            borderColor = Color(0x2BFFFFFF),
                            tint = Color.White,
                        )
                    }

                    Spacer(Modifier.height(24.dp))

                    // Center stage: 236dp 1:1 rounded album artwork
                    val artShape = RoundedCornerShape(20.dp)
                    Box(
                        modifier = Modifier
                            .size(artSize)
                            .shadow(20.dp, artShape, ambientColor = Color.Black, spotColor = Color.Black)
                            .clip(artShape)
                            .background(
                                Brush.linearGradient(
                                    listOf(Color(0xFF3A1B14), Color(0xFF1A1214)),
                                ),
                            )
                            .border(1.dp, Color(0x30FFFFFF), artShape),
                        contentAlignment = Alignment.Center,
                    ) {
                        PhoneIcon(
                            icon = PhoneIcons.Headphones,
                            contentDescription = null,
                            modifier = Modifier.size(56.dp),
                            tint = accent.copy(alpha = 0.72f),
                        )
                        if (coverUrl.isNotBlank()) {
                            Cover(url = coverUrl, modifier = Modifier.fillMaxSize())
                        }
                    }

                    Spacer(Modifier.height(24.dp))

                    // Title & subtitle
                    Text(
                        text = albumTitle,
                        style = MaterialTheme.typography.titleLarge.copy(
                            fontSize = 20.sp,
                            lineHeight = 26.sp,
                            fontWeight = FontWeight.Bold,
                        ),
                        color = tokens.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 8.dp),
                    )

                    if (subtitleLine.isNotEmpty()) {
                        Spacer(Modifier.height(6.dp))
                        Text(
                            text = subtitleLine,
                            style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.5.sp),
                            color = tokens.textSecondary,
                            textAlign = TextAlign.Center,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 12.dp),
                        )
                    }

                    // Live buffering / error feedback
                    val errText = pb.error
                    if (errText != null) {
                        Spacer(Modifier.height(8.dp))
                        Text(
                            text = errText,
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 12.sp),
                            color = tokens.danger,
                            textAlign = TextAlign.Center,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    } else if (pb.buffering) {
                        Spacer(Modifier.height(8.dp))
                        Text(
                            text = "缓冲中…",
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 12.sp),
                            color = accent,
                        )
                    }

                    Spacer(Modifier.height(24.dp))

                    // Interactive scrubber + tabular mm:ss clocks
                    val fraction = if (durationMs > 0L) {
                        (positionMs.toFloat() / durationMs.toFloat()).coerceIn(0f, 1f)
                    } else {
                        0f
                    }
                    PhoneSlider(
                        value = fraction,
                        onValueChange = { nextFrac ->
                            if (durationMs > 0L) {
                                val target = (nextFrac * durationMs).toLong()
                                positionMs = target
                                pb.seekTo(target)
                                seekRevision++
                            }
                        },
                        accent = accent,
                        trackColor = Color(0x33FFFFFF),
                    )
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(top = 2.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(
                            text = formatTime(positionMs / 1000L),
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontSize = 12.sp,
                                fontWeight = FontWeight.Medium,
                                fontFeatureSettings = "tnum",
                            ),
                            color = tokens.textTertiary,
                        )
                        Text(
                            text = formatTime(durationMs / 1000L),
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontSize = 12.sp,
                                fontWeight = FontWeight.Medium,
                                fontFeatureSettings = "tnum",
                            ),
                            color = tokens.textTertiary,
                        )
                    }

                    Spacer(Modifier.height(20.dp))

                    // 5-button transport row: -15s / prev / 64dp Play-Pause / next / +30s
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceEvenly,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        AudioSeekTextButton(
                            label = "-15s",
                            contentDescription = "快退 15 秒",
                            onClick = {
                                pb.seekBy(-15)
                                positionMs = pb.positionMs()
                                seekRevision++
                            },
                        )

                        PhoneIconButton(
                            icon = PhoneIcons.SkipBack,
                            contentDescription = "上一期",
                            onClick = { prevEp?.let { vm.playEpisode(it.index) } },
                            size = 44.dp,
                            iconSize = 22.dp,
                            containerColor = Color.Transparent,
                            borderColor = Color.Transparent,
                            tint = if (prevEp != null) Color.White else Color(0x4DFFFFFF),
                        )

                        PhoneIconButton(
                            icon = if (pb.isPlaying) PhoneIcons.Pause else PhoneIcons.Play,
                            contentDescription = if (pb.isPlaying) "暂停" else "播放",
                            onClick = pb::togglePlayPause,
                            size = 64.dp,
                            iconSize = 28.dp,
                            containerColor = accent,
                            borderColor = Color.Transparent,
                            tint = onAccent,
                        )

                        PhoneIconButton(
                            icon = PhoneIcons.SkipForward,
                            contentDescription = "下一期",
                            onClick = { nextEp?.let { vm.playEpisode(it.index) } },
                            size = 44.dp,
                            iconSize = 22.dp,
                            containerColor = Color.Transparent,
                            borderColor = Color.Transparent,
                            tint = if (nextEp != null) Color.White else Color(0x4DFFFFFF),
                        )

                        AudioSeekTextButton(
                            label = "+30s",
                            contentDescription = "快进 30 秒",
                            onClick = {
                                pb.seekBy(30)
                                positionMs = pb.positionMs()
                                seekRevision++
                            },
                        )
                    }

                    Spacer(Modifier.height(28.dp))

                    // 4-pill utility row: Speed / Sleep timer / Episodes / Detail
                    val sleepState = vm.sleepTimer.state
                    val sleepSummary = sleepTimerSettingsSummary(sleepState)
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        AudioUtilityPill(
                            icon = PhoneIcons.Sliders,
                            label = "${pb.speed}x",
                            active = pb.speed != 1f,
                            accent = accent,
                            contentDescription = "播放倍速 ${pb.speed}x",
                            onClick = {
                                val speeds = PlaybackController.SPEEDS
                                val cur = speeds.indexOfFirst { it == pb.speed }
                                val next = speeds[(cur + 1) % speeds.size]
                                pb.setPlaybackSpeed(next)
                            },
                            modifier = Modifier.weight(1f),
                        )

                        AudioUtilityPill(
                            icon = PhoneIcons.Timer,
                            label = if (sleepState.isActive) sleepSummary else "定时",
                            active = sleepState.isActive,
                            accent = accent,
                            contentDescription = "定时关闭：$sleepSummary",
                            onClick = vm::openSleepTimerModal,
                            modifier = Modifier.weight(1f),
                        )

                        AudioUtilityPill(
                            icon = PhoneIcons.ListIcon,
                            label = "${episodes.size} 期",
                            active = showEpisodeSheet,
                            accent = accent,
                            contentDescription = "选集列表，共 ${episodes.size} 期",
                            onClick = {
                                if (episodes.isNotEmpty()) {
                                    showEpisodeSheet = true
                                } else {
                                    vm.showToast("当前没有可切换的选集")
                                }
                            },
                            modifier = Modifier.weight(1f),
                        )

                        AudioUtilityPill(
                            icon = PhoneIcons.ArrowUpRight,
                            label = "详情",
                            active = false,
                            accent = accent,
                            contentDescription = "查看专辑详情",
                            onClick = vm::openCurrentPlayerDetail,
                            modifier = Modifier.weight(1f),
                        )
                    }

                    Spacer(Modifier.height(12.dp))
                }
            }

            if (showEpisodeSheet) {
                AudioEpisodePickerSheet(
                    session = session,
                    episodes = episodes,
                    currentListPos = currentListPos,
                    accent = accent,
                    onSelectRoute = { routeId -> vm.switchRoute(routeId) },
                    onSelectEpisode = { ep ->
                        vm.playEpisode(ep.index)
                        showEpisodeSheet = false
                    },
                    onDismiss = { showEpisodeSheet = false },
                )
            }
        }
    }
}

@Composable
private fun AudioSeekTextButton(
    label: String,
    contentDescription: String,
    onClick: () -> Unit,
) {
    Box(
        modifier = Modifier
            .size(46.dp)
            .clip(CircleShape)
            .background(Color(0x16FFFFFF))
            .border(1.dp, Color(0x22FFFFFF), CircleShape)
            .semantics { this.contentDescription = contentDescription }
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium.copy(
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
                fontFeatureSettings = "tnum",
            ),
            color = Color.White,
            maxLines = 1,
        )
    }
}

@Composable
private fun AudioUtilityPill(
    icon: ImageVector,
    label: String,
    active: Boolean,
    accent: Color,
    contentDescription: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val tokens = MyDouyinColors.current
    val shape = RoundedCornerShape(MyDouyinRadius.control)
    val bg = if (active) accent.copy(alpha = 0.20f) else Color(0x16FFFFFF)
    val border = if (active) accent.copy(alpha = 0.50f) else Color(0x22FFFFFF)
    val fg = if (active) accent else tokens.textPrimary
    Column(
        modifier = modifier
            .clip(shape)
            .background(bg)
            .border(1.dp, border, shape)
            .semantics {
                this.contentDescription = contentDescription
                this.selected = active
            }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 6.dp, vertical = 10.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        PhoneIcon(icon = icon, contentDescription = null, modifier = Modifier.size(18.dp), tint = fg)
        Text(
            text = label,
            style = MaterialTheme.typography.labelSmall.copy(
                fontSize = 11.5.sp,
                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                fontFeatureSettings = "tnum",
            ),
            color = fg,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun AudioEpisodePickerSheet(
    session: PlaySession,
    episodes: List<Episode>,
    currentListPos: Int,
    accent: Color,
    onSelectRoute: (String) -> Unit,
    onSelectEpisode: (Episode) -> Unit,
    onDismiss: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val listState = rememberLazyListState(
        initialFirstVisibleItemIndex = currentListPos.coerceIn(0, (episodes.size - 1).coerceAtLeast(0)),
    )
    PhoneBottomSheet(
        onDismiss = onDismiss,
        containerColor = CinemaColors.surface,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = "选集 · 共 ${episodes.size} 期",
                style = MaterialTheme.typography.titleMedium.copy(
                    fontSize = 16.sp,
                    fontWeight = FontWeight.SemiBold,
                    fontFeatureSettings = "tnum",
                ),
                color = tokens.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            PhoneIconButton(
                icon = PhoneIcons.Close,
                contentDescription = "关闭选集",
                onClick = onDismiss,
                size = 32.dp,
                iconSize = 16.dp,
                containerColor = tokens.surfaceElevated,
                borderColor = tokens.hairline,
                tint = tokens.textPrimary,
            )
        }

        if (session.routes.size > 1) {
            LazyRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 6.dp),
            ) {
                itemsIndexed(session.routes, key = { i, r -> "${r.id}:$i" }) { _, route ->
                    PhoneChip(
                        label = route.name.ifEmpty { route.id },
                        selected = route.active,
                        onClick = { onSelectRoute(route.id) },
                        accent = accent,
                    )
                }
            }
        }

        PhoneHairlineDivider(Modifier)

        LazyColumn(
            state = listState,
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 420.dp),
            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            itemsIndexed(episodes, key = { i, ep -> "${ep.index}:${ep.id}:$i" }) { _, ep ->
                val isCurrent = ep.index == session.currentEpisodeIndex
                val shape = RoundedCornerShape(MyDouyinRadius.tile)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(shape)
                        .background(if (isCurrent) accent.copy(alpha = 0.20f) else Color(0x12FFFFFF))
                        .border(1.dp, if (isCurrent) accent.copy(alpha = 0.50f) else Color(0x18FFFFFF), shape)
                        .semantics { selected = isCurrent }
                        .clickable(role = Role.Button) { onSelectEpisode(ep) }
                        .padding(horizontal = 12.dp, vertical = 11.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Text(
                        text = "${ep.index + 1}",
                        style = MaterialTheme.typography.labelMedium.copy(
                            fontSize = 12.5.sp,
                            fontFeatureSettings = "tnum",
                        ),
                        color = if (isCurrent) accent else tokens.textTertiary,
                        maxLines = 1,
                    )
                    Text(
                        text = ep.title.ifEmpty { "第 ${ep.index + 1} 期" },
                        style = MaterialTheme.typography.bodyMedium.copy(
                            fontSize = 14.sp,
                            fontWeight = if (isCurrent) FontWeight.SemiBold else FontWeight.Normal,
                        ),
                        color = if (isCurrent) Color.White else tokens.textPrimary,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    if (isCurrent) {
                        Text(
                            text = "播放中",
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontSize = 11.sp,
                                fontWeight = FontWeight.SemiBold,
                            ),
                            color = accent,
                            maxLines = 1,
                        )
                    } else if (ep.durationSec > 0) {
                        Text(
                            text = formatTime(ep.durationSec.toLong()),
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontSize = 11.5.sp,
                                fontFeatureSettings = "tnum",
                            ),
                            color = tokens.textTertiary,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}
