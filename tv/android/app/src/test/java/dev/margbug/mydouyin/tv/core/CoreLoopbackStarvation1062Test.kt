package dev.margbug.mydouyin.tv.core

import dev.margbug.mydouyin.tv.image.CoverImages
import java.io.IOException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.Call
import okhttp3.Callback
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Every core call goes to one loopback host:port. Slow covers, resolves or checks must not leave
 * bridge status, update checks and normal pages queued behind them (#1062).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class CoreLoopbackStarvation1062Test {
    private val server = MockWebServer()
    private val release = CountDownLatch(1)
    @Volatile private var healthHangs = false
    private val core = CopyOnWriteArrayList<String>()
    private lateinit var client: CoreClient

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl!!.encodedPath
                core += path
                val hangs = path.endsWith("/channels") || path.startsWith("/api/v1/image") ||
                    (healthHangs && path == "/api/v1/health")
                if (hangs) release.await(30, TimeUnit.SECONDS)
                return when (path) {
                    "/api/v1/health" -> MockResponse().setBody("""{"ok":true,"version":"0.4.4"}""")
                    "/api/v1/update" -> MockResponse().setBody("""{"current":"0.4.4","latest":"0.4.4"}""")
                    "/api/v1/modes" -> MockResponse().setBody("""{"modes":[]}""")
                    else -> MockResponse().setBody("{}")
                }
            }
        }
        server.start()
        client = CoreClient(endpoint())
    }

    @After fun tearDown() {
        release.countDown()
        server.shutdown()
    }

    private fun endpoint() = CoreEndpoint(apiBaseUrl = server.url("/").toString().trimEnd('/'), token = "t")

    private fun awaitArrived(expected: Int) {
        val deadline = System.currentTimeMillis() + 5_000
        while (server.requestCount < expected && System.currentTimeMillis() < deadline) Thread.sleep(10)
        assertTrue("${server.requestCount} of $expected calls reached the core", server.requestCount >= expected)
    }

    private val io = CoroutineScope(Dispatchers.IO)

    private fun narrow(perHost: Int) =
        OkHttpClient.Builder().dispatcher(okhttp3.Dispatcher().apply { maxRequestsPerHost = perHost }).build()

    private fun awaitQueued(expected: Int) {
        val deadline = System.currentTimeMillis() + 3_000
        while (client.http.dispatcher.queuedCallsCount() < expected && System.currentTimeMillis() < deadline) Thread.sleep(10)
        assertEquals(expected, client.http.dispatcher.queuedCallsCount())
    }

    private fun hangChannels(count: Int) = List(count) { io.async { runCatching { client.channels(Mode.HONGGUO) } } }

    @Test fun healthUpdateAndPagesAnswerWhileSixCallsHangOnTheCore() = runBlocking {
        val hung = List(6) { async(Dispatchers.IO) { runCatching { client.channels(Mode.HONGGUO) } } }
        awaitArrived(6)
        withTimeout(3_000) {
            assertTrue(client.health().ok)
            assertEquals("0.4.4", client.checkUpdate(listOf("arm64-v8a")).latest)
            client.modes()
        }
        release.countDown()
        hung.forEach { it.await() }
    }

    @Test fun bridgeAndUpdateChecksSkipTheQueueWhenEverySlotIsTaken() = runBlocking {
        client = CoreClient(endpoint(), http = narrow(2))
        val hung = hangChannels(5)
        awaitArrived(2)
        awaitQueued(3)
        withTimeout(3_000) {
            assertTrue(client.health().ok)
            client.checkUpdate(listOf("arm64-v8a"))
        }
        assertEquals("the full queue is still waiting", 3, client.http.dispatcher.queuedCallsCount())
        release.countDown()
        hung.forEach { it.await() }
    }

    @Test fun coversThatHangNeverHoldTheApiSlots(): Unit = runBlocking {
        val covers = CoverImages.coverHttp(client)
        assertNotSame(client.http.dispatcher, covers.dispatcher)
        repeat(20) { index ->
            covers.newCall(Request.Builder().url(server.url("/api/v1/image?url=c$index")).build()).enqueue(object : Callback {
                override fun onFailure(call: Call, e: IOException) = Unit
                override fun onResponse(call: Call, response: Response) = response.close()
            })
        }
        awaitArrived(covers.dispatcher.maxRequestsPerHost)
        assertEquals(0, client.http.dispatcher.queuedCallsCount())
        withTimeout(3_000) {
            assertTrue(client.health().ok)
            client.modes()
            client.checkUpdate(listOf("arm64-v8a"))
        }
    }

    @Test fun aCoreThatStopsAnsweringTurnsTheBridgeCheckIntoAFailure() = runBlocking {
        healthHangs = true
        val started = System.currentTimeMillis()
        try {
            withTimeout(15_000) { client.health() }
            fail("health answered")
        } catch (error: IOException) {
            val took = System.currentTimeMillis() - started
            assertTrue("gave up after $took ms", took < 10_000)
        }
    }

    @Test fun leavingThePageCancelsAHangingBridgeCheckAtOnce() {
        healthHangs = true
        val check = io.async { client.health() }
        awaitArrived(1)
        check.cancel()
        runBlocking { withTimeout(1_500) { check.join() } }
        assertTrue(check.isCancelled)
    }

    @Test fun resetDropsCallsStillWaitingForASlotInsteadOfSendingThemLate() {
        client = CoreClient(endpoint(), http = narrow(1))
        val calls = hangChannels(1)
        awaitArrived(1)
        val waiting = List(3) { io.async { runCatching { client.modes() } } }
        awaitQueued(3)
        client.resetConnections()
        assertTrue("a fresh check answers at once", runBlocking { withTimeout(3_000) { client.health() } }.ok)
        release.countDown()
        val results = runBlocking { withTimeout(5_000) { waiting.map { it.await() } } }
        assertTrue("every waiting call was dropped: $results", results.all { it.exceptionOrNull() is IOException })
        assertEquals("none of them reached the core", 0, core.count { it == "/api/v1/modes" })
        runBlocking { calls.forEach { it.await() } }
    }

    @Test fun theDefaultClientLetsManyCallsReachTheLoopbackCore() {
        val dispatcher = CoreClient.defaultHttp().dispatcher
        assertEquals(CoreClient.LOOPBACK_MAX_REQUESTS, dispatcher.maxRequestsPerHost)
        assertEquals(CoreClient.LOOPBACK_MAX_REQUESTS, dispatcher.maxRequests)
    }
}
