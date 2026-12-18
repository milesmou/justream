package dev.margbug.mydouyin.tv.player

import android.app.Notification
import android.content.Intent
import androidx.media3.common.C
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [26])
class VideoBackgroundPlaybackTest {

    private lateinit var server: MockWebServer
    private lateinit var core: CoreClient
    private lateinit var scope: CoroutineScope
    private val deletedSessionIds = CopyOnWriteArrayList<String>()

    @Before
    fun setUp() {
        deletedSessionIds.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.path.orEmpty()
                if (request.method == "DELETE" && path.startsWith("/api/v1/play/")) {
                    deletedSessionIds += path.removePrefix("/api/v1/play/")
                    return MockResponse().setResponseCode(200).setBody("{}")
                }
                if (path == "/api/v1/play/progress") {
                    return MockResponse().setResponseCode(200).setBody("{}")
                }
                return MockResponse().setResponseCode(200).setBody("")
            }
        }
        server.start()
        val base = server.url("/").toString().trimEnd('/')
        core = CoreClient(CoreEndpoint(apiBaseUrl = base, token = "test-token"))
        scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    }

    @After
    fun tearDown() {
        scope.cancel()
        core.http.dispatcher.executorService.shutdown()
        server.shutdown()
        // Drain Compose snapshot dispatches queued by PlaybackController state writes before Robolectric resets the looper.
        ShadowLooper.idleMainLooper()
    }

    private fun videoSession(
        source: Mode = Mode.BILI,
        sessionId: String = "vid-sess-1",
        id: String = "BV1xx",
    ) = PlaySession(
        sessionId = sessionId,
        source = source,
        id = id,
        title = "测试视频",
        streamUrl = server.url("/stream/$sessionId.mp4").toString(),
        streamType = "mp4",
        durationSec = 300,
    )

    private fun waitForDelete(expectedId: String, timeoutMs: Long = 2_000L): Boolean {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < deadline) {
            if (expectedId in deletedSessionIds) return true
            Thread.sleep(15)
        }
        return expectedId in deletedSessionIds
    }

    @Test
    fun videoModeStillReleasesPlayerAndClosesCoreSessionOnSuspend() {
        val app = RuntimeEnvironment.getApplication()
        val shadowApp = Shadows.shadowOf(app)
        val pb = PlaybackController(app, scope, { core }, { TvSettings() }, {})
        try {
            val s = videoSession(source = Mode.BILI, sessionId = "bili-1")
            val r = PlayRequest(Mode.BILI, s.id)
            pb.open(s, r)

            assertNotNull(pb.player)
            assertNull("Video playback must not start AudioPlaybackService", shadowApp.nextStartedService)
            assertFalse("Video session must not stay alive on suspend", pb.shouldKeepAliveOnSuspend())

            pb.suspend()

            assertNull("Video ExoPlayer must be released on suspend to free MediaCodec", pb.player)
            assertNotNull("Video session must return reopen request after suspend", pb.reopenRequestAfterSuspend())
            assertTrue("Video suspend must DELETE /api/v1/play/{id}", waitForDelete("bili-1"))
        } finally {
            pb.close()
        }
    }

    @Test
    fun backgroundPlaybackKeepsAPlayingVideoAsSoundOnlyWithSkipControls() {
        val app = RuntimeEnvironment.getApplication()
        val shadowApp = Shadows.shadowOf(app)
        val skips = mutableListOf<Int>()
        val pb = PlaybackController(app, scope, { core }, { TvSettings(backgroundPlayback = true) }, {}, onSkip = skips::add)
        fun videoDisabled() = C.TRACK_TYPE_VIDEO in pb.player!!.trackSelectionParameters.disabledTrackTypes
        try {
            val s = videoSession(source = Mode.DOUYIN, sessionId = "dy-bg-1").copy(author = "抖音作者")
            pb.open(s, PlayRequest(Mode.DOUYIN, s.id))
            assertNull("On screen, a video starts no notification", shadowApp.nextStartedService)
            val player = pb.player

            pb.suspend()
            assertSame("后台播放 keeps the same player across onStop", player, pb.player)
            assertTrue("Off screen the video track is off", videoDisabled())
            assertNull(pb.reopenRequestAfterSuspend())
            assertFalse(waitForDelete("dy-bg-1", timeoutMs = 150L))
            val started = shadowApp.nextStartedService
            assertEquals("测试视频", started.getStringExtra(AudioPlaybackService.EXTRA_TITLE))
            assertEquals("抖音作者", started.getStringExtra(AudioPlaybackService.EXTRA_SUBTITLE))
            assertTrue(started.getBooleanExtra(AudioPlaybackService.EXTRA_CAN_SKIP, false))

            val service = Robolectric.buildService(AudioPlaybackService::class.java).create().get()
            service.onStartCommand(Intent(service, AudioPlaybackService::class.java).setAction(AudioPlaybackService.ACTION_NEXT), 0, 1)
            service.onStartCommand(Intent(service, AudioPlaybackService::class.java).setAction(AudioPlaybackService.ACTION_PREVIOUS), 0, 2)
            assertEquals(listOf(1, -1), skips)

            pb.resume()
            assertSame(player, pb.player)
            assertFalse("Back on screen the video track returns", videoDisabled())
            assertNotNull("Back on screen the notification goes", shadowApp.nextStoppedService)

            pb.playWhenReady(false)
            pb.suspend()
            assertNull("A paused video still frees its decoders on onStop", pb.player)
        } finally {
            pb.close()
        }
    }

    @Test
    @Config(sdk = [23, 26, 35])
    fun audioPlaybackServiceBuildsOngoingNotificationAndRoutesMediaActions() {
        var toggled = 0
        var stopped = 0
        val bridge = object : AudioPlaybackService.ControlBridge {
            override fun togglePlayPause() {
                toggled++
            }
            override fun stopFromNotification() {
                stopped++
            }
            override fun skip(step: Int) = Unit
        }
        AudioPlaybackService.attach(bridge)
        try {
            val controller = Robolectric.buildService(AudioPlaybackService::class.java).create()
            val service = controller.get()
            val shadowService = Shadows.shadowOf(service)

            val startIntent = Intent(service, AudioPlaybackService::class.java).apply {
                action = AudioPlaybackService.ACTION_UPDATE
                putExtra(AudioPlaybackService.EXTRA_TITLE, "第5集 面壁者")
                putExtra(AudioPlaybackService.EXTRA_SUBTITLE, "三体全集有声剧")
                putExtra(AudioPlaybackService.EXTRA_IS_PLAYING, true)
            }
            service.onStartCommand(startIntent, 0, 1)

            val notif = shadowService.lastForegroundNotification
            assertNotNull("Service must enter foreground with a notification", notif)
            assertEquals(AudioPlaybackService.NOTIFICATION_ID, shadowService.lastForegroundNotificationId)
            assertTrue("Notification must be ongoing", (notif.flags and Notification.FLAG_ONGOING_EVENT) != 0)
            assertEquals("第5集 面壁者", notif.extras.getString(Notification.EXTRA_TITLE))
            assertEquals("三体全集有声剧", notif.extras.getString(Notification.EXTRA_TEXT))
            assertNotNull("ContentIntent must bring MainActivity to front", notif.contentIntent)
            assertEquals(2, notif.actions.size)
            assertEquals("暂停", notif.actions[0].title.toString())
            assertEquals("停止", notif.actions[1].title.toString())
            val video = service.buildNotification("视频", "作者", isPlaying = true, canSkip = true)
            assertEquals(listOf("上一个", "暂停", "下一个"), video.actions.map { it.title.toString() })

            service.onStartCommand(
                Intent(service, AudioPlaybackService::class.java).setAction(AudioPlaybackService.ACTION_TOGGLE_PLAY_PAUSE),
                0,
                2,
            )
            assertEquals(1, toggled)

            service.onStartCommand(
                Intent(service, AudioPlaybackService::class.java).setAction(AudioPlaybackService.ACTION_STOP),
                0,
                3,
            )
            assertEquals(1, stopped)
            assertTrue("ACTION_STOP must stop the service", shadowService.isStoppedBySelf)
        } finally {
            AudioPlaybackService.detach(bridge)
        }
    }
}
