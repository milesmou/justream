package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import dev.margbug.mydouyin.tv.ui.theme.TvIcons
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import dev.margbug.mydouyin.tv.ui.theme.TvDims

internal val LocalRailDrawerDismiss = staticCompositionLocalOf<(() -> Unit)?> { null }

/** The fixed-width navigation rail, with a scrollable list of the current mode's channels. */
@Composable
fun Rail(vm: AppViewModel, requester: FocusRequester, content: FocusRequester) {
    val isTv = LocalIsTv.current
    val focusManager = LocalFocusManager.current
    val interaction = if (isTv) Modifier
        .focusRequester(requester)
        .focusRestorer()
        .onFocusChanged { if (it.hasFocus) vm.intent(UiIntent.FocusedRail) }
        .focusProperties {
            onEnter = {
                if (requestedFocusDirection == FocusDirection.Up || requestedFocusDirection == FocusDirection.Down) cancelFocusChange()
            }
        }
        .onKeyEvent {
            // The expanded rail covers a portrait grid's first column, so → finds nothing when that
            // column holds the page's only card (#377); go into the page then.
            if (it.type != KeyEventType.KeyDown || it.key != Key.DirectionRight) return@onKeyEvent false
            if (!focusManager.moveFocus(FocusDirection.Right)) runCatching { content.requestFocus() }
            true
        }
        .focusGroup()
    else Modifier
    val overscanH = if (isTv) TvDims.overscanH else 0.dp
    val overscanV = if (isTv) TvDims.overscanV else 4.dp

    fun leaveRailAfterPointerClick() {
        focusManager.clearFocus()
        vm.intent(UiIntent.FocusedContent)
    }
    fun enterContent() {
        if (isTv) vm.intent(UiIntent.EnterContent) else vm.intent(UiIntent.FocusedContent)
    }

    fun openPage(page: Page) {
        vm.showPage(page)
        enterContent()
    }

    Column(
        Modifier.fillMaxHeight()
            .width(overscanH + TvDims.railWidth)
            .background(TvColors.ground.copy(alpha = 0.92f))
            .padding(start = overscanH, top = overscanV, bottom = overscanV)
            .then(interaction),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        val scrollWholeRail = !isTv && LocalConfiguration.current.screenHeightDp < 400
        val scroll = if (scrollWholeRail) Modifier.verticalScroll(rememberScrollState()) else Modifier
        Column(Modifier.width(TvDims.railWidth).fillMaxHeight().then(scroll), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        RailItem(
            "搜索", TvIcons.Search, selected = vm.page == Page.SEARCH,
            onFocus = { if (it) vm.onRailItemFocused(RailFocusItem.SEARCH) },
            afterPointerClick = ::leaveRailAfterPointerClick,
        ) { vm.openGlobalSearch(); enterContent() }
        RailItem(
            "续看", TvIcons.History, selected = vm.page == Page.HISTORY,
            onFocus = { if (it) vm.onRailItemFocused(RailFocusItem.HISTORY) },
            afterPointerClick = ::leaveRailAfterPointerClick,
        ) { openPage(Page.HISTORY) }
        RailItem(
            "模式", TvIcons.ViewModule,
            description = "${vm.modeInfo().label} · 切换模式",
            onFocus = { if (it) vm.onRailItemFocused(RailFocusItem.MODE) },
        ) { vm.intent(UiIntent.OpenModePicker) }

        Box(Modifier.padding(vertical = 4.dp, horizontal = 10.dp).fillMaxWidth().height(1.dp).background(TvColors.border))
        val channels = vm.channels.valueOrNull.orEmpty()
        val channelItem: @Composable (ChannelTab) -> Unit = { tab ->
                RailItem(
                    label = tab.title,
                    selected = vm.page == Page.FEED && vm.channelId == tab.id,
                    onFocus = { if (it) vm.onRailItemFocused(RailFocusItem.CHANNEL) },
                    afterPointerClick = ::leaveRailAfterPointerClick,
                ) {
                    vm.selectChannel(tab)
                    enterContent()
                }
        }
        if (scrollWholeRail) {
            channels.forEach { channelItem(it) }
            Spacer(Modifier.weight(1f))
        } else {
            LazyColumn(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                itemsIndexed(channels, key = { i, tab -> "${tab.id}:$i" }) { _, tab -> channelItem(tab) }
            }
        }
        RailItem(
            "设置", TvIcons.Settings,
            selected = vm.page == Page.SETTINGS || vm.page == Page.COMPANION,
            onFocus = { if (it) vm.onRailItemFocused(RailFocusItem.SETTINGS) },
            afterPointerClick = ::leaveRailAfterPointerClick,
        ) { openPage(Page.SETTINGS) }
        }
    }
}

@Composable
private fun RailItem(
    label: String,
    icon: ImageVector? = null,
    selected: Boolean = false,
    description: String? = null,
    onFocus: ((Boolean) -> Unit)? = null,
    afterPointerClick: (() -> Unit)? = null,
    onClick: () -> Unit,
) {
    val accent = LocalAccent.current
    var focused by remember { mutableStateOf(false) }
    val isTv = LocalIsTv.current
    val dismissDrawer = LocalRailDrawerDismiss.current
    val itemInk = when {
        focused -> TvColors.focusText
        selected -> accent
        else -> TvColors.text
    }
    TvSurface(
        onClick = {
            onClick()
            dismissDrawer?.invoke()
        },
        onFocus = {
            focused = it
            onFocus?.invoke(it)
        },
        onPointerClick = afterPointerClick?.let { afterClick ->
            {
                onClick()
                dismissDrawer?.invoke()
                afterClick()
            }
        },
        modifier = Modifier.fillMaxWidth()
            .semantics { if (description != null || !isTv) contentDescription = description ?: label },
        shape = RoundedCornerShape(10.dp),
        container = if (selected) accent.copy(alpha = 0.22f) else Color.Transparent,
        focusedContainer = if (selected) accent.copy(alpha = 0.5f) else TvColors.focusFill,
        focusScale = 1.0f,
    ) {
        Column(
            Modifier.fillMaxWidth().heightIn(min = if (icon != null) 54.dp else if (isTv) 44.dp else 48.dp)
                .padding(horizontal = 6.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            if (icon != null) {
                Box(Modifier.size(24.dp), contentAlignment = Alignment.Center) {
                    Image(icon, null, colorFilter = ColorFilter.tint(itemInk), modifier = Modifier.size(22.dp))
                }
            }
            Text(
                label,
                style = (if (icon == null) MaterialTheme.typography.titleSmall else MaterialTheme.typography.labelSmall)
                    .let { if (focused) it.copy(fontWeight = FontWeight.Bold) else it },
                color = itemInk,
                textAlign = TextAlign.Center,
                maxLines = if (icon == null) 2 else 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}
