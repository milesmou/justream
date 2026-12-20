package dev.margbug.mydouyin.tv.core

import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/**
 * Bridge status, update checks and reconnecting after a reset must keep the kernel token even when
 * they use dedicated transport clients (#1103, #1123).
 */
class CoreBridgeToken1103Test {
    private val server = MockWebServer()
    private val authorizations = CopyOnWriteArrayList<String?>()
    private lateinit var client: CoreClient

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val authorization = request.getHeader("Authorization")
                authorizations += authorization
                if (authorization != "Bearer kernel-token") {
                    return MockResponse().setResponseCode(401)
                        .setBody("""{"error":{"code":"unauthorized","message":"token 无效","action":"none"}}""")
                }
                return when (request.requestUrl!!.encodedPath) {
                    "/api/v1/health" -> MockResponse().setBody("""{"ok":true,"version":"0.4.5"}""")
                    "/api/v1/update" -> MockResponse().setBody("""{"current":"0.4.5","latest":"0.4.5"}""")
                    else -> MockResponse().setResponseCode(404)
                }
            }
        }
        server.start()
        client = CoreClient(
            CoreEndpoint(apiBaseUrl = server.url("/").toString().trimEnd('/'), token = "kernel-token"),
            http = OkHttpClient.Builder().build(),
        )
    }

    @After fun tearDown() {
        server.shutdown()
    }

    @Test fun bridgeUpdateAndResetProbeKeepTheKernelToken() = runBlocking {
        assertTrue(client.health().ok)
        assertEquals("0.4.5", client.checkUpdate(listOf("arm64-v8a")).latest)
        client.resetConnections()
        assertTrue(client.health().ok)
        assertEquals(
            List(3) { "Bearer kernel-token" },
            authorizations.toList(),
        )
    }
}
