package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CommentReply
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.CommentScope
import dev.margbug.mydouyin.tv.ui.phone.CommentsController
import dev.margbug.mydouyin.tv.ui.phone.PhoneCommentsSheet
import dev.margbug.mydouyin.tv.ui.phone.commentTargetFor
import dev.margbug.mydouyin.tv.ui.phone.commentTimeLabel
import dev.margbug.mydouyin.tv.ui.phone.orderComments
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class PhoneCommentsTest {
    @get:Rule val compose = createComposeRule()

    private lateinit var server: MockWebServer

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when (url.encodedPath) {
                    "/api/v1/modes/bili/comments" -> {
                        val page = CommentPage(
                            items = listOf(
                                Comment("a", author = "甲", text = "普通评论", likeCount = 3),
                                Comment(
                                    "b",
                                    author = "乙",
                                    text = "置顶评论",
                                    likeCount = 1,
                                    pinned = true,
                                    replyCount = 4,
                                    replies = listOf(CommentReply("丙", "楼中楼预览", id = "b1")),
                                ),
                            ),
                            total = 2,
                        )
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(page))
                    }
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
    }

    @After fun tearDown() = server.shutdown()

    @Test fun pinnedLeadsInHotAndTimeOrder() {
        val items = listOf(Comment("a", likeCount = 3), Comment("b", likeCount = 9), Comment("p", likeCount = 0, pinned = true))
        assertEquals(listOf("p", "b", "a"), orderComments(items, byTime = false).map { it.id })
        assertEquals(listOf("p", "a", "b"), orderComments(items, byTime = true).map { it.id })
    }

    @Test fun hongguoCommentsOpenOnTheEpisodeTab() {
        val session = PlaySession("s", Mode.HONGGUO, "series1", streamUrl = "", episodes = listOf(Episode(0, "ep1"), Episode(1, "ep2")), currentEpisodeIndex = 1)
        val target = commentTargetFor(session)
        assertTrue(target.hasEpisodeTab)
        assertEquals(2, target.episodeNumber)
        assertEquals("series1:ep2", target.idFor(CommentScope.EPISODE))
        assertEquals("series1", target.idFor(CommentScope.SERIES))
        assertEquals(false, commentTargetFor(session.copy(source = Mode.BILI)).hasEpisodeTab)
    }

    @Test fun readOnlySheetLoadsHotCommentsAndTogglesSortWithoutComposeBar() {
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        compose.setContent {
            val scope = rememberCoroutineScope()
            val controller = androidx.compose.runtime.remember {
                CommentsController(core, scope, commentTargetFor(PlaySession("s", Mode.BILI, "v1", streamUrl = "")))
            }
            PhoneCommentsSheet(controller, core) {}
        }
        waitFor { compose.onAllNodes(hasText("普通评论")).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("置顶评论").assertExists()
        compose.onNodeWithText("置顶").assertExists()
        compose.onNodeWithText("丙：楼中楼预览").assertExists()
        compose.onNodeWithContentDescription("评论输入框").assertDoesNotExist()
        compose.onNodeWithText("按热度").performClick()
        compose.onNodeWithText("按时间").assertExists()
    }

    @Test fun commentTimeLabelFormatsCompactly() {
        val cal = java.util.Calendar.getInstance().apply { set(2026, java.util.Calendar.DECEMBER, 16, 12, 0, 0) }
        val now = cal.timeInMillis
        assertEquals("今天 09:30", commentTimeLabel("2026-12-16 09:30", now))
        assertEquals("昨天 21:15", commentTimeLabel("2026-12-15 21:15", now))
        assertEquals("11-05", commentTimeLabel("2026-11-05 03:46", now))
        assertEquals("2025-11-05", commentTimeLabel("2025-11-05 03:46", now))
        assertEquals("3小时前", commentTimeLabel("3小时前", now))
    }

    private fun waitFor(condition: () -> Boolean) {
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            condition()
        }
    }
}
