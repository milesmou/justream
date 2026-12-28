package dev.margbug.mydouyin.tv.ui.theme

import androidx.compose.ui.graphics.vector.ImageVector
import dev.margbug.mydouyin.tv.ui.designsystem.AppIcons

/** TV-facing icon facade backed by the single unified [AppIcons] vector catalog. */
object TvIcons {
    val Search: ImageVector get() = AppIcons.Search
    val History: ImageVector get() = AppIcons.History
    val Settings: ImageVector get() = AppIcons.Settings
    val ViewModule: ImageVector get() = AppIcons.ViewModule
    val Lock: ImageVector get() = AppIcons.Lock
    val LockOpen: ImageVector get() = AppIcons.LockOpen
}
