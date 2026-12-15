package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.vector.ImageVector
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
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.designsystem.CinemaColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import java.util.Locale

private val ShortRailTextShadow = Shadow(
    color = Color(0xCC000000),
    offset = Offset(0f, 1.5f),
    blurRadius = 5f,
)

/**
 * Borderless right-edge vertical icon action rail for compact touch short-video playback:
 * Follow, Like, Comment, Collect, Episodes (multi-episode dramas/mixes), and More/Options.
 */
@Composable
internal fun PhoneShortActionRail(
    vm: AppViewModel,
    session: PlaySession,
    clean: Boolean,
    onToggleClean: () -> Unit,
    onOpenComments: () -> Unit,
    onOpenEpisodes: () -> Unit,
    onOpenOptions: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val actions = session.actions
    val accent = LocalAccent.current
    val onAccent = MyDouyinColors.onAccent
    val likeHighlight = Color(0xFFFE2C55)
    val collectHighlight = Color(0xFFFBBF24)

    Column(
        modifier = modifier.widthIn(min = 52.dp, max = 64.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        // Creator / drama follow pill
        if (actions.canFollow) {
            val isDrama = session.source == Mode.HONGGUO
            val label = when {
                isDrama && actions.followed -> "已追"
                isDrama -> "+ 追剧"
                actions.followed -> "已关注"
                else -> "+ 关注"
            }
            Box(
                modifier = Modifier
                    .clip(CircleShape)
                    .background(if (actions.followed) Color(0x8814151A) else accent)
                    .then(
                        if (actions.followed) Modifier.border(1.dp, Color(0x4DFFFFFF), CircleShape) else Modifier,
                    )
                    .semantics {
                        contentDescription = label
                        selected = actions.followed
                    }
                    .clickable(role = Role.Button) { vm.interact(InteractAction.FOLLOW) }
                    .padding(horizontal = 9.dp, vertical = 6.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = label,
                    style = MaterialTheme.typography.labelSmall.copy(
                        fontSize = 11.sp,
                        fontWeight = FontWeight.Bold,
                    ),
                    color = if (actions.followed) Color(0xEBFFFFFF) else onAccent,
                    maxLines = 1,
                )
            }
        }

        // Like
        if (actions.canLike) {
            val label = if (actions.likeCount > 0L) formatShortCount(actions.likeCount) else "点赞"
            ShortRailActionItem(
                icon = if (actions.liked) PhoneIcons.HeartFilled else PhoneIcons.Heart,
                label = label,
                contentDescription = if (actions.liked) "取消点赞" else "点赞",
                tint = if (actions.liked) likeHighlight else Color.White,
                selected = actions.liked,
                onClick = { vm.interact(InteractAction.LIKE) },
            )
        }

        // Comment (available for non-live short videos / dramas)
        if (!session.isLive) {
            val label = if (actions.commentCount > 0L) formatShortCount(actions.commentCount) else "评论"
            ShortRailActionItem(
                icon = PhoneIcons.Comment,
                label = label,
                contentDescription = "评论",
                tint = Color.White,
                onClick = onOpenComments,
            )
        }

        // Collect
        if (actions.canCollect) {
            ShortRailActionItem(
                icon = if (actions.collected) PhoneIcons.StarFilled else PhoneIcons.Star,
                label = if (actions.collected) "已藏" else "收藏",
                contentDescription = if (actions.collected) "取消收藏" else "收藏",
                tint = if (actions.collected) collectHighlight else Color.White,
                selected = actions.collected,
                onClick = { vm.interact(InteractAction.COLLECT) },
            )
        }

        // Episodes (when multi-episode)
        if (session.episodes.size > 1) {
            ShortRailActionItem(
                icon = PhoneIcons.ListIcon,
                label = "选集",
                contentDescription = "选集",
                tint = Color.White,
                onClick = onOpenEpisodes,
            )
        }

        // Clean screen toggle
        ShortRailActionItem(
            icon = PhoneIcons.EyeOff,
            label = if (clean) "恢复" else "清屏",
            contentDescription = if (clean) "退出清屏" else "清屏",
            tint = if (clean) accent else Color.White,
            selected = clean,
            onClick = onToggleClean,
        )

        // More / Playback options
        ShortRailActionItem(
            icon = PhoneIcons.More,
            label = "更多",
            contentDescription = "更多选项",
            tint = Color.White,
            onClick = onOpenOptions,
        )
    }
}

@Composable
private fun ShortRailActionItem(
    icon: ImageVector,
    label: String,
    contentDescription: String,
    tint: Color,
    selected: Boolean = false,
    onClick: () -> Unit,
) {
    Column(
        modifier = Modifier
            .widthIn(min = 48.dp)
            .clip(CircleShape)
            .semantics {
                this.contentDescription = contentDescription
                if (selected) this.selected = true
            }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(vertical = 2.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        // Subtle radial shadow backing keeps stroke icons crisp over bright video frames without pill clutter
        Box(
            modifier = Modifier
                .size(36.dp)
                .clip(CircleShape)
                .background(Color(0x3D000000)),
            contentAlignment = Alignment.Center,
        ) {
            PhoneIcon(
                icon = icon,
                contentDescription = null,
                modifier = Modifier.size(24.dp),
                tint = tint,
            )
        }
        Text(
            text = label,
            style = MaterialTheme.typography.labelSmall.copy(
                fontSize = 11.5.sp,
                fontWeight = FontWeight.SemiBold,
                fontFeatureSettings = "tnum",
                shadow = ShortRailTextShadow,
            ),
            color = Color.White,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/**
 * Swipe-friendly dark cinema bottom sheet wrapper for short-feed comments, episodes,
 * related works, and playback options on phones.
 */
@Composable
internal fun PhoneShortBottomSheet(
    title: String,
    onDismiss: () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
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
                text = title,
                style = MaterialTheme.typography.titleMedium.copy(
                    fontSize = 16.sp,
                    fontWeight = FontWeight.SemiBold,
                ),
                color = CinemaColors.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            PhoneIconButton(
                icon = PhoneIcons.Close,
                contentDescription = "关闭",
                onClick = onDismiss,
                size = 32.dp,
                iconSize = 16.dp,
                containerColor = CinemaColors.elevated,
                borderColor = CinemaColors.hairline,
                tint = Color.White,
            )
        }
        PhoneHairlineDivider(Modifier)
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 520.dp)
                .padding(horizontal = 4.dp, vertical = 6.dp),
            content = content,
        )
    }
}

private fun formatShortCount(count: Long): String = when {
    count >= 100_000_000L -> String.format(Locale.US, "%.1f亿", count / 100_000_000.0)
    count >= 10_000L -> String.format(Locale.US, "%.1f万", count / 10_000.0)
    else -> count.toString()
}
