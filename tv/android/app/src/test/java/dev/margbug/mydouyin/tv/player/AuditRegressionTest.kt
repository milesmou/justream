package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SpiderJar
import dev.margbug.mydouyin.tv.core.SpiderJarException
import dev.margbug.mydouyin.tv.core.SpiderProxy
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.ui.ApkInstall
import java.io.File
import java.net.Socket
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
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
                streamUrl = "http://127.0.0.1:1/api/v1/downloads/job1/file",
                streamType = "progressive",
            )
            pb.applyOpenedState(offline, PlayRequest(source = Mode.TVBOX, id = "vod-1"))
            assertNull(pb.reopenRequestAfterSuspend())
        } finally {
            scope.cancel()
        }
    }

    @Test
    @Config(sdk = [34])
    fun spiderJarBlocksLoopbackByDefault() {
        val dir = File(RuntimeEnvironment.getApplication().cacheDir, "spider-ssrf-test").apply { mkdirs() }
        val jar = SpiderJar(dir)
        val err = assertThrows(SpiderJarException::class.java) {
            jar.load("http://127.0.0.1:1/evil.jar")
        }
        assertTrue(err.message.orEmpty().contains("blocked"))
    }

    @Test
    @Config(sdk = [34])
    fun spiderProxyRejectsCrossOriginAndNonLoopbackHost() {
        val proxy = SpiderProxy { arrayOf<Any>(200, "text/plain", "secret") }
        try {
            fun rawRequest(headers: String): String = Socket("127.0.0.1", proxy.port).use { sock ->
                sock.soTimeout = 5_000
                sock.getOutputStream().write(("GET /proxy?do=test HTTP/1.1\r\n$headers\r\n").toByteArray())
                sock.getOutputStream().flush()
                sock.getInputStream().bufferedReader().readLine().orEmpty()
            }
            assertTrue(rawRequest("Host: 127.0.0.1:${proxy.port}\r\nOrigin: https://evil.example\r\n").contains("403"))
            assertTrue(rawRequest("Host: evil.example:${proxy.port}\r\n").contains("403"))
            assertTrue(rawRequest("Host: 127.0.0.1:${proxy.port}\r\n").contains("200"))
        } finally {
            proxy.close()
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
