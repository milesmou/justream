package dev.margbug.mydouyin.tv.player

import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Color
import android.net.Uri
import androidx.media3.common.Player
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import java.io.ByteArrayOutputStream
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class StandardMediaSessionTest {

    private lateinit var server: MockWebServer
    private lateinit var core: CoreClient
    private lateinit var scope: CoroutineScope

    @Before
    fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.path.orEmpty()
                if (path.startsWith("/api/v1/image")) {
                    val bmp = Bitmap.createBitmap(16, 16, Bitmap.Config.ARGB_8888).apply {
                        eraseColor(Color.RED)
                    }
                    val bytes = ByteArrayOutputStream().also { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray()
                    return MockResponse()
                        .setResponseCode(200)
                        .addHeader("Content-Type", "image/png")
                        .setBody(Buffer().write(bytes))
                }
                return MockResponse().setResponseCode(200).setBody("{}")
            }
        }
        server.start()
        val base = server.url("/").toString().trimEnd('/')
        core = CoreClient(CoreEndpoint(apiBaseUrl = base, token = "media-secret-token"))
        scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    }

    @After
    fun tearDown() {
        AudioPlaybackService.sessionPlayer = null
        AudioPlaybackService.bitmapLoader = null
        AudioPlaybackService.bitmapLoaderClient = null
        scope.cancel()
        core.http.dispatcher.cancelAll()
        core.http.connectionPool.evictAll()
        core.http.dispatcher.executorService.shutdown()
        server.shutdown()
        ShadowLooper.idleMainLooper()
    }

    @Test
    fun tvForegroundPlaybackHostsStandardMediaSessionWithMetadataAndTransport() {
        val app = RuntimeEnvironment.getApplication()
        val skips = mutableListOf<Int>()
        val pb = PlaybackController(
            context = app,
            scope = scope,
            client = { core },
            settings = { TvSettings() },
            onEnded = {},
            onSkip = skips::add,
            isTv = true,
            showsTv = { true },
        )
        try {
            val s = PlaySession(
                sessionId = "tv-sess-1",
                source = Mode.BILI,
                id = "BV1media",
                title = "纪录片第一集",
                author = "央视纪录",
                cover = "https://img.example.com/poster.jpg",
                streamUrl = server.url("/video.mp4").toString(),
                streamType = "mp4",
                durationSec = 600,
                episodes = listOf(Episode(index = 0, id = "e1", title = "第一集")),
            )
            pb.open(s, PlayRequest(Mode.BILI, s.id))

            val session = checkNotNull(pb.mediaSession) { "TV foreground playback must host a MediaSession" }
            val meta = session.player.mediaMetadata
            assertEquals("纪录片第一集", meta.title.toString())
            assertEquals("央视纪录", meta.artist.toString())
            assertTrue(meta.artworkUri.toString().contains("/api/v1/image"))
            assertTrue(session.player.isCommandAvailable(Player.COMMAND_SEEK_TO_NEXT))
            assertTrue(session.player.isCommandAvailable(Player.COMMAND_SEEK_BACK))
            assertTrue(session.player.isCommandAvailable(Player.COMMAND_SEEK_FORWARD))

            session.player.seekToNext()
            session.player.seekToPrevious()
            assertEquals(listOf(1, -1), skips)

            session.player.pause()
            assertFalse(pb.player!!.playWhenReady)
            session.player.play()
            assertTrue(pb.player!!.playWhenReady)

            pb.suspend()
            assertNull("TV suspend must release foreground MediaSession along with player", pb.mediaSession)
        } finally {
            pb.close()
        }
    }

    @Test
    fun liveStreamMediaSessionDisablesSeekCommandsWhileKeepingChannelSkip() {
        val app = RuntimeEnvironment.getApplication()
        val pb = PlaybackController(
            context = app,
            scope = scope,
            client = { core },
            settings = { TvSettings() },
            onEnded = {},
            isTv = true,
            showsTv = { true },
        )
        try {
            val live = PlaySession(
                sessionId = "live-sess-1",
                source = Mode.LIVE,
                id = "huya:12345",
                title = "主播直播间",
                author = "示例主播",
                streamUrl = server.url("/live.m3u8").toString(),
                streamType = "hls",
                isLive = true,
            )
            pb.open(live, PlayRequest(Mode.LIVE, live.id))
            val session = checkNotNull(pb.mediaSession)
            assertFalse(session.player.isCommandAvailable(Player.COMMAND_SEEK_BACK))
            assertFalse(session.player.isCommandAvailable(Player.COMMAND_SEEK_FORWARD))
            assertFalse(session.player.isCommandAvailable(Player.COMMAND_SEEK_IN_CURRENT_MEDIA_ITEM))
            assertTrue(session.player.isCommandAvailable(Player.COMMAND_SEEK_TO_NEXT))
            assertTrue(session.player.isCommandAvailable(Player.COMMAND_SEEK_TO_PREVIOUS))
        } finally {
            pb.close()
        }
    }

    @Test
    fun phoneBackgroundHandoffTransfersMediaSessionToServiceWithMediaStyleNotification() {
        val app = RuntimeEnvironment.getApplication()
        val skips = mutableListOf<Int>()
        val pb = PlaybackController(
            context = app,
            scope = scope,
            client = { core },
            settings = { TvSettings(backgroundPlayback = true) },
            onEnded = {},
            onSkip = skips::add,
            isTv = false,
            showsTv = { false },
        )
        AudioPlaybackService.sessionPlayer = { pb.sessionPlayer }
        AudioPlaybackService.bitmapLoaderClient = { core }
        val serviceController = Robolectric.buildService(AudioPlaybackService::class.java).create()
        try {
            val s = PlaySession(
                sessionId = "phone-bg-1",
                source = Mode.HONGGUO,
                id = "drama-9",
                title = "热播短剧",
                subtitle = "第3集",
                author = "短剧剧场",
                cover = "https://img.example.com/hg.heic",
                streamUrl = server.url("/drama.mp4").toString(),
                streamType = "mp4",
                durationSec = 120,
            )
            pb.open(s, PlayRequest(Mode.HONGGUO, s.id), origin = MediaCard(Mode.HONGGUO, s.id, s.title))
            assertNotNull("Phone foreground playback hosts foreground MediaSession", pb.mediaSession)

            // Suspend enters background audio: foreground session hands off to AudioPlaybackService.
            pb.suspend()
            assertNull("Foreground MediaSession must release before handing off to AudioPlaybackService", pb.mediaSession)

            val service = serviceController.get()
            service.onStartCommand(
                Intent(service, AudioPlaybackService::class.java).apply {
                    action = AudioPlaybackService.ACTION_UPDATE
                    putExtra(AudioPlaybackService.EXTRA_TITLE, "热播短剧")
                    putExtra(AudioPlaybackService.EXTRA_SUBTITLE, "短剧剧场")
                    putExtra(AudioPlaybackService.EXTRA_IS_PLAYING, true)
                    putExtra(AudioPlaybackService.EXTRA_CAN_SKIP, true)
                },
                0,
                1,
            )
            val bgSession = checkNotNull(service.mediaSession) { "AudioPlaybackService must host MediaSession for background video" }
            assertEquals("热播短剧 · 第3集", bgSession.player.mediaMetadata.title.toString())
            val notif = Shadows.shadowOf(service).lastForegroundNotification
            assertEquals(
                listOf("上一个", "后退10秒", "暂停", "前进10秒", "下一个"),
                notif.actions.map { it.title.toString() },
            )

            service.onStartCommand(Intent(service, AudioPlaybackService::class.java).setAction(AudioPlaybackService.ACTION_NEXT), 0, 2)
            assertEquals(listOf(1), skips)

            // Returning to foreground stops service and re-acquires foreground MediaSession.
            serviceController.destroy()
            pb.resume()
            assertNotNull("Returning to foreground must restore foreground MediaSession", pb.mediaSession)
        } finally {
            pb.close()
        }
    }

    @Test
    fun coreBitmapLoaderAuthenticatesLoopbackArtworkAndRequestsNonHeicAccept() {
        val loader = CoreBitmapLoader { core }
        val artworkUrl = core.imageUrl("https://cdn.example.com/cover.heic", Mode.HONGGUO)
        val bmp = loader.loadBitmap(Uri.parse(artworkUrl)).get(5, TimeUnit.SECONDS)
        assertEquals(16, bmp.width)
        assertEquals(16, bmp.height)

        val recorded = server.takeRequest(2, TimeUnit.SECONDS)
        assertNotNull(recorded)
        assertEquals("Bearer media-secret-token", recorded!!.getHeader("Authorization"))
        assertEquals("image/jpeg, image/png, image/webp", recorded.getHeader("Accept"))
    }
}
