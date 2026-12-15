package dev.margbug.mydouyin.tv.ui.designsystem

import androidx.activity.compose.BackHandler
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent

@Composable
fun PhoneIcon(
    icon: ImageVector,
    contentDescription: String? = null,
    modifier: Modifier = Modifier.size(20.dp),
    tint: Color = MyDouyinColors.current.textPrimary,
) {
    Image(
        imageVector = icon,
        contentDescription = contentDescription,
        modifier = modifier,
        colorFilter = ColorFilter.tint(tint),
    )
}

/** Touch-native card surface: hairline border + soft Light elevation shadow, zero TV focus ring. */
@Composable
fun PhoneCard(
    modifier: Modifier = Modifier,
    shape: Shape = RoundedCornerShape(MyDouyinRadius.card),
    containerColor: Color = MyDouyinColors.current.surface,
    borderColor: Color = MyDouyinColors.current.hairline,
    onClick: (() -> Unit)? = null,
    onLongClick: (() -> Unit)? = null,
    content: @Composable BoxScope.() -> Unit,
) {
    val tokens = MyDouyinColors.current
    val elevation = if (!tokens.isDark && containerColor != Color.Transparent) 3.dp else 0.dp
    val clickMod = when {
        onClick != null && onLongClick != null ->
            Modifier.combinedClickable(role = Role.Button, onClick = onClick, onLongClick = onLongClick)
        onClick != null ->
            Modifier.clickable(role = Role.Button, onClick = onClick)
        else -> Modifier
    }
    Box(
        modifier = modifier
            .then(
                if (elevation > 0.dp) {
                    Modifier.shadow(elevation, shape, ambientColor = tokens.cardShadow, spotColor = tokens.cardShadow)
                } else Modifier,
            )
            .clip(shape)
            .background(containerColor)
            .border(1.dp, borderColor, shape)
            .then(clickMod),
        content = content,
    )
}

/** Circular 36dp–44dp icon button with clean hairline chrome. */
@Composable
fun PhoneIconButton(
    icon: ImageVector,
    contentDescription: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    size: Dp = 36.dp,
    iconSize: Dp = 18.dp,
    containerColor: Color = MyDouyinColors.current.surface,
    borderColor: Color = MyDouyinColors.current.hairline,
    tint: Color = MyDouyinColors.current.textPrimary,
) {
    Box(
        modifier = modifier
            .size(size)
            .clip(CircleShape)
            .background(containerColor)
            .then(if (borderColor != Color.Transparent) Modifier.border(1.dp, borderColor, CircleShape) else Modifier)
            .semantics { this.contentDescription = contentDescription }
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        PhoneIcon(icon = icon, contentDescription = null, modifier = Modifier.size(iconSize), tint = tint)
    }
}

/** Pill chip with mode-accent 13% tint and 36% border when active. */
@Composable
fun PhoneChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    accent: Color = LocalAccent.current,
    leadingIcon: ImageVector? = null,
    trailingIcon: ImageVector? = null,
) {
    val tokens = MyDouyinColors.current
    val bg = if (selected) accent.copy(alpha = if (tokens.isDark) 0.20f else 0.13f) else tokens.surface
    val border = if (selected) accent.copy(alpha = 0.42f) else tokens.hairline
    val fg = if (selected) accent else tokens.textSecondary
    Row(
        modifier = modifier
            .height(32.dp)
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
            PhoneIcon(leadingIcon, null, Modifier.size(14.dp), tint = fg)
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
        if (trailingIcon != null) {
            PhoneIcon(trailingIcon, null, Modifier.size(13.dp), tint = fg)
        }
    }
}

