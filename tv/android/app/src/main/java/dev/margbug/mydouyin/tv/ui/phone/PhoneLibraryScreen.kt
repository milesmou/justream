package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.cardMeta
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.SourcesPane
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSearchBar
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSegmentedControl
import dev.margbug.mydouyin.tv.ui.designsystem.modeAccentFor
import dev.margbug.mydouyin.tv.ui.formatTime

private enum class PhoneLibraryTab(val label: String) {
    HISTORY("继续观看"),
    COLLECTIONS("收藏追剧"),
    BOOKSHELF("书架订阅"),
    SOURCES("影视源"),
}

private data class LibraryQuickEntry(
    val mode: Mode,
    val title: String,
    val subtitle: String,
)

private val CollectionEntries = listOf(
    LibraryQuickEntry(
        mode = Mode.HONGGUO,
        title = "红果追剧",
        subtitle = "短剧追剧记录、收藏与上线预约",
    ),
    LibraryQuickEntry(
        mode = Mode.BILI,
        title = "B 站收藏与动态",
        subtitle = "收藏夹、追番追剧与关注 UP 主动态",
    ),
    LibraryQuickEntry(
        mode = Mode.RENREN,
        title = "人人追剧",
        subtitle = "剧集追更与我的片单",
    ),
)

private val BookshelfEntries = listOf(
    LibraryQuickEntry(
        mode = Mode.FANQIE,
        title = "番茄云书架",
        subtitle = "小说书架、漫画收藏与云端阅读进度",
    ),
    LibraryQuickEntry(
        mode = Mode.XIMALAYA,
        title = "喜马拉雅订阅",
        subtitle = "有声书订阅专辑与后台收听进度",
    ),
)

@Composable
internal fun PhoneLibraryScreen(vm: AppViewModel) {
    val tokens = MyDouyinColors.current
    var selectedTab by rememberSaveable { mutableStateOf(PhoneLibraryTab.HISTORY) }
    var query by rememberSaveable { mutableStateOf("") }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .imePadding(),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(tokens.canvas)
                .padding(horizontal = 16.dp)
                .padding(top = 8.dp, bottom = 12.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = "片库",
                    style = MaterialTheme.typography.headlineSmall.copy(
                        fontSize = 24.sp,
                        fontWeight = FontWeight.Bold,
                    ),
                    color = tokens.textPrimary,
                    maxLines = 1,
                )
                Row(
                    modifier = Modifier
                        .clip(CircleShape)
                        .background(tokens.surfaceElevated)
                        .padding(horizontal = 9.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(6.dp)
                            .clip(CircleShape)
                            .background(tokens.positive),
                    )
                    Text(
                        text = "七端同步",
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontSize = 11.5.sp,
                            fontWeight = FontWeight.Medium,
                        ),
                        color = tokens.textSecondary,
                        maxLines = 1,
                    )
                }
            }

            PhoneSearchBar(
                value = query,
                onValueChange = { query = it },
                placeholder = "搜索片库：片名、作者、来源",
                modifier = Modifier.fillMaxWidth(),
            )

            PhoneSegmentedControl(
                items = PhoneLibraryTab.entries,
                selected = selectedTab,
                label = { it.label },
                onSelect = { selectedTab = it },
                modifier = Modifier.fillMaxWidth(),
            )
        }

        PhoneHairlineDivider(Modifier)

        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
        ) {
            when (selectedTab) {
                PhoneLibraryTab.HISTORY -> LibraryHistoryTab(vm = vm, query = query)
                PhoneLibraryTab.COLLECTIONS -> LibraryQuickAccessTab(
                    vm = vm,
                    sectionTitle = "收藏与追剧",
                    entries = CollectionEntries,
                    query = query,
                )
                PhoneLibraryTab.BOOKSHELF -> LibraryQuickAccessTab(
                    vm = vm,
                    sectionTitle = "书架与听书订阅",
                    entries = BookshelfEntries,
                    query = query,
                )
                PhoneLibraryTab.SOURCES -> LibrarySourcesTab(vm = vm)
            }
        }
    }
}

