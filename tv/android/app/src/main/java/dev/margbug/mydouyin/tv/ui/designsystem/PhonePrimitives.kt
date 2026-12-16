package dev.margbug.mydouyin.tv.ui.designsystem

import androidx.activity.compose.BackHandler
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Velocity
import kotlin.math.abs
import kotlinx.coroutines.launch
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

/** Text in the phone type scale, so phone screens do not inherit the 10-foot TV typography. */
@Composable
fun PhoneText(
    text: String,
    modifier: Modifier = Modifier,
    style: TextStyle = PhoneTypography.body,
    color: Color = MyDouyinColors.current.textPrimary,
    maxLines: Int = Int.MAX_VALUE,
    overflow: TextOverflow = TextOverflow.Ellipsis,
    textAlign: TextAlign? = null,
) {
    BasicText(
        text = text,
        modifier = modifier,
        style = style.copy(color = color, textAlign = textAlign ?: style.textAlign),
        maxLines = maxLines,
        overflow = overflow,
    )
}

/** Filter chip matching iOS `FilterChipCell`: selected chips are a solid accent fill with contrast-safe ink. */
@Composable
fun PhoneChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    accent: Color = LocalAccent.current,
    onAccent: Color = MyDouyinColors.onAccent,
    leadingIcon: ImageVector? = null,
    trailingIcon: ImageVector? = null,
) {
    val tokens = MyDouyinColors.current
    val bg by animateColorAsState(if (selected) accent else tokens.surface, tween(160), label = "chipBg")
    val border = if (selected) accent else tokens.hairline
    val fg = if (selected) onAccent else tokens.textSecondary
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
        PhoneText(
            text = label,
            style = PhoneTypography.label.copy(
                fontSize = 12.5.sp,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            ),
            color = fg,
            maxLines = 1,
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

/** Receiver of [PhoneBottomSheet] content: [dismiss] slides the sheet out, then runs [then]. */
class PhoneSheetScope internal constructor(
    column: ColumnScope,
    private val onDismissRequest: (then: () -> Unit) -> Unit,
) : ColumnScope by column {
    fun dismiss(then: () -> Unit = {}) = onDismissRequest(then)
}

private val SheetSpring = spring<Float>(dampingRatio = 0.86f, stiffness = 520f)

/** Pull distance (fraction of the sheet's height) or fling speed that dismisses a dragged sheet. */
private const val SHEET_DISMISS_FRACTION = 0.28f
private val SheetDismissVelocity = 1100.dp

/**
 * Modal bottom sheet: springs in, follows a downward drag (from the grabber, the header or an
 * inner list scrolled to its top) with the scrim fading in step, and dismisses past
 * [SHEET_DISMISS_FRACTION] of its height or on a fast fling. [detent] fixes the height as a
 * fraction of the window; null wraps the content up to 92%. Back and a scrim tap also dismiss.
 */
@Composable
fun PhoneBottomSheet(
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    detent: Float? = null,
    maxWidth: Dp = 640.dp,
    containerColor: Color = MyDouyinColors.current.surfacePopover,
    content: @Composable PhoneSheetScope.() -> Unit,
) {
    val tokens = MyDouyinColors.current
    val scope = rememberCoroutineScope()
    val density = LocalDensity.current
    val haptics = rememberPhoneHaptics()
    val dismissVelocityPx = with(density) { SheetDismissVelocity.toPx() }
    var sheetHeight by remember { mutableFloatStateOf(0f) }
    // 0 = resting at its detent, 1 = fully off screen.
    val hidden = remember { Animatable(1f) }
    var dragPx by remember { mutableFloatStateOf(0f) }
    var leaving by remember { mutableStateOf(false) }
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    fun offsetPx(): Float = hidden.value * sheetHeight + dragPx

    fun leave(then: () -> Unit = {}) {
        if (leaving) return
        leaving = true
        scope.launch {
            val start = if (sheetHeight > 0f) (offsetPx() / sheetHeight).coerceIn(0f, 1f) else 1f
            dragPx = 0f
            hidden.snapTo(start)
            hidden.animateTo(1f, tween(220))
            currentOnDismiss()
            then()
        }
    }

    fun settle(velocityY: Float) {
        if (dragPx > sheetHeight * SHEET_DISMISS_FRACTION || velocityY > dismissVelocityPx) {
            haptics.tap()
            leave()
            return
        }
        scope.launch {
            animate(dragPx, 0f, initialVelocity = velocityY, animationSpec = SheetSpring) { v, _ -> dragPx = v }
        }
    }

    LaunchedEffect(Unit) { hidden.animateTo(0f, SheetSpring) }
    BackHandler { leave() }

    val dragState = rememberDraggableState { delta -> dragPx = (dragPx + delta).coerceAtLeast(0f) }
    val nested = remember {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (available.y >= 0f || dragPx <= 0f) return Offset.Zero
                val used = maxOf(available.y, -dragPx)
                dragPx += used
                return Offset(0f, used)
            }

            override fun onPostScroll(consumed: Offset, available: Offset, source: NestedScrollSource): Offset {
                if (available.y <= 0f || source != NestedScrollSource.UserInput) return Offset.Zero
                dragPx += available.y
                return Offset(0f, available.y)
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (dragPx <= 0f) return Velocity.Zero
                settle(available.y)
                return available
            }
        }
    }

    BoxWithConstraints(Modifier.fillMaxSize()) {
        val visible = if (sheetHeight > 0f) 1f - (offsetPx() / sheetHeight).coerceIn(0f, 1f) else 0f
        Box(
            Modifier
                .matchParentSize()
                .graphicsLayer { alpha = visible }
                .background(tokens.scrim)
                .pointerInput(Unit) { detectTapGestures { leave() } },
        )
        val sheetShape = RoundedCornerShape(topStart = MyDouyinRadius.sheet, topEnd = MyDouyinRadius.sheet)
        val heightMod = if (detent != null) Modifier.height(maxHeight * detent) else Modifier.heightIn(max = maxHeight * 0.92f)
        Column(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .widthIn(max = maxWidth)
                .fillMaxWidth()
                .then(heightMod)
                .onSizeChanged { sheetHeight = it.height.toFloat() }
                .graphicsLayer { translationY = if (sheetHeight > 0f) offsetPx() else size.height.toFloat() }
                .background(containerColor, sheetShape)
                .border(1.dp, tokens.hairlineStrong, sheetShape)
                .pointerInput(Unit) { detectTapGestures {} }
                .draggable(
                    state = dragState,
                    orientation = Orientation.Vertical,
                    onDragStopped = { velocity -> settle(velocity) },
                )
                .nestedScroll(nested)
                .navigationBarsPadding()
                .then(modifier),
        ) {
            Box(
                modifier = Modifier
                    .padding(top = 10.dp, bottom = 6.dp)
                    .size(width = 36.dp, height = 4.dp)
                    .clip(CircleShape)
                    .background(tokens.textTertiary)
                    .align(Alignment.CenterHorizontally),
            )
            PhoneSheetScope(this) { then -> leave(then) }.content()
        }
    }
}

