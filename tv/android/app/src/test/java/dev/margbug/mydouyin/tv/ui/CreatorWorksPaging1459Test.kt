package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performScrollToNode
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * #1459: an author's page loads every work, keeps an in-flight page when 关注 updates the profile,
 * and shows the error with 点击重试 when a page fails.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class CreatorWorksPaging1459Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private var vm: AppViewModel? = null

    @Volatile private var total = 50
    @Volatile private var listed = 50
    @Volatile private var failing = false
    @Volatile private var hold = CountDownLatch(0)

    private fun work(i: Int) = MediaCard(Mode.BILI, "p$i", "作品$i", author = "作者", authorId = "sec", aspect = Aspect.LANDSCAPE)

    private fun hero() = MediaCard(Mode.BILI, "user:sec", "作者", authorId = "sec", extra = buildJsonObject {
        put("works", total)
        put("canFollow", true)
        put("followed", false)
    })

    private fun older(from: Int): FeedPage {
        val to = minOf(from + 18, listed)
        return FeedPage(items = (from until to).map(::work), nextCursor = if (to < listed) "older-$to" else "", hasMore = to < listed)
    }

    private fun author(cursor: String): FeedPage = when {
        cursor.startsWith("older-") -> {
            hold.await(10, TimeUnit.SECONDS)
            older(cursor.removePrefix("older-").toInt())
        }
        else -> older(0).copy(hero = hero())
    }

    @Before fun setUp() {
        core.start()
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}""")
                "/api/v1/modes/bili/feed" -> {
                    val cursor = url.queryParameter("cursor").orEmpty()
                    when {
                        url.queryParameter("channel") != "author:sec" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = listOf(work(0)))))
                        failing && cursor.isNotEmpty() -> PhoneTestCore.json("""{"error":{"code":"upstream","message":"上游要求验证","action":"retry"}}""", code = 502)
                        else -> PhoneTestCore.json(CoreJson.encodeToString(author(cursor)))
                    }
                }
                "/api/v1/play/interact" -> PhoneTestCore.json("""{"canFollow":true,"followed":true}""")
                else -> null
            }
        }
    }

    @After fun tearDown() {
        hold.countDown()
        compose.runMain { vm?.playback?.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun openAuthor(): AppViewModel {
        val vm = core.readyVm(Mode.BILI).also { this.vm = it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.feeds["bili/home"]?.load is Load.Ready }
        compose.runMain { vm.openCreator(work(0)) }
        core.await { ids().isNotEmpty() }
        compose.idleMain()
        return vm
    }

    private fun state() = vm!!.feeds["bili/author:sec"]
    private fun ids() = state()?.load?.valueOrNull?.items.orEmpty().map { it.id }
    private fun works(range: IntRange) = range.map { "p$it" }

    private fun grid() = compose.onNode(
        hasScrollToIndexAction() and SemanticsMatcher("scrolls down") { it.config.getOrNull(SemanticsProperties.VerticalScrollAxisRange) != null },
    )

    private fun scrollToEnd() {
        grid().performScrollToIndex(2 + ids().size)
        compose.idleMain()
    }

    private fun assertFooter(text: String) {
        grid().performScrollToNode(hasText(text, substring = true))
        compose.onNodeWithText(text, substring = true).assertExists()
    }

    @Test fun scrollingLoadsEveryPageToTheLastWork() {
        openAuthor()
        compose.onNodeWithText("作品").assertExists()
        compose.onNodeWithText("50").assertExists()
        scrollToEnd()
        core.await { ids().size == 36 }
        scrollToEnd()
        core.await { ids() == works(0..49) }
        assertFooter("没有更多作品了")
    }

    @Test fun aFailedPageSaysWhyAndLoadsAgainOnATap() {
        failing = true
        openAuthor()
        scrollToEnd()
        core.await { state()?.loadingMore == false && core.requests.any { it.first.requestUrl!!.queryParameter("cursor") == "older-18" } }
        compose.idleMain()
        assertFooter("上游要求验证")
        assertEquals("what is shown stays", works(0..17), ids())
        val asked = core.requests.size
        repeat(5) { compose.idleMain() }
        assertEquals("a failure is not asked again by itself", asked, core.requests.size)

        failing = false
        compose.onNodeWithText("点击重试").performClick()
        core.await { ids().size >= 36 }
    }

    @Test fun followingTheAuthorWhileAPageLoadsKeepsThePage() {
        hold = CountDownLatch(1)
        val vm = openAuthor()
        compose.runMain { vm.loadMore(Mode.BILI, "author:sec") }
        compose.runMain { vm.toggleCreatorFollow() }
        core.await { vm.creator?.followedOverride == true }
        hold.countDown()
        core.await { ids().size >= 36 }
        assertFalse(state()!!.loadingMore)
    }
}