@Composable
private fun LibraryHistoryTab(
    vm: AppViewModel,
    query: String,
) {
    val tokens = MyDouyinColors.current
    val trimmed = query.trim()

    when (val h = vm.history) {
        Load.Loading -> StatusMessage("加载中…")
        is Load.Failed -> ErrorPane(vm, h.error, retry = vm::refreshHistory)
        is Load.Ready -> {
            if (h.value.isEmpty()) {
                StatusMessage("还没有观看记录")
                return
            }
            val filtered = if (trimmed.isEmpty()) {
                h.value
            } else {
                h.value.filter { card ->
                    val sourceLabel = vm.modeInfo(card.source).label
                    card.title.contains(trimmed, ignoreCase = true) ||
                        card.subtitle.contains(trimmed, ignoreCase = true) ||
                        card.author.contains(trimmed, ignoreCase = true) ||
                        sourceLabel.contains(trimmed, ignoreCase = true) ||
                        card.source.id.contains(trimmed, ignoreCase = true)
                }
            }
            if (filtered.isEmpty()) {
                StatusMessage("片库里没有「$trimmed」")
                return
            }
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(
                    start = 16.dp,
                    end = 16.dp,
                    top = 12.dp,
                    bottom = PhoneDockBottomClearance,
                ),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                item(key = "history-meta") {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 4.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = "共 ${filtered.size} 条记录",
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 12.sp),
                            color = tokens.textTertiary,
                        )
                        Text(
                            text = "长按卡片可删除",
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 12.sp),
                            color = tokens.textTertiary,
                        )
                    }
                }
                itemsIndexed(filtered, key = { i, c -> "${c.source.id}:${c.id}:$i" }) { i, card ->
                    val focusKey = "history/${card.source.id}/${card.id}/$i"
                    LibraryHistoryRow(
                        vm = vm,
                        card = card,
                        onClick = { vm.openCard(card) },
                        onLongClick = { vm.openCardMenu(card, focusKey, h.value, null) },
                    )
                }
            }
        }
    }
}