private val RefreshTrigger = 72.dp
private val RefreshRest = 52.dp

/**
 * Pull-to-refresh for phone lists built on nested scroll: pulling past the top of the inner
 * list drags a spinner down; releasing beyond [RefreshTrigger] calls [onRefresh]. The spinner
 * stays parked while [refreshing] is true.
 */
@Composable
fun PhonePullToRefreshBox(
    refreshing: Boolean,
    onRefresh: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    accent: Color = LocalAccent.current,
    content: @Composable BoxScope.() -> Unit,
) {
    val density = LocalDensity.current
    val triggerPx = with(density) { RefreshTrigger.toPx() }
    val restPx = with(density) { RefreshRest.toPx() }
    val scope = rememberCoroutineScope()
    val haptics = rememberPhoneHaptics()
    var pullPx by remember { mutableFloatStateOf(0f) }
    val currentOnRefresh by rememberUpdatedState(onRefresh)
    val currentRefreshing by rememberUpdatedState(refreshing)
    var armed by remember { mutableStateOf(false) }

    LaunchedEffect(refreshing) {
        animate(pullPx, if (refreshing) restPx else 0f, animationSpec = SheetSpring) { v, _ -> pullPx = v }
    }

    val nested = remember(enabled) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (!enabled || available.y >= 0f || pullPx <= 0f || currentRefreshing) return Offset.Zero
                val used = maxOf(available.y, -pullPx)
                pullPx += used
                return Offset(0f, used)
            }

            override fun onPostScroll(consumed: Offset, available: Offset, source: NestedScrollSource): Offset {
                if (!enabled || available.y <= 0f || source != NestedScrollSource.UserInput || currentRefreshing) return Offset.Zero
                pullPx = (pullPx + available.y * 0.5f).coerceAtMost(triggerPx * 1.6f)
                if (!armed && pullPx >= triggerPx) {
                    armed = true
                    haptics.tick()
                } else if (armed && pullPx < triggerPx) {
                    armed = false
                }
                return Offset(0f, available.y)
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (pullPx <= 0f || currentRefreshing) return Velocity.Zero
                val fire = pullPx >= triggerPx
                armed = false
                if (fire) currentOnRefresh()
                scope.launch {
                    animate(pullPx, if (fire) restPx else 0f, animationSpec = SheetSpring) { v, _ -> pullPx = v }
                }
                return available
            }
        }
    }

    Box(modifier.nestedScroll(nested)) {
        content()
        if (pullPx > 0.5f) {
            val progress = (pullPx / triggerPx).coerceIn(0f, 1f)
            val spin = rememberInfiniteTransition(label = "refreshSpin")
            val angle by spin.animateFloat(0f, 360f, infiniteRepeatable(tween(900, easing = LinearEasing)), label = "refreshAngle")
            val tokens = MyDouyinColors.current
            Box(
                Modifier
                    .align(Alignment.TopCenter)
                    .graphicsLayer {
                        translationY = pullPx - size.height
                        alpha = progress
                    }
                    .size(36.dp)
                    .shadow(4.dp, CircleShape)
                    .background(tokens.surfacePopover, CircleShape)
                    .semantics {
                        contentDescription = when {
                            refreshing -> "正在刷新"
                            armed -> "松开刷新"
                            else -> "下拉刷新"
                        }
                    },
                contentAlignment = Alignment.Center,
            ) {
                Canvas(Modifier.size(20.dp).graphicsLayer { rotationZ = if (refreshing) angle else progress * 270f }) {
                    drawArc(
                        color = accent,
                        startAngle = -90f,
                        sweepAngle = if (refreshing) 280f else 300f * progress,
                        useCenter = false,
                        style = Stroke(width = 2.4.dp.toPx(), cap = StrokeCap.Round),
                    )
                }
            }
        }
    }
}

