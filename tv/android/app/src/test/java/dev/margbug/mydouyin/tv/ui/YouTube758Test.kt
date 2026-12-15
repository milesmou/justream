package dev.margbug.mydouyin.tv.ui

import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.player.DrawerTab
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.drawerTabs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

private val ytCards = List(6) { i ->
    MediaCard(
        Mode.YOUTUBE, "vid$i", "第 $i 个关于硬件流水线的很长的 YouTube 视频标题，在两列里会被截断",
        subtitle = "94万次观看 · 2天前", author = "TechLab", aspect = Aspect.LANDSCAPE,
    )
}

class YouTube758Test {
    @Test fun cardMetaShowsTheChannelBesideViewsAndTimeOnce() {
        assertEquals("TechLab · 94万次观看 · 2天前", cardMeta(ytCards[0]))
        val biliNamedInSubtitle = MediaCard(Mode.BILI, "bv", "标题", subtitle = "UP主 · 3万播放", author = "UP主")
        assertEquals("UP主 · 3万播放", cardMeta(biliNamedInSubtitle))
        val user = MediaCard(Mode.DOUYIN, "user:1", "某用户", subtitle = "12万粉丝", author = "某用户")
        assertEquals("12万粉丝", cardMeta(user))
        assertEquals("TechLab", cardMeta(ytCards[0].copy(subtitle = "")))
        assertEquals("2024 · 美国", cardMeta(MediaCard(Mode.TVBOX, "m", "电影", subtitle = "2024 · 美国")))
    }

    @Test fun youtubeListIsOneColumnAtEveryWidthAndGridIsNot() {
        for (width in listOf(390.dp, 600.dp, 1200.dp)) {
            assertEquals(1, feedGridColumns(Mode.YOUTUBE, width, 0.dp, Aspect.LANDSCAPE, false, false, youtubeList = true, 16.dp))
            assertTrue(feedGridColumns(Mode.YOUTUBE, width, 0.dp, Aspect.LANDSCAPE, false, false, youtubeList = false, 16.dp) >= 2)
        }
        assertEquals(4, feedGridColumns(Mode.BILI, 1200.dp, 0.dp, Aspect.LANDSCAPE, true, false, youtubeList = true, 16.dp))
    }

    @Test fun speedsGoUpTo3xAndSurviveNormalizing() {
        assertEquals(listOf(0.5f, 0.75f, 1f, 1.25f, 1.5f, 2f, 2.5f, 3f), PlaybackController.SPEEDS)
        assertEquals(2.5f, PlaybackController.normalizeDefaultSpeed(2.5f))
        assertEquals(3f, PlaybackController.normalizeDefaultSpeed(3f))
        assertEquals(1f, PlaybackController.normalizeDefaultSpeed(4f))
    }

    @Test fun youtubeDefaultQualityCyclesTheDesktopHeights() {
        val seen = generateSequence(0) { nextYouTubeQuality(it) }.take(YOUTUBE_QUALITIES.size + 1).toList()
        assertEquals(YOUTUBE_QUALITIES + 0, seen)
        assertEquals(listOf("自动", "4K（2160p）", "2K（1440p）", "1080p"), YOUTUBE_QUALITIES.take(4).map(::youtubeQualityLabel))
    }

    @Test fun audioTrackTabOnlyForDubbedVideos() {
        val dubbed = PlaySession(
            sessionId = "s", source = Mode.YOUTUBE, id = "v", streamUrl = "http://127.0.0.1/v.m3u8",
            audioTracks = listOf(QualityOption("ja.3", "日本語（原声）", true), QualityOption("en.4", "English")),
        )
        assertTrue(DrawerTab.AUDIO_TRACK in drawerTabs(dubbed))
        assertFalse(DrawerTab.AUDIO_TRACK in drawerTabs(dubbed.copy(audioTracks = dubbed.audioTracks.take(1))))
        assertEquals("音轨", DrawerTab.AUDIO_TRACK.labelFor(Mode.YOUTUBE))
    }
}
