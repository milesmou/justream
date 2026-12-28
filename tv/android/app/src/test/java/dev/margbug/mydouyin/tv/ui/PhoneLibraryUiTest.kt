package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneLibraryUiTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    private fun feed(vararg cards: MediaCard) = PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = cards.toList())))

    @Before
    fun setUp() {
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}""")
                "/api/v1/modes/hongguo/feed" -> feed(MediaCard(Mode.HONGGUO, "hg1", "重生之我在红果追剧", totalEpisodes = 80))
                "/api/v1/modes/bili/feed" -> if (url.queryParameter("channel") == "mine") {
                    PhoneTestCore.json("""{"error":{"code":"need_login","message":"请先登录","action":"login"}}""", 401)
                } else feed()
                "/api/v1/modes/renren/feed" -> feed(MediaCard(Mode.RENREN, "rr1", "漫长的季节"))
                else -> null
            }
        }
        core.start()
    }

    @After fun tearDown() = core.stop()

    private fun openLibrary(): AppViewModel {
        val vm = core.readyVm(Mode.BILI)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.channels is Load.Ready }
        compose.onAllNodesWithText("续看").onFirst().performClick()
        compose.idleMain()
        return vm
    }

    @Test
    fun collectionsFetchEveryPlatformShelfAndHintTheSignedOutOne() {
        val vm = openLibrary()
        compose.onNodeWithText("收藏追剧").performClick()
        core.await { core.paths().containsAll(listOf("/api/v1/modes/hongguo/feed", "/api/v1/modes/bili/feed", "/api/v1/modes/renren/feed")) }
        core.await { compose.onAllNodes(hasText("重生之我在红果追剧")).fetchSemanticsNodes().isNotEmpty() }

        compose.onNodeWithText("重生之我在红果追剧").assertIsDisplayed()
        compose.onNodeWithText("漫长的季节").assertIsDisplayed()
        compose.onNodeWithText("哔哩哔哩 未登录，登录后显示我的收藏").assertIsDisplayed()
        // What the shelf brought counts as collected, so a long press offers to remove it.
        assertTrue(vm.isCardCollected(MediaCard(Mode.HONGGUO, "hg1")))
    }

    @Test
    fun librarySearchLoadsTheShelvesNotOpenedYet() {
        openLibrary()
        compose.onNode(hasSetTextAction()).performTextInput("重生")
        core.await { "/api/v1/modes/hongguo/feed" in core.paths() }
        core.await { compose.onAllNodes(hasText("重生之我在红果追剧")).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("重生之我在红果追剧").assertIsDisplayed()
    }

    @Test
    fun addSubscriptionSourcePostsTvboxSub() {
        openLibrary()
        compose.onNodeWithText("影视源").performScrollTo().performClick()
        compose.onNodeWithText("+ 添加订阅").performClick()
        val fields = compose.onAllNodes(hasSetTextAction())
        // The library search bar is first; the sheet's name and URL follow.
        fields[1].performTextInput("家用订阅")
        fields[2].performTextInput("https://tv.example.com/sub.json")
        compose.onNodeWithText("添加").performClick()
        core.await { core.requests.any { it.first.method == "POST" && it.first.requestUrl!!.encodedPath == "/api/v1/tvbox/sources" } }
        val body = core.requests.first { it.first.method == "POST" && it.first.requestUrl!!.encodedPath == "/api/v1/tvbox/sources" }.second
        listOf("\"kind\":\"sub\"", "\"name\":\"家用订阅\"", "\"url\":\"https://tv.example.com/sub.json\"").forEach {
            assertTrue(body, body.contains(it))
        }
    }
}