private val SwipeBackEdge = 24.dp
private const val SWIPE_BACK_COMMIT_FRACTION = 0.35f
private val SwipeBackCommitVelocity = 700.dp

/**
 * Left-edge interactive swipe-back matching iOS `InteractiveSwipeBack.swift`: the page follows
 * the finger, [underlay] slides in from −24% of the width under a fading dim, and the gesture
 * commits ([onBack]) past 35% of the width or on a fast fling, else springs back.
 */
@Composable
fun PhoneSwipeBackContainer(
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    underlay: (@Composable () -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val haptics = rememberPhoneHaptics()
    val density = LocalDensity.current
    val edgePx = with(density) { SwipeBackEdge.toPx() }
    val commitVelocityPx = with(density) { SwipeBackCommitVelocity.toPx() }
    var offsetPx by remember { mutableFloatStateOf(0f) }
    val currentOnBack by rememberUpdatedState(onBack)

    BoxWithConstraints(modifier.fillMaxSize()) {
        val widthPx = constraints.maxWidth.toFloat().coerceAtLeast(1f)
        val progress = (offsetPx / widthPx).coerceIn(0f, 1f)

        fun settle(velocityX: Float) {
            val commit = offsetPx > widthPx * SWIPE_BACK_COMMIT_FRACTION || velocityX > commitVelocityPx
            scope.launch {
                animate(offsetPx, if (commit) widthPx else 0f, initialVelocity = velocityX, animationSpec = SheetSpring) { v, _ -> offsetPx = v }
                if (commit) {
                    haptics.tap()
                    currentOnBack()
                    offsetPx = 0f
                }
            }
        }

        if (underlay != null && offsetPx > 0f) {
            Box(Modifier.fillMaxSize().graphicsLayer { translationX = -0.24f * widthPx * (1f - progress) }) { underlay() }
            Box(Modifier.fillMaxSize().graphicsLayer { alpha = 1f - progress }.background(Color(0x38000000)))
        }
        Box(
            Modifier
                .fillMaxSize()
                .graphicsLayer {
                    translationX = offsetPx
                    shadowElevation = if (offsetPx > 0f) 16.dp.toPx() else 0f
                }
                .pointerInput(enabled) {
                    if (!enabled) return@pointerInput
                    awaitEachGesture {
                        val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                        if (down.position.x > edgePx) return@awaitEachGesture
                        val tracker = VelocityTracker()
                        tracker.addPosition(down.uptimeMillis, down.position)
                        var dragging = false
                        var total = Offset.Zero
                        while (true) {
                            val event = awaitPointerEvent(PointerEventPass.Initial)
                            val change = event.changes.firstOrNull { it.id == down.id } ?: break
                            if (!change.pressed) break
                            val delta = change.positionChange()
                            total += delta
                            tracker.addPosition(change.uptimeMillis, change.position)
                            if (!dragging) {
                                val slop = viewConfiguration.touchSlop
                                when {
                                    abs(total.x) > slop && total.x > 0f && abs(total.x) > abs(total.y) -> dragging = true
                                    abs(total.x) > slop || abs(total.y) > slop -> return@awaitEachGesture
                                }
                            }
                            if (dragging) {
                                offsetPx = (offsetPx + delta.x).coerceIn(0f, widthPx)
                                change.consume()
                            }
                        }
                        if (dragging) settle(tracker.calculateVelocity().x)
                    }
                },
        ) { content() }
    }
}
