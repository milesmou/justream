package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.unit.dp

/** Viewport breakpoint separating compact phone layouts from tablet/wide layouts. */
internal val CompactTouchWidth = 600.dp

/** True when composing inside the compact phone shell ([dev.margbug.mydouyin.tv.ui.phone.PhoneShell]). */
internal val LocalCompactTouch = staticCompositionLocalOf { false }
