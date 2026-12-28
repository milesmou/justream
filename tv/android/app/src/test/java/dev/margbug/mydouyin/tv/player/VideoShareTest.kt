package dev.margbug.mydouyin.tv.player

import android.content.Intent
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class VideoShareTest {
    private fun session(sessionId: String = "playing", live: Boolean = false, streamType: String = "mp4") = PlaySession(
        sessionId = sessionId, source = Mode.HONGGUO, id = "7300000000000000001", title = "街头/夜景: 合集?",
        streamUrl = "http://127.0.0.1/media/v.mp4", streamType = streamType, isLive = live,
    )

    @Test
    fun shareLinksPerPlatformAndTheChooserText() {
        assertEquals("https://www.bilibili.com/video/BV1xx411c7mD", shareUrl(Mode.BILI, "BV1xx411c7mD"))
        assertEquals("https://www.bilibili.com/bangumi/play/ss28747", shareUrl(Mode.BILI, "ss28747"))
        assertEquals("https://www.bilibili.com/bangumi/play/ep331", shareUrl(Mode.BILI, "ep331"))
        assertEquals("https://live.bilibili.com/21452505", shareUrl(Mode.BILI, "live:21452505"))
        assertNull(shareUrl(Mode.of("youtube"), "dQw4w9WgXcQ"))
        assertNull(shareUrl(Mode.of("tiktok"), "7300"))
        assertNull(shareUrl(Mode.TVBOX, "anything"))

        val chooser = shareIntent("标题", "https://example.org/video")
        assertEquals(Intent.ACTION_CHOOSER, chooser.action)
        @Suppress("DEPRECATION")
        val send = chooser.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)!!
        assertEquals(Intent.ACTION_SEND, send.action)
        assertEquals("标题\nhttps://example.org/video", send.getStringExtra(Intent.EXTRA_TEXT))
    }

    @Test
    fun shareButtonIsTouchOnly() {
        fun labels(s: PlaySession, touch: Boolean) = shortFeedButtons(s, clean = false, touch = touch).map { it.label }
        assertTrue("分享" in labels(session().copy(source = Mode.BILI, id = "BV1xx411c7mD"), touch = true))
        assertFalse("分享" in labels(session().copy(source = Mode.BILI, id = "BV1xx411c7mD"), touch = false))
        assertFalse("下载视频" in labels(session().copy(source = Mode.BILI, id = "BV1xx411c7mD"), touch = true))
    }
}
