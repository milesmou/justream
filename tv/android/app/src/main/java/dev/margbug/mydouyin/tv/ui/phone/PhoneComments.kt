package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.overVideoSheetColor
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import java.util.Calendar
import java.util.Locale
import kotlinx.coroutines.flow.distinctUntilChanged

internal fun compactCount(count: Long): String = when {
    count >= 100_000_000L -> String.format(Locale.US, "%.1f亿", count / 100_000_000.0).replace(".0亿", "亿")
    count >= 10_000L -> String.format(Locale.US, "%.1f万", count / 10_000.0).replace(".0万", "万")
    else -> count.toString()
}

/**
 * Formats a Go core timestamp ("2026-12-13 10:52") into a compact comment time
 * ("今天 10:52", "昨天 10:52", "11-05", or "2025-11-05"); passes through already-relative text.
 */
internal fun commentTimeLabel(raw: String, nowMs: Long = System.currentTimeMillis()): String {
    val trimmed = raw.trim()
    if (trimmed.length < 10) return trimmed
    val parts = trimmed.substring(0, 10).split('-')
    if (parts.size != 3) return trimmed
    val year = parts[0].toIntOrNull() ?: return trimmed
    val month = parts[1].toIntOrNull() ?: return trimmed
    val day = parts[2].toIntOrNull() ?: return trimmed
    if (month !in 1..12 || day !in 1..31) return trimmed
    val timeSuffix = if (trimmed.length >= 16) trimmed.substring(11, 16) else ""
    val now = Calendar.getInstance().apply { timeInMillis = nowMs }
    val curYear = now.get(Calendar.YEAR)
    val curDay = now.get(Calendar.DAY_OF_YEAR)
    val target = Calendar.getInstance().apply {
        set(year, month - 1, day, 0, 0, 0)
        set(Calendar.MILLISECOND, 0)
    }
    if (year == curYear && target.get(Calendar.DAY_OF_YEAR) == curDay) {
        return if (timeSuffix.isEmpty()) "今天" else "今天 $timeSuffix"
    }
    val yesterday = (now.clone() as Calendar).apply { add(Calendar.DAY_OF_YEAR, -1) }
    if (year == yesterday.get(Calendar.YEAR) && target.get(Calendar.DAY_OF_YEAR) == yesterday.get(Calendar.DAY_OF_YEAR)) {
        return if (timeSuffix.isEmpty()) "昨天" else "昨天 $timeSuffix"
    }
    return if (year == curYear) {
        String.format(Locale.US, "%02d-%02d", month, day)
    } else {
        String.format(Locale.US, "%04d-%02d-%02d", year, month, day)
    }
}

/** Read-only hot comments bottom sheet for short feed, detail page, and fullscreen long player. */
@Composable
internal fun PhoneCommentsSheet(
    controller: CommentsController,
    core: CoreClient?,
    onDismiss: () -> Unit,
) {
    PhoneBottomSheet(onDismiss = onDismiss, containerColor = overVideoSheetColor()) {
        ReadOnlyCommentsBody(
            controller = controller,
            core = core,
            onClose = onDismiss,
            inline = false,
            modifier = Modifier.fillMaxWidth().heightIn(min = 300.dp, max = 560.dp),
        )
    }
}

/** Read-only hot comments tab embedded under the long player. */
@Composable
internal fun PhoneCommentsInlineContent(
    controller: CommentsController,
    core: CoreClient?,
    modifier: Modifier = Modifier,
) {
    ReadOnlyCommentsBody(
        controller = controller,
        core = core,
        onClose = null,
        inline = true,
        modifier = modifier,
    )
}

