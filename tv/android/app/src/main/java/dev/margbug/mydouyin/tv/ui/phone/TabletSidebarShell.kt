package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.designsystem.MediaArtworkView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.modeAccentFor
import dev.margbug.mydouyin.tv.ui.designsystem.rememberPhoneHaptics

/** Wide touch windows use the TV rail, keeping the audio controls available. */
@Composable
internal fun TabletSidebarShell(vm: AppViewModel, rail: @Composable () -> Unit, content: @Composable () -> Unit) {
    val tokens = MyDouyinColors.current
    var audioMenuOpen by remember { mutableStateOf(false) }
    val session = vm.backgroundAudio.session
    Box(Modifier.fillMaxSize().background(tokens.canvas)) {
        Row(Modifier.fillMaxSize().safeDrawingPadding()) {
            if (!vm.tabletSidebarCollapsed) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    Box(Modifier.weight(1f)) { rail() }
                    PhoneIconButton(PhoneIcons.PanelLeft, "收起侧边栏", vm::toggleTabletSidebar, size = 40.dp)
                }
            }
            Box(
                Modifier
                    .weight(1f)
                    .fillMaxHeight()
                    .padding(start = 12.dp, end = 12.dp, top = 8.dp),
            ) { content() }
        }
        if (vm.tabletSidebarCollapsed) {
            PhoneIconButton(
                PhoneIcons.PanelLeft, "展开侧边栏", vm::toggleTabletSidebar,
                Modifier.align(Alignment.CenterStart).safeDrawingPadding(),
                size = 40.dp, containerColor = tokens.surface.copy(alpha = 0.9f),
            )
        }
        AnimatedVisibility(
            visible = vm.hasMinimizedAudio && session != null,
            modifier = Modifier.align(Alignment.BottomEnd).navigationBarsPadding().padding(20.dp),
            enter = slideInVertically { it } + fadeIn(),
            exit = slideOutVertically { it } + fadeOut(),
        ) {
            if (session != null) MiniAudioBar(vm, session) { audioMenuOpen = true }
        }
        if (audioMenuOpen && session != null) AudioMenuSheet(vm) { audioMenuOpen = false }
    }
}

/** The tablet's floating background-audio bar (iOS `MiniAudioBarView`, 368×60). */
@Composable
private fun MiniAudioBar(vm: AppViewModel, session: PlaySession, onLongPress: () -> Unit) {
    val tokens = MyDouyinColors.current
    val haptics = rememberPhoneHaptics()
    val audioAccent = modeAccentFor(Mode.XIMALAYA, null, tokens.isDark)
    val playing = vm.backgroundAudio.isPlaying
    val progress = rememberAudioProgress(vm, session)
    val shape = RoundedCornerShape(MyDouyinRadius.group)
    Box(
        Modifier
            .size(width = 368.dp, height = 60.dp)
            .shadow(12.dp, shape, ambientColor = tokens.cardShadow, spotColor = tokens.cardShadow)
            .clip(shape)
            .background(tokens.dockSurface)
            .border(1.dp, tokens.dockBorder, shape)
            .semantics { contentDescription = "展开播放器：${session.title.ifBlank { "后台听书" }}，长按更多" }
            .combinedClickable(
                role = Role.Button,
                onClick = vm::reopenAudioPlayer,
                onLongClick = {
                    haptics.longPress()
                    onLongPress()
                },
            ),
    ) {
        Row(
            Modifier.fillMaxSize().padding(horizontal = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            MediaArtworkView(
                url = sessionCover(vm, session),
                seed = session.id,
                title = session.title,
                modifier = Modifier.size(42.dp),
            )
            Column(Modifier.weight(1f)) {
                PhoneText(session.title.ifBlank { "后台听书" }, style = PhoneTypography.cardTitleCompact, maxLines = 1)
                PhoneText("喜马拉雅 · 后台播放", style = PhoneTypography.meta, color = tokens.textSecondary, maxLines = 1)
            }
            Box(
                Modifier
                    .size(36.dp)
                    .clip(CircleShape)
                    .background(audioAccent.copy(alpha = if (tokens.isDark) 0.22f else 0.14f))
                    .semantics { contentDescription = if (playing) "暂停播放" else "继续播放" }
                    .clickable(role = Role.Button) { vm.backgroundAudio.toggle() },
                contentAlignment = Alignment.Center,
            ) {
                PhoneIcon(if (playing) PhoneIcons.Pause else PhoneIcons.Play, null, Modifier.size(16.dp), tint = audioAccent)
            }
            Box(
                Modifier
                    .size(32.dp)
                    .clip(CircleShape)
                    .semantics { contentDescription = "关闭音频" }
                    .clickable(role = Role.Button, onClick = vm::stopBackgroundAudio),
                contentAlignment = Alignment.Center,
            ) {
                PhoneIcon(PhoneIcons.Close, null, Modifier.size(15.dp), tint = tokens.textSecondary)
            }
        }
        Box(Modifier.align(Alignment.BottomStart).fillMaxWidth(progress).height(2.dp).background(audioAccent))
    }
}
