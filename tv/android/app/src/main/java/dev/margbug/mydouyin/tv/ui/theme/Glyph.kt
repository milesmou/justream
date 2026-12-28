package dev.margbug.mydouyin.tv.ui.theme

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.ui.designsystem.AppIcons

/**
 * Vector icons used across TV and shared panes so legacy Android TV devices with only
 * DroidSansFallback/Roboto never render missing-glyph boxes (#1200).
 */
enum class Glyph {
    Search, Back, Phone, Download, Play, Check, Plus, Refresh, History, Star, StarOutline,
    User, Hot, Heart, Share, FastForward, LiveDot;

    val vector: ImageVector
        get() = when (this) {
            Search -> AppIcons.Search
            Back -> AppIcons.ChevronLeft
            Phone -> AppIcons.Smartphone
            Download -> AppIcons.Download
            Play -> AppIcons.Play
            Check -> AppIcons.Check
            Plus -> AppIcons.Plus
            Refresh -> AppIcons.Refresh
            History -> AppIcons.History
            Star -> AppIcons.StarFilled
            StarOutline -> AppIcons.Star
            User -> AppIcons.User
            Hot -> AppIcons.Flame
            Heart -> AppIcons.HeartFilled
            Share -> AppIcons.Share
            FastForward -> AppIcons.FastForward
            LiveDot -> AppIcons.LiveDot
        }
}

/** [glyph] tinted [tint], sized to sit beside a line of label text. */
@Composable
fun GlyphIcon(glyph: Glyph, tint: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) {
    Image(glyph.vector, contentDescription = null, colorFilter = ColorFilter.tint(tint), modifier = modifier.size(size))
}
