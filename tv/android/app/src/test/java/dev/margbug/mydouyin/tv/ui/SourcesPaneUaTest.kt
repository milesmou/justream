package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.AddSourceRequest
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import java.util.concurrent.CopyOnWriteArrayList
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class SourcesPaneUaTest {

    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer
    private val postedSources = CopyOnWriteArrayList<AddSourceRequest>()

    @Before
    fun setUp() {
        postedSources.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                return when {
                    request.method == "POST" && path == "/api/v1/tvbox/sources" -> {
                        val req = CoreJson.decodeFromString(AddSourceRequest.serializer(), request.body.readUtf8())
                        postedSources.add(req)
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"id":"live-new","kind":"${req.kind}","name":"${req.name}"}""")
                    }
                    path == "/api/v1/tvbox/sources" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"subscriptions":[{"id":"sub-1","name":"家用订阅","url":"https://tv.example/existing.json","userAgent":"ExistingUA/1.0"}],"activeSubId":"sub-1","skippedType3":["JVM"]}""",
                    )
                    else -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("{}")
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun showSources(content: @Composable (AppViewModel) -> Unit = { SourcesPane(it) }): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(app, startRuntime = { _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        val initDeadline = System.currentTimeMillis() + 5_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < initDeadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(server.url("/").toString().trimEnd('/'), "tok")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        vm.refreshSources()
        val loadDeadline = System.currentTimeMillis() + 5_000
        while (vm.sources !is Load.Ready && System.currentTimeMillis() < loadDeadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    content(vm)
                }
            }
        }

        return vm
    }

    @Test
    fun sourcesPaneShowsCustomUaTagAndSubmitsCustomUserAgent() {
        showSources()
        // Existing source with custom UA displays the tag.
        composeRule.onNodeWithText("自定义 UA").assertIsDisplayed()

        // Open inline add form and submit a subscription with custom User-Agent.
        composeRule.onNodeWithText("添加订阅").performClick()
        composeRule.onNodeWithText("User-Agent（选填）").assertIsDisplayed()
        composeRule.onNodeWithText("https://...").performTextInput("https://tv.example/new.json")
        composeRule.onNodeWithText("例如：AptvPlayer/1.4.10（留空使用默认）").performTextInput("AptvPlayer/1.4.10")
        composeRule.onNodeWithText("添加订阅").performClick()

        val deadline = System.currentTimeMillis() + 5_000
        while (postedSources.isEmpty() && System.currentTimeMillis() < deadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        assertEquals(1, postedSources.size)
        assertEquals("sub", postedSources[0].kind)
        assertEquals("https://tv.example/new.json", postedSources[0].url)
        assertEquals("AptvPlayer/1.4.10", postedSources[0].userAgent)
    }
}
