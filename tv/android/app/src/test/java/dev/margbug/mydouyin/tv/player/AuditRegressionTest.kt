package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.ui.ApkInstall
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
class AuditRegressionTest {

    @Test
    @Config(sdk = [34])
    fun subtitleParserDoesNotCrashOnOverflowHours() {
        val cues = SubtitleParser.parse("99999999999999999999999:00:01.000 --> 99999999999999999999999:00:03.500\nhello")
        assertEquals(1, cues.size)
        assertEquals("hello", cues.single().lines.single())
    }

    @Test
    @Config(sdk = [34])
    fun offlineSessionDoesNotRequestNetworkReopenAfterSuspend() {
        val app = RuntimeEnvironment.getApplication()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
        try {
            val client = CoreClient(CoreEndpoint(apiBaseUrl = "http://127.0.0.1:1", token = "t"))
            val pb = PlaybackController(
                context = app,
                scope = scope,
                client = { client },
                settings = { TvSettings() },
                onEnded = {},
                onProgressTick = { _, _, _ -> },
                onSeamlessTransition = { _, _ -> },
            )
            val offline = PlaySession(
                sessionId = "",
                source = Mode.TVBOX,
                id = "vod-1",
                title = "Offline Movie",
                streamUrl = "http://127.0.0.1:1/local/vod-1.mp4",
                streamType = "progressive",
            )
            pb.applyOpenedState(offline, PlayRequest(source = Mode.TVBOX, id = "vod-1"))
            assertNull(pb.reopenRequestAfterSuspend())
        } finally {
            scope.cancel()
        }
    }

    @Test
    @Config(sdk = [28])
    fun stageForExternalInstallerSkipsWorldWritableExternalCacheBeforeAndroid10() {
        val app = RuntimeEnvironment.getApplication()
        val apk = File(File(app.cacheDir, "core/update/api28").apply { mkdirs() }, "justream-tv-test.apk")
            .apply { writeBytes(byteArrayOf(1, 2, 3, 4)) }
        val staged = ApkInstall.stageForExternalInstaller(app, apk)
        assertEquals(apk, staged)
    }
}
