package dev.margbug.mydouyin.tv.ui.theme

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons

/**
 * An icon the app draws itself. Old TVs carry only DroidSansFallback and Roboto, which have no ⌕ ★ ✓ ▶ ↻
 * or emoji and draw them as empty boxes (#1200), so a button's icon is a vector, never a character.
 */
enum class Glyph {
    Search, Back, Phone, Download, Play, Check, Plus, Refresh, History, Star, StarOutline,
    User, Hot, Heart, Share, FastForward, LiveDot;

    val vector: ImageVector
        get() = when (this) {
            Search -> TvIcons.Search
            Back -> GlyphPaths.Back
            Phone -> GlyphPaths.Phone
            Download -> PhoneIcons.Download
            Play -> PhoneIcons.Play
            Check -> PhoneIcons.Check
            Plus -> PhoneIcons.Plus
            Refresh -> PhoneIcons.Refresh
            History -> TvIcons.History
            Star -> PhoneIcons.StarFilled
            StarOutline -> PhoneIcons.Star
            User -> PhoneIcons.User
            Hot -> GlyphPaths.Hot
            Heart -> PhoneIcons.HeartFilled
            Share -> PhoneIcons.Share
            FastForward -> GlyphPaths.FastForward
            LiveDot -> GlyphPaths.LiveDot
        }
}

/** [glyph] tinted [tint], sized to sit beside a line of label text. */
@Composable
fun GlyphIcon(glyph: Glyph, tint: Color, modifier: Modifier = Modifier, size: Dp = 18.dp) {
    Image(glyph.vector, contentDescription = null, colorFilter = ColorFilter.tint(tint), modifier = modifier.size(size))
}

/** Lucide-style 24dp paths for the glyphs [TvIcons] and [PhoneIcons] do not have. */
private object GlyphPaths {
    private fun stroke(name: String, d: String) = ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f).addPath(
        pathData = addPathNodes(d),
        stroke = SolidColor(Color.Black),
        strokeLineWidth = 2f,
        strokeLineCap = StrokeCap.Round,
        strokeLineJoin = StrokeJoin.Round,
    ).build()

    private fun fill(name: String, d: String) =
        ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f).addPath(pathData = addPathNodes(d), fill = SolidColor(Color.Black)).build()

    val Back by lazy { stroke("Back", "M15 18l-6-6 6-6") }
    val Phone by lazy { stroke("Phone", "M7 2h10a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2z M12 18h.01") }
    val Hot by lazy {
        stroke(
            "Hot",
            "M8.5 14.5A2.5 2.5 0 0 0 11 12c0-1.38-.5-2-1-3-1.07-2.14-.22-4.05 2-6 .5 2.5 2 4.9 4 6.5 2 1.6 3 3.5 3 5.5" +
                "a7 7 0 1 1-14 0c0-1.15.43-2.29 1-3a2.5 2.5 0 0 0 2.5 2.5z",
        )
    }
    val FastForward by lazy { fill("FastForward", "M13 19l9-7-9-7v14z M2 19l9-7-9-7v14z") }
    val LiveDot by lazy { fill("LiveDot", "M12 7a5 5 0 1 0 0 10a5 5 0 1 0 0-10z") }
}
