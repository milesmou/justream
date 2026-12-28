package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import kotlin.math.roundToInt

private data class SampleDanmakuLine(val text: String, val alignment: TextAlign, val color: Color)

private val SAMPLE_DANMAKU_LINES = listOf(
    SampleDanmakuLine("原生硬解开 4K 真的丝滑，完全不掉帧", TextAlign.Start, Color.White),
    SampleDanmakuLine("前方高能名场面！弹幕护体", TextAlign.Center, Color(0xFF7DD3FC)),
    SampleDanmakuLine("这个转场构图太高级了", TextAlign.End, Color.White),
    SampleDanmakuLine("暗色影院配双语字幕太舒服了", TextAlign.Start, Color(0xFFFDE68A)),
    SampleDanmakuLine("已一键三连，下期继续！", TextAlign.End, Color.White),
)

private fun danmakuAreaLabel(area: Float): String =
    if (area >= 0.99f) "全屏" else "顶部 ${(area * 100f).roundToInt()}%"

@Composable
internal fun PhoneDanmakuPreview(settings: TvSettings, height: Dp = 164.dp) {
    val areaFraction = settings.danmakuArea.coerceIn(0.25f, 1f)
    val opacity = settings.danmakuOpacity.coerceIn(0.2f, 1f)
    val areaTracks = when {
        areaFraction <= 0.30f -> 2
        areaFraction <= 0.55f -> 3
        areaFraction <= 0.80f -> 4
        else -> 5
    }
    val maxTracks = if (settings.danmakuLines > 0) minOf(areaTracks, settings.danmakuLines) else areaTracks
    val visibleCount = (maxTracks * settings.danmakuDensity.coerceIn(0.1f, 1f)).roundToInt().coerceIn(1, SAMPLE_DANMAKU_LINES.size)
    val lineSpacing = (8f - settings.danmakuDensity.coerceIn(0.3f, 1f) * 5f).coerceIn(2f, 7f).dp
    val danmakuFontSp = (11.5f * settings.danmakuFontScale.coerceIn(0.8f, 1.4f)).sp
    val enSubtitleSp = (10f * settings.subtitleFontScale.coerceIn(0.8f, 1.5f)).sp
    val zhSubtitleSp = (12f * settings.subtitleFontScale.coerceIn(0.8f, 1.5f)).sp
    val danmakuShadow = remember { Shadow(color = Color.Black.copy(alpha = 0.88f), offset = Offset(0f, 1f), blurRadius = 2.5f) }

    val tokens = MyDouyinColors.current
    val previewBase = Color(0xFF0B0C10)
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .height(height)
            .clip(RoundedCornerShape(MyDouyinRadius.card))
            .background(Brush.linearGradient(listOf(previewBase, Color(0xFF131A2A), previewBase)))
            .border(1.dp, tokens.hairlineStrong, RoundedCornerShape(MyDouyinRadius.card))
            .clipToBounds(),
    ) {
        if (settings.danmakuEnabled) {
            Box(Modifier.fillMaxWidth().fillMaxHeight(areaFraction).background(Color.White.copy(alpha = 0.04f)).clipToBounds()) {
                Column(Modifier.fillMaxSize().padding(horizontal = 10.dp, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(lineSpacing)) {
                    SAMPLE_DANMAKU_LINES.take(visibleCount).forEach { sample ->
                        PhoneText(
                            sample.text,
                            style = TextStyle(fontSize = danmakuFontSp, fontWeight = FontWeight.Medium, shadow = danmakuShadow),
                            color = sample.color.copy(alpha = opacity),
                            textAlign = sample.alignment,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
                Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(1.dp).background(Color.White.copy(alpha = 0.16f)))
            }
        }
        PhoneText(
            if (settings.danmakuEnabled) "实时预览 · ${danmakuAreaLabel(areaFraction)}" else "实时预览 · 影院画幅",
            style = PhoneTypography.badge.copy(fontWeight = FontWeight.Medium),
            color = Color.White.copy(alpha = 0.82f),
            modifier = Modifier
                .align(Alignment.TopEnd)
                .padding(8.dp)
                .clip(RoundedCornerShape(MyDouyinRadius.badge))
                .background(Color.Black.copy(alpha = 0.56f))
                .padding(horizontal = 7.dp, vertical = 2.dp),
        )
        if (!settings.danmakuEnabled && !settings.subtitlesEnabled) {
            PhoneText("弹幕与字幕均已关闭", style = PhoneTypography.caption, color = tokens.textSecondary, modifier = Modifier.align(Alignment.Center))
        }
        if (settings.subtitlesEnabled) {
            Column(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(horizontal = 12.dp, vertical = 8.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(Color.Black.copy(alpha = 0.64f))
                    .padding(horizontal = 10.dp, vertical = 5.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                if (settings.subtitlesBilingual) {
                    PhoneText("Hardware decode keeps 4K playback effortless.", style = TextStyle(fontSize = enSubtitleSp), color = Color(0xE6DCDCE6), maxLines = 1)
                }
                PhoneText("原生硬解让 4K 播放保持极低功耗与丝滑帧率", style = TextStyle(fontSize = zhSubtitleSp, fontWeight = FontWeight.SemiBold), color = Color.White, maxLines = 1)
            }
        }
    }
}