/** Primary filled pill button using contrast-safe onAccentInk (fixes TikTok cyan & dark Bili pink). */
@Composable
fun PhonePrimaryButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    accent: Color = LocalAccent.current,
    onAccent: Color = MyDouyinColors.onAccent,
    leadingIcon: ImageVector? = null,
    height: Dp = 44.dp,
) {
    Row(
        modifier = modifier
            .height(height)
            .clip(CircleShape)
            .background(accent)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 18.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
    ) {
        if (leadingIcon != null) {
            PhoneIcon(leadingIcon, null, Modifier.size(16.dp), tint = onAccent)
        }
        Text(
            text = label,
            style = MaterialTheme.typography.labelLarge.copy(fontSize = 14.sp, fontWeight = FontWeight.SemiBold),
            color = onAccent,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** Secondary outlined pill button for non-primary phone actions. */
@Composable
fun PhoneSecondaryButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    leadingIcon: ImageVector? = null,
    height: Dp = 38.dp,
    containerColor: Color = MyDouyinColors.current.surfaceElevated,
    contentColor: Color = MyDouyinColors.current.textPrimary,
) {
    val tokens = MyDouyinColors.current
    Row(
        modifier = modifier
            .height(height)
            .clip(CircleShape)
            .background(containerColor)
            .border(1.dp, tokens.hairline, CircleShape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
    ) {
        if (leadingIcon != null) {
            PhoneIcon(leadingIcon, null, Modifier.size(15.dp), tint = contentColor)
        }
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium.copy(fontSize = 13.sp, fontWeight = FontWeight.Medium),
            color = contentColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** Native-style animated pill Switch (50x30dp) replacing tap-to-cycle plain text toggles. */
@Composable
fun PhoneSwitch(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    accent: Color = LocalAccent.current,
    onAccent: Color = MyDouyinColors.onAccent,
) {
    val tokens = MyDouyinColors.current
    val trackColor by animateColorAsState(
        targetValue = if (checked) accent else tokens.surfaceElevated,
        animationSpec = tween(160),
        label = "switchTrack",
    )
    val borderColor by animateColorAsState(
        targetValue = if (checked) accent else tokens.hairlineStrong,
        animationSpec = tween(160),
        label = "switchBorder",
    )
    val thumbOffset by animateDpAsState(
        targetValue = if (checked) 23.dp else 5.dp,
        animationSpec = tween(160),
        label = "switchThumbOffset",
    )
    val thumbSize by animateDpAsState(
        targetValue = if (checked) 22.dp else 16.dp,
        animationSpec = tween(160),
        label = "switchThumbSize",
    )
    val thumbColor by animateColorAsState(
        targetValue = if (checked) onAccent else tokens.textSecondary,
        animationSpec = tween(160),
        label = "switchThumbColor",
    )
    Box(
        modifier = modifier
            .size(width = 50.dp, height = 30.dp)
            .clip(CircleShape)
            .background(trackColor)
            .border(1.5.dp, borderColor, CircleShape)
            .semantics {
                stateDescription = if (checked) "已开启" else "已关闭"
            }
            .clickable(role = Role.Switch) { onCheckedChange(!checked) },
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(
            modifier = Modifier
                .offset(x = thumbOffset)
                .size(thumbSize)
                .clip(CircleShape)
                .background(thumbColor),
        )
    }
}

/** Horizontal pill segmented control for 2–4 exclusive choices. */
@Composable
fun <T> PhoneSegmentedControl(
    items: List<T>,
    selected: T,
    label: (T) -> String,
    onSelect: (T) -> Unit,
    modifier: Modifier = Modifier,
) {
    val tokens = MyDouyinColors.current
    Row(
        modifier = modifier
            .fillMaxWidth()
            .clip(CircleShape)
            .background(tokens.surfaceElevated)
            .border(1.dp, tokens.hairline, CircleShape)
            .padding(3.dp),
        horizontalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        items.forEach { item ->
            val active = item == selected
            Box(
                modifier = Modifier
                    .weight(1f)
                    .height(32.dp)
                    .clip(CircleShape)
                    .background(if (active) tokens.surface else Color.Transparent)
                    .semantics { this.selected = active }
                    .clickable(role = Role.Tab) { onSelect(item) },
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = label(item),
                    style = MaterialTheme.typography.labelMedium.copy(
                        fontSize = 13.sp,
                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                    ),
                    color = if (active) tokens.textPrimary else tokens.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

/** Smooth touch slider for audio playback, danmaku tuning, and reader chapter controls. */
@Composable
fun PhoneSlider(
    value: Float,
    onValueChange: (Float) -> Unit,
    modifier: Modifier = Modifier,
    accent: Color = LocalAccent.current,
    trackColor: Color = MyDouyinColors.current.hairlineStrong,
) {
    var widthPx by remember { mutableFloatStateOf(1f) }
    val clamped = value.coerceIn(0f, 1f)
    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(28.dp)
            .onSizeChanged { widthPx = it.width.coerceAtLeast(1).toFloat() }
            .pointerInput(onValueChange) {
                detectTapGestures { offset ->
                    onValueChange((offset.x / widthPx).coerceIn(0f, 1f))
                }
            }
            .pointerInput(onValueChange) {
                detectHorizontalDragGestures { change, _ ->
                    change.consume()
                    onValueChange((change.position.x / widthPx).coerceIn(0f, 1f))
                }
            },
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(
            Modifier
                .fillMaxWidth()
                .height(4.dp)
                .clip(CircleShape)
                .background(trackColor),
        ) {
            Box(
                Modifier
                    .fillMaxWidth(clamped)
                    .fillMaxHeight()
                    .clip(CircleShape)
                    .background(accent),
            )
        }
        val thumbDiameter = 16.dp
        Box(
            Modifier
                .fillMaxWidth(clamped)
                .height(thumbDiameter),
            contentAlignment = Alignment.CenterEnd,
        ) {
            Box(
                Modifier
                    .size(thumbDiameter)
                    .clip(CircleShape)
                    .background(accent)
                    .border(2.dp, Color.White, CircleShape),
            )
        }
    }
}

/** 44dp capsule search bar with mode-accent focus ring, inline clear button, and IME search action. */
@Composable
fun PhoneSearchBar(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    accent: Color = LocalAccent.current,
    onSearch: (() -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
) {
    val tokens = MyDouyinColors.current
    var focused by remember { mutableStateOf(false) }
    Row(
        modifier = modifier
            .height(44.dp)
            .clip(CircleShape)
            .background(tokens.surface)
            .border(
                width = if (focused) 1.5.dp else 1.dp,
                color = if (focused) accent else tokens.hairlineStrong,
                shape = CircleShape,
            )
            .padding(start = 14.dp, end = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        PhoneIcon(
            icon = PhoneIcons.Search,
            contentDescription = null,
            modifier = Modifier.size(18.dp),
            tint = if (focused) accent else tokens.textSecondary,
        )
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            if (value.isEmpty()) {
                Text(
                    text = placeholder,
                    style = MaterialTheme.typography.bodyMedium.copy(fontSize = 14.sp),
                    color = tokens.textTertiary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                singleLine = true,
                textStyle = TextStyle(
                    color = tokens.textPrimary,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Normal,
                ),
                cursorBrush = SolidColor(accent),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(onSearch = { onSearch?.invoke() }),
                modifier = Modifier
                    .fillMaxWidth()
                    .onFocusChanged { focused = it.isFocused },
            )
        }
        if (value.isNotEmpty()) {
            Box(
                modifier = Modifier
                    .size(28.dp)
                    .clip(CircleShape)
                    .background(tokens.surfaceElevated)
                    .semantics { contentDescription = "清空" }
                    .clickable(role = Role.Button) { onValueChange("") },
                contentAlignment = Alignment.Center,
            ) {
                PhoneIcon(PhoneIcons.Close, null, Modifier.size(14.dp), tint = tokens.textSecondary)
            }
        }
        if (trailing != null) trailing()
    }
}

/** Rounded 16dp grouped container card (matching iOS insetGrouped / M3 grouped lists). */
@Composable
fun PhoneSectionGroup(
    title: String? = null,
    modifier: Modifier = Modifier,
    trailingHeader: (@Composable () -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val tokens = MyDouyinColors.current
    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (title != null) {
            Row(
                modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = title,
                    style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                    color = tokens.textSecondary,
                )
                trailingHeader?.invoke()
            }
        }
        PhoneCard(
            modifier = Modifier.fillMaxWidth(),
            shape = RoundedCornerShape(MyDouyinRadius.group),
        ) {
            Column(Modifier.fillMaxWidth(), content = content)
        }
    }
}

/** 1dp inset hairline divider inside PhoneSectionGroup. */
@Composable
fun PhoneHairlineDivider(modifier: Modifier = Modifier.padding(start = 16.dp)) {
    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(1.dp)
            .background(MyDouyinColors.current.hairline),
    )
}

/** Modal bottom sheet with scrim, 24dp top corners, drag handle, and BackHandler dismiss. */
@Composable
fun PhoneBottomSheet(
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    containerColor: Color = MyDouyinColors.current.surfacePopover,
    content: @Composable ColumnScope.() -> Unit,
) {
    val tokens = MyDouyinColors.current
    BackHandler(onBack = onDismiss)
    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(tokens.scrim),
    ) {
        Box(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .pointerInput(onDismiss) { detectTapGestures { onDismiss() } },
        )
        val sheetShape = RoundedCornerShape(topStart = MyDouyinRadius.sheet, topEnd = MyDouyinRadius.sheet)
        Column(
            modifier = modifier
                .fillMaxWidth()
                .background(containerColor, sheetShape)
                .border(1.dp, tokens.hairlineStrong, sheetShape)
                .navigationBarsPadding(),
        ) {
            Box(
                modifier = Modifier
                    .padding(top = 10.dp, bottom = 6.dp)
                    .size(width = 36.dp, height = 4.dp)
                    .clip(CircleShape)
                    .background(tokens.textTertiary)
                    .align(Alignment.CenterHorizontally),
            )
            content()
        }
    }
}
