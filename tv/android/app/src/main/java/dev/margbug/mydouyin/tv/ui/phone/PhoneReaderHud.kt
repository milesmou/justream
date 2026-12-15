package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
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
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ReaderAutoScrollSpeed
import dev.margbug.mydouyin.tv.ui.ReaderLineHeight
import dev.margbug.mydouyin.tv.ui.ReaderMode
import dev.margbug.mydouyin.tv.ui.ReaderWidth
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme
import dev.margbug.mydouyin.tv.ui.theme.accentOf

/**
 * Paper-harmonized phone novel reader HUD overlay:
 * top translucent bar (back, book/chapter title, TOC), center tap-to-dismiss backdrop,
 * and rounded bottom control sheet with chapter navigation, font stepper, 3 circular
 * ReaderPaperTheme swatches (暖纸 / 护眼 / 黑洞), and quick typography/mode chips.
 */
@Composable
internal fun PhoneReaderHudOverlay(
    vm: AppViewModel,
    bookTitle: String,
    chapterTitle: String,
    pageLabel: String,
    paperTheme: ReaderPaperTheme,
    onBack: () -> Unit,
    onOpenToc: () -> Unit,
    onDismissHud: () -> Unit,
) {
    val isDarkPaper = paperTheme.isDarkPaper
    val hudSurface = if (isDarkPaper) Color(0xF51A1814) else paperTheme.surface.copy(alpha = 0.97f)
    val hudControl = if (isDarkPaper) Color(0xFF28251E) else paperTheme.background.copy(alpha = 0.94f)
    val hudBorder = if (isDarkPaper) Color(0x28FFFFFF) else Color(0x2222201B)
    val hudInk = paperTheme.ink
    val hudInkDim = paperTheme.inkDim
    val accent = accentOf(Mode.FANQIE, vm.modeInfo(Mode.FANQIE), darkTheme = isDarkPaper)

    BackHandler(onBack = onDismissHud)

    Column(modifier = Modifier.fillMaxSize()) {
        // Top translucent bar
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(hudSurface)
                .pointerInput(Unit) { detectTapGestures {} },
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                PhoneIconButton(
                    icon = PhoneIcons.ArrowLeft,
                    contentDescription = "返回",
                    onClick = onBack,
                    size = 38.dp,
                    iconSize = 19.dp,
                    containerColor = hudControl,
                    borderColor = hudBorder,
                    tint = hudInk,
                )

                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = bookTitle.ifEmpty { "番茄小说" },
                        style = MaterialTheme.typography.titleSmall.copy(
                            fontSize = 15.sp,
                            fontWeight = FontWeight.SemiBold,
                        ),
                        color = hudInk,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (chapterTitle.isNotEmpty()) {
                        Text(
                            text = chapterTitle,
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 12.sp),
                            color = hudInkDim,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }

                PhoneIconButton(
                    icon = PhoneIcons.ListIcon,
                    contentDescription = "目录",
                    onClick = onOpenToc,
                    size = 38.dp,
                    iconSize = 19.dp,
                    containerColor = hudControl,
                    borderColor = hudBorder,
                    tint = hudInk,
                )
            }
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(hudBorder),
            )
        }

        // Middle tap-to-dismiss backdrop
        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .pointerInput(onDismissHud) {
                    detectTapGestures { onDismissHud() }
                },
        )

        // Bottom rounded sheet bar
        val bottomShape = RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp)
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(hudSurface, bottomShape)
                .border(1.dp, hudBorder, bottomShape)
                .pointerInput(Unit) { detectTapGestures {} }
                .navigationBarsPadding()
                .padding(top = 14.dp, bottom = 14.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // Chapter navigation row
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                ReaderHudPillButton(
                    label = "上一章",
                    containerColor = hudControl,
                    borderColor = hudBorder,
                    contentColor = hudInk,
                    onClick = { vm.turnChapter(-1, atEnd = false) },
                )
                Text(
                    text = pageLabel,
                    style = MaterialTheme.typography.labelMedium.copy(
                        fontSize = 12.5.sp,
                        fontFeatureSettings = "tnum",
                    ),
                    color = hudInkDim,
                    textAlign = TextAlign.Center,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                ReaderHudPillButton(
                    label = "下一章",
                    containerColor = hudControl,
                    borderColor = hudBorder,
                    contentColor = hudInk,
                    onClick = { vm.turnChapter(+1, atEnd = false) },
                )
            }

            // Typography stepper & 3 circular 34dp ReaderPaperTheme swatches
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    ReaderHudPillButton(
                        label = "A-",
                        contentDescription = "减小字号",
                        containerColor = hudControl,
                        borderColor = hudBorder,
                        contentColor = hudInk,
                        onClick = { vm.setReaderFont(-2) },
                    )
                    Text(
                        text = "${vm.readerFontSp}sp",
                        style = MaterialTheme.typography.labelLarge.copy(
                            fontSize = 13.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            fontFeatureSettings = "tnum",
                        ),
                        color = hudInk,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                        modifier = Modifier.widthIn(min = 38.dp),
                    )
                    ReaderHudPillButton(
                        label = "A+",
                        contentDescription = "增大字号",
                        containerColor = hudControl,
                        borderColor = hudBorder,
                        contentColor = hudInk,
                        onClick = { vm.setReaderFont(+2) },
                    )
                }

                Spacer(Modifier.weight(1f))

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    ReaderPaperTheme.entries.forEach { theme ->
                        val active = theme == paperTheme
                        Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(3.dp),
                            modifier = Modifier
                                .semantics {
                                    contentDescription = theme.label
                                    selected = active
                                }
                                .clickable(role = Role.Button) { vm.selectReaderPaperTheme(theme) },
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(34.dp)
                                    .clip(CircleShape)
                                    .background(theme.background)
                                    .border(
                                        width = if (active) 2.5.dp else 1.dp,
                                        color = if (active) accent else hudBorder,
                                        shape = CircleShape,
                                    ),
                                contentAlignment = Alignment.Center,
                            ) {
                                if (active) {
                                    PhoneIcon(
                                        icon = PhoneIcons.Check,
                                        contentDescription = null,
                                        modifier = Modifier.size(16.dp),
                                        tint = accent,
                                    )
                                }
                            }
                            Text(
                                text = theme.label,
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontSize = 10.5.sp,
                                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                                ),
                                color = if (active) accent else hudInkDim,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }

            // Quick settings chips row
            LazyRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                contentPadding = PaddingValues(horizontal = 16.dp),
            ) {
                item("toc") {
                    ReaderHudSettingChip(
                        label = "目录",
                        leadingIcon = PhoneIcons.ListIcon,
                        selected = false,
                        accent = accent,
                        containerColor = hudControl,
                        borderColor = hudBorder,
                        contentColor = hudInk,
                        onClick = onOpenToc,
                    )
                }
                item("mode") {
                    val nextMode = if (vm.readerMode == ReaderMode.PAGED) ReaderMode.SCROLL else ReaderMode.PAGED
                    ReaderHudSettingChip(
                        label = "模式·${vm.readerMode.label}",
                        selected = vm.readerMode == ReaderMode.SCROLL,
                        accent = accent,
                        containerColor = hudControl,
                        borderColor = hudBorder,
                        contentColor = hudInk,
                        onClick = { vm.selectReaderMode(nextMode) },
                    )
                }
                item("line_height") {
                    ReaderHudSettingChip(
                        label = "行距·${vm.readerLineHeight.label}",
                        selected = false,
                        accent = accent,
                        containerColor = hudControl,
                        borderColor = hudBorder,
                        contentColor = hudInk,
                        onClick = {
                            val list = ReaderLineHeight.entries
                            val next = list[(list.indexOf(vm.readerLineHeight) + 1) % list.size]
                            vm.selectReaderLineHeight(next)
                        },
                    )
                }
                item("width") {
                    ReaderHudSettingChip(
                        label = "栏宽·${vm.readerWidth.label}",
                        selected = false,
                        accent = accent,
                        containerColor = hudControl,
                        borderColor = hudBorder,
                        contentColor = hudInk,
                        onClick = {
                            val list = ReaderWidth.entries
                            val next = list[(list.indexOf(vm.readerWidth) + 1) % list.size]
                            vm.selectReaderWidth(next)
                        },
                    )
                }
                item("auto_scroll") {
                    val active = vm.readerAutoScrollSpeed != ReaderAutoScrollSpeed.OFF
                    ReaderHudSettingChip(
                        label = "自动滚动·${vm.readerAutoScrollSpeed.label}",
                        selected = active,
                        accent = accent,
                        containerColor = hudControl,
                        borderColor = hudBorder,
                        contentColor = hudInk,
                        onClick = {
                            val list = ReaderAutoScrollSpeed.entries
                            val next = list[(list.indexOf(vm.readerAutoScrollSpeed) + 1) % list.size]
                            if (next != ReaderAutoScrollSpeed.OFF && vm.readerMode != ReaderMode.SCROLL) {
                                vm.selectReaderMode(ReaderMode.SCROLL)
                            }
                            vm.selectReaderAutoScrollSpeed(next)
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun ReaderHudPillButton(
    label: String,
    containerColor: Color,
    borderColor: Color,
    contentColor: Color,
    onClick: () -> Unit,
    contentDescription: String = label,
) {
    Box(
        modifier = Modifier
            .height(36.dp)
            .widthIn(min = 44.dp)
            .clip(CircleShape)
            .background(containerColor)
            .border(1.dp, borderColor, CircleShape)
            .semantics { this.contentDescription = contentDescription }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium.copy(
                fontSize = 13.sp,
                fontWeight = FontWeight.Medium,
            ),
            color = contentColor,
            maxLines = 1,
        )
    }
}

@Composable
private fun ReaderHudSettingChip(
    label: String,
    selected: Boolean,
    accent: Color,
    containerColor: Color,
    borderColor: Color,
    contentColor: Color,
    onClick: () -> Unit,
    leadingIcon: ImageVector? = null,
) {
    val bg = if (selected) accent.copy(alpha = 0.18f) else containerColor
    val border = if (selected) accent.copy(alpha = 0.48f) else borderColor
    val fg = if (selected) accent else contentColor
    Row(
        modifier = Modifier
            .height(34.dp)
            .clip(CircleShape)
            .background(bg)
            .border(1.dp, border, CircleShape)
            .semantics { this.selected = selected }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        if (leadingIcon != null) {
            PhoneIcon(icon = leadingIcon, contentDescription = null, modifier = Modifier.size(14.dp), tint = fg)
        }
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium.copy(
                fontSize = 12.5.sp,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            ),
            color = fg,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
