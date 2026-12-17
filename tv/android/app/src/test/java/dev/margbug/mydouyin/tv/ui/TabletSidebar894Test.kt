package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** #894: on a landscape tablet the sidebar could not fold away and the Douyin feed had no full screen. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w1280dp-h800dp-land-mdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class TabletSidebar894Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    private val cards = List(4) { MediaCard(Mode.DOUYIN, "d$it", "抖音$it", author = "作者$it", aspect = Aspect.VERTICAL, isVertical = true) }

    @Before fun setUp() {
        core.start()
        core.route = { req, _ ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/modes/douyin/channels" ->
                    PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                path == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = cards)))
                // No media here: players fail fast instead of holding a stream open.
                path.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
        vm = core.readyVm(Mode.DOUYIN)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.currentChannel()?.id == "recommend" }
    }

    @After fun tearDown() {
        compose.runOnIdle { vm.playback.close() }
        repeat(20) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(10)
        }
        core.stop()
    }

    private fun cardLeft(): Float = compose.onAllNodesWithText("抖音0").onFirst().fetchSemanticsNode().boundsInRoot.left

    @Test
    fun theSidebarFoldsAwayToAnEdgeHandleAndComesBack() {
        compose.onNodeWithText("热门").assertIsDisplayed()
        val leftWithSidebar = cardLeft()

        compose.onNodeWithContentDescription("收起侧边栏").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("热门").assertDoesNotExist()
        compose.onNodeWithContentDescription("展开侧边栏").assertIsDisplayed()
        assertTrue("the content takes the sidebar's width", cardLeft() < leftWithSidebar - 60f)

        compose.onNodeWithContentDescription("展开侧边栏").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("热门").assertIsDisplayed()
        compose.onNodeWithContentDescription("展开侧边栏").assertDoesNotExist()
        assertFalse(vm.tabletSidebarCollapsed)
    }
}