@Composable
private fun LibraryHistoryRow(
    vm: AppViewModel,
    card: MediaCard,
    onClick: () -> Unit,
    onLongClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val modeInfo = vm.modeInfo(card.source)
    val apiBaseUrl = vm.client?.endpoint?.apiBaseUrl
    val modeAccent = modeAccentFor(card.source, modeInfo, tokens.isDark)
    val progress = if (card.progressSec > 0 && card.durationSec > 0) {
        (card.progressSec.toFloat() / card.durationSec.toFloat()).coerceIn(0.02f, 1f)
    } else {
        0f
    }
    val subtitle = cardMeta(card)
    val progressLabel = buildString {
        if (card.progressSec > 0) {
            val verb = when (card.source) {
                Mode.XIMALAYA -> "听到"
                Mode.FANQIE -> "读到"
                else -> "看到"
            }
            append("$verb ${formatTime(card.progressSec.toLong())}")
        }
        if (card.episode > 0 && card.totalEpisodes > 0) {
            if (isNotEmpty()) append(" · ")
            append("第 ${card.episode}/${card.totalEpisodes} 集")
        } else if (card.badge.isNotEmpty() && isEmpty()) {
            append(card.badge)
        }
    }

    PhoneCard(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(MyDouyinRadius.card),
        onClick = onClick,
        onLongClick = onLongClick,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(10.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                modifier = Modifier
                    .size(width = 116.dp, height = 68.dp)
                    .clip(RoundedCornerShape(MyDouyinRadius.tile)),
            ) {
                Cover(
                    url = LocalCoverUrl.current(card),
                    modifier = Modifier.fillMaxSize(),
                )
                Row(
                    modifier = Modifier
                        .align(Alignment.TopStart)
                        .padding(5.dp)
                        .clip(RoundedCornerShape(MyDouyinRadius.badge))
                        .background(Color(0xB3000000))
                        .padding(horizontal = 5.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    ModeIcon(
                        mode = card.source,
                        info = modeInfo,
                        apiBaseUrl = apiBaseUrl,
                        modifier = Modifier
                            .size(12.dp)
                            .clip(RoundedCornerShape(3.dp)),
                    )
                    Text(
                        text = card.badge.ifBlank { modeInfo.label },
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontSize = 10.sp,
                            fontWeight = FontWeight.Medium,
                        ),
                        color = Color.White,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (progress > 0f) {
                    Box(
                        modifier = Modifier
                            .align(Alignment.BottomStart)
                            .fillMaxWidth()
                            .height(3.dp)
                            .background(Color(0x66FFFFFF)),
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth(progress)
                                .fillMaxHeight()
                                .background(modeAccent),
                        )
                    }
                }
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = card.title.ifBlank { modeInfo.label },
                    style = MaterialTheme.typography.titleSmall.copy(
                        fontSize = 14.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        lineHeight = 19.sp,
                    ),
                    color = tokens.textPrimary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                if (subtitle.isNotEmpty()) {
                    Text(
                        text = subtitle,
                        style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                        color = tokens.textSecondary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (progressLabel.isNotEmpty()) {
                    Text(
                        text = progressLabel,
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontSize = 11.5.sp,
                            fontWeight = FontWeight.Medium,
                        ),
                        color = if (progress > 0f) modeAccent else tokens.textTertiary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

@Composable
private fun LibraryQuickAccessTab(
    vm: AppViewModel,
    sectionTitle: String,
    entries: List<LibraryQuickEntry>,
    query: String,
) {
    val tokens = MyDouyinColors.current
    val trimmed = query.trim()
    val apiBaseUrl = vm.client?.endpoint?.apiBaseUrl
    val filtered = if (trimmed.isEmpty()) {
        entries
    } else {
        entries.filter { entry ->
            val info = vm.modeInfo(entry.mode)
            entry.title.contains(trimmed, ignoreCase = true) ||
                entry.subtitle.contains(trimmed, ignoreCase = true) ||
                info.label.contains(trimmed, ignoreCase = true)
        }
    }

    if (filtered.isEmpty()) {
        StatusMessage("片库里没有「$trimmed」")
        return
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(
            start = 16.dp,
            end = 16.dp,
            top = 12.dp,
            bottom = PhoneDockBottomClearance,
        ),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "quick-group-$sectionTitle") {
            PhoneSectionGroup(title = sectionTitle) {
                filtered.forEachIndexed { index, entry ->
                    val info = vm.modeInfo(entry.mode)
                    val signedIn = vm.isSignedIn(entry.mode)
                    val account = vm.accountName(entry.mode)
                    val hidden = entry.mode in vm.hiddenModes
                    val statusLabel = when {
                        hidden -> "已隐藏"
                        signedIn && account.isNotBlank() -> account
                        signedIn -> "已登录"
                        info.needsLogin -> "未登录"
                        else -> "免登录"
                    }
                    val statusColor = when {
                        hidden -> tokens.textTertiary
                        signedIn -> tokens.positive
                        info.needsLogin -> tokens.warning
                        else -> tokens.textSecondary
                    }

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable(role = Role.Button) {
                                if (hidden) {
                                    vm.showToast("${info.label} 已在设置中隐藏")
                                } else {
                                    vm.chooseMode(entry.mode)
                                    vm.showPage(Page.FEED)
                                }
                            }
                            .padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Box(
                            modifier = Modifier
                                .size(40.dp)
                                .clip(RoundedCornerShape(MyDouyinRadius.tile))
                                .background(tokens.surfaceElevated),
                            contentAlignment = Alignment.Center,
                        ) {
                            ModeIcon(
                                mode = entry.mode,
                                info = info,
                                apiBaseUrl = apiBaseUrl,
                                modifier = Modifier
                                    .size(34.dp)
                                    .clip(RoundedCornerShape(8.dp)),
                            )
                        }

                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = entry.title,
                                style = MaterialTheme.typography.titleSmall.copy(
                                    fontSize = 15.sp,
                                    fontWeight = FontWeight.SemiBold,
                                ),
                                color = tokens.textPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                text = entry.subtitle,
                                style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                                color = tokens.textSecondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }

                        Box(
                            modifier = Modifier
                                .widthIn(max = 96.dp)
                                .clip(CircleShape)
                                .background(statusColor.copy(alpha = if (tokens.isDark) 0.18f else 0.12f))
                                .padding(horizontal = 8.dp, vertical = 3.dp),
                        ) {
                            Text(
                                text = statusLabel,
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontSize = 11.sp,
                                    fontWeight = FontWeight.Medium,
                                ),
                                color = statusColor,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }

                        PhoneIcon(
                            icon = PhoneIcons.ChevronRight,
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                            tint = tokens.textTertiary,
                        )
                    }

                    if (index < filtered.lastIndex) {
                        PhoneHairlineDivider(Modifier.padding(start = 66.dp))
                    }
                }
            }
        }
    }
}

@Composable
private fun LibrarySourcesTab(vm: AppViewModel) {
    LaunchedEffect(Unit) { vm.refreshSources() }
    Box(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp),
    ) {
        SourcesPane(vm)
    }
}