@Composable
private fun ReadOnlyCommentsBody(
    controller: CommentsController,
    core: CoreClient?,
    onClose: (() -> Unit)?,
    inline: Boolean,
    modifier: Modifier,
) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val listState = rememberLazyListState()
    val thread = controller.thread
    val items = controller.displayed

    LaunchedEffect(controller, controller.activeScope) { controller.ensureLoaded() }
    LaunchedEffect(listState, controller.activeScope, thread.hasMore, items.size) {
        if (!thread.hasMore) return@LaunchedEffect
        snapshotFlow {
            val last = listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1
            last >= items.lastIndex - 3
        }.distinctUntilChanged().collect { nearEnd ->
            if (nearEnd) controller.loadMore()
        }
    }

    Column(modifier) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = if (inline) 8.dp else 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (controller.target.hasEpisodeTab) {
                ScopePill(
                    label = "第${controller.target.episodeNumber}集",
                    selected = controller.activeScope == CommentScope.EPISODE,
                    onClick = { controller.selectScope(CommentScope.EPISODE) },
                )
                ScopePill(
                    label = "剧评",
                    selected = controller.activeScope == CommentScope.SERIES,
                    onClick = { controller.selectScope(CommentScope.SERIES) },
                )
            } else {
                val count = controller.countFor(controller.activeScope)
                PhoneText(
                    text = if (count > 0) "热门评论 · ${compactCount(count)}" else "热门评论",
                    style = PhoneTypography.sectionTitle.copy(fontSize = if (inline) 14.sp else 15.sp),
                    color = tokens.textPrimary,
                )
            }
            Spacer(Modifier.weight(1f))
            PhoneText(
                text = if (controller.sortByTime) "按时间" else "按热度",
                style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium),
                color = accent,
                modifier = Modifier
                    .clip(RoundedCornerShape(8.dp))
                    .clickable(role = Role.Button, onClick = controller::toggleSort)
                    .padding(horizontal = 8.dp, vertical = 4.dp),
            )
            if (onClose != null) {
                Box(
                    Modifier
                        .size(28.dp)
                        .clip(RoundedCornerShape(14.dp))
                        .clickable(role = Role.Button, onClick = onClose),
                    contentAlignment = Alignment.Center,
                ) {
                    PhoneIcon(PhoneIcons.Close, contentDescription = "关闭评论", modifier = Modifier.size(18.dp), tint = tokens.textSecondary)
                }
            }
        }
        PhoneHairlineDivider(Modifier)

        when {
            thread.loading && items.isEmpty() -> Box(Modifier.fillMaxSize().weight(1f), contentAlignment = Alignment.Center) {
                PhoneText("正在加载评论…", style = PhoneTypography.caption, color = tokens.textTertiary)
            }
            thread.error != null && items.isEmpty() -> Column(
                Modifier.fillMaxSize().weight(1f).padding(24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                PhoneText(thread.error, style = PhoneTypography.caption, color = tokens.textSecondary)
                Spacer(Modifier.height(10.dp))
                PhoneText(
                    "重试",
                    style = PhoneTypography.label,
                    color = accent,
                    modifier = Modifier
                        .clip(RoundedCornerShape(8.dp))
                        .background(tokens.well)
                        .clickable(role = Role.Button, onClick = controller::reload)
                        .padding(horizontal = 16.dp, vertical = 6.dp),
                )
            }
            items.isEmpty() -> Box(Modifier.fillMaxSize().weight(1f), contentAlignment = Alignment.Center) {
                PhoneText("暂无评论", style = PhoneTypography.caption, color = tokens.textTertiary)
            }
            else -> LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize().weight(1f),
            ) {
                itemsIndexed(items, key = { i, c -> "${c.id}:$i" }) { i, comment ->
                    ReadOnlyCommentRow(comment, core)
                    if (i < items.lastIndex) PhoneHairlineDivider(Modifier.padding(start = 56.dp))
                }
                item(key = "footer") {
                    Box(Modifier.fillMaxWidth().padding(vertical = 14.dp), contentAlignment = Alignment.Center) {
                        val label = when {
                            thread.loading -> "正在加载更多…"
                            thread.hasMore -> "点击加载更多"
                            else -> "已显示全部热评"
                        }
                        PhoneText(
                            label,
                            style = PhoneTypography.meta,
                            color = tokens.textTertiary,
                            modifier = if (thread.hasMore && !thread.loading) Modifier.clickable(onClick = controller::loadMore) else Modifier,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ScopePill(label: String, selected: Boolean, onClick: () -> Unit) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    PhoneText(
        text = label,
        style = PhoneTypography.label.copy(fontSize = 13.sp, fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium),
        color = if (selected) accent else tokens.textSecondary,
        modifier = Modifier
            .clip(RoundedCornerShape(8.dp))
            .background(if (selected) accent.copy(alpha = 0.14f) else Color.Transparent)
            .clickable(role = Role.Tab, onClick = onClick)
            .semantics { this.selected = selected }
            .padding(horizontal = 8.dp, vertical = 4.dp),
    )
}

@Composable
private fun ReadOnlyCommentRow(comment: Comment, core: CoreClient?) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val avatar = comment.avatar.takeIf { it.isNotBlank() }?.let { raw ->
        if (raw.startsWith("http://") || raw.startsWith("https://")) raw else core?.imageUrl(raw, dev.margbug.mydouyin.tv.core.Mode.BILI) ?: raw
    }
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        AvatarBadgeView(
            url = avatar.orEmpty(),
            name = comment.author.ifBlank { "观众" },
            size = 30.dp,
        )
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                PhoneText(
                    text = comment.author.ifBlank { "观众" },
                    style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium),
                    color = tokens.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (comment.pinned) {
                    PhoneText(
                        text = "置顶",
                        style = PhoneTypography.meta.copy(fontSize = 10.sp, fontWeight = FontWeight.SemiBold),
                        color = accent,
                        modifier = Modifier
                            .clip(RoundedCornerShape(4.dp))
                            .background(accent.copy(alpha = 0.14f))
                            .padding(horizontal = 5.dp, vertical = 1.dp),
                    )
                }
                if (comment.likeCount > 0) {
                    Spacer(Modifier.weight(1f))
                    PhoneText(
                        text = "♥ ${compactCount(comment.likeCount)}",
                        style = PhoneTypography.meta,
                        color = tokens.textTertiary,
                    )
                }
            }
            PhoneText(
                text = comment.text,
                style = PhoneTypography.body.copy(fontSize = 13.5.sp, lineHeight = 19.sp),
                color = tokens.textPrimary,
            )
            val meta = listOf(commentTimeLabel(comment.timeText), comment.location)
                .filter { it.isNotBlank() }
                .joinToString(" · ")
            if (meta.isNotEmpty()) {
                PhoneText(meta, style = PhoneTypography.meta, color = tokens.textTertiary)
            }
            val previews = comment.replies.take(2)
            if (previews.isNotEmpty()) {
                Column(
                    Modifier
                        .fillMaxWidth()
                        .padding(top = 4.dp)
                        .clip(RoundedCornerShape(8.dp))
                        .background(tokens.well)
                        .padding(horizontal = 10.dp, vertical = 7.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    previews.forEach { reply ->
                        val prefix = reply.author.takeIf { it.isNotBlank() }?.let { "$it：" }.orEmpty()
                        PhoneText(
                            text = "$prefix${reply.text}",
                            style = PhoneTypography.caption.copy(lineHeight = 17.sp),
                            color = tokens.textSecondary,
                            maxLines = 3,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        }
    }
}
