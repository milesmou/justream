package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** Behavioral TV tests for #469 (single-mode right-pane search) and #466 (context-sensitive MENU key). */
@OptIn(ExperimentalTestApi::class, ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28, 35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class TvSingleModeSearchAndContextMenuTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val searchRequests = CopyOnWriteArrayList<String>()
    private val suggestRequests = CopyOnWriteArrayList<String>()
    private val deletedHistoryQueries = CopyOnWriteArrayList<String>()

    @Before
    fun setUp() {
        searchRequests.clear()
        suggestRequests.clear()
        deletedHistoryQueries.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                val path = url.encodedPath
                return when {
                    path == "/api/v1/search" -> {
                        val mode = url.queryParameter("mode").orEmpty()
                        val q = url.queryParameter("q").orEmpty()
                        searchRequests += "$mode:$q"
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                            """{"sections":[{"source":"${if (mode == "all") "hongguo" else mode}","kind":"video","label":"视频","items":[{"source":"${if (mode == "all") "hongguo" else mode}","id":"sr-1","title":"搜索结果-$q","author":"作者甲","authorId":"sec-author-1"}]}]}""",
                        )
                    }
                    path == "/api/v1/search/suggest" -> {
                        val mode = url.queryParameter("mode").orEmpty()
                        val q = url.queryParameter("q").orEmpty()
                        suggestRequests += "$mode:$q"
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"hot":["猫咪","科技"],"recent":[],"suggestions":[]}""")
                    }
                    path == "/api/v1/modes/hongguo/channels" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"channels":[{"id":"recommend","title":"推荐","kind":"grid"}]}""",
                    )
                    path == "/api/v1/modes/hongguo/feed" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"items":[{"source":"hongguo","id":"dy-1","title":"短剧视频一","author":"姜姜","authorId":"sec-dy-1","aspect":"9:16","isVertical":true},{"source":"hongguo","id":"dy-2","title":"短剧视频二","author":"小李","authorId":"sec-dy-2","aspect":"9:16","isVertical":true}]}""",
                    )
                    path == "/api/v1/modes/bili/channels" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"channels":[{"id":"popular","title":"热门","kind":"grid"}]}""",
                    )
                    path == "/api/v1/modes/bili/feed" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"items":[{"source":"bili","id":"BV1xx","title":"B站视频一","author":"UP主","authorId":"10086","aspect":"16:9"}]}""",
                    )
                    path == "/api/v1/hub/history" && request.method == "GET" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"items":[{"source":"hongguo","id":"hist-1","title":"历史短剧视频","author":"姜姜","authorId":"sec-hist-1","progressSec":25,"durationSec":100}]}""",
                    )
                    path == "/api/v1/hub/history" && request.method == "DELETE" -> {
                        deletedHistoryQueries += "${url.queryParameter("source")}:${url.queryParameter("id")}"
                        MockResponse().addHeader("Connection", "close").setResponseCode(204)
                    }
                    path == "/api/v1/settings" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(request.body.readUtf8().ifBlank { "{}" })
                    path == "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"modes":{}}""")
                    path == "/api/v1/update" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"current":"0.3.0","latest":"0.3.0","newer":false}""")
                    path == "/api/v1/companion/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"paired":false,"online":false}""")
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

    private fun createReadyVm(initialMode: Mode = Mode.HONGGUO): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = AppViewModel(app, sleepScope = sleepScope, sleepClockMs = { sleepScope.testScheduler.currentTime })
        val deadline = System.currentTimeMillis() + 5_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(
            apiBaseUrl = server.url("/").toString(),
            token = "test-token",
            remoteWebUrl = "http://192.168.1.50:43218/",
        )
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setRemoteWebUrl" }.apply {
            isAccessible = true
            invoke(vm, endpoint.remoteWebUrl)
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vm.selectMode(initialMode)
        return vm
    }

    private fun pumpFrames() {
        repeat(5) {
            composeRule.idleMain()
            ShadowLooper.idleMainLooper()
        }
    }

    @Test
    fun modeSupportsSearchCoversFixedChannelsOnly() {
        Mode.entries.forEach { mode -> assertTrue(mode.toString(), modeSupportsSearch(mode)) }
        assertFalse(modeSupportsSearch(Mode.of("custom_vod")))
    }

    @Test
    fun rightPaneSingleModeSearchLocksToCurrentModeNeverCallsAllAndBackReturnsToBrowse() {
        val vm = createReadyVm(Mode.HONGGUO)
        var exitCount = 0
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm, onExit = { exitCount++ })
                }
            }
        }
        composeRule.waitUntil(timeoutMillis = 3_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds[vm.feedKey(Mode.HONGGUO, "recommend")]?.load is Load.Ready
        }
        pumpFrames()

        // Right-side content header exposes dedicated single-mode search pill "搜索红果短剧".
        composeRule.onNode(hasText("搜索红果短剧", substring = true) and hasClickAction()).assertExists().performClick()
        pumpFrames()

        assertEquals(Page.SEARCH, vm.page)
        assertEquals(Mode.HONGGUO, vm.search.lockedMode)
        assertEquals(RemoteState.BrowseContent, vm.remote)
        val searchField = composeRule.onNode(hasSetTextAction()).assertIsFocused()
        composeRule.onNodeWithText("仅当前平台").assertExists()
        composeRule.onNodeWithText("在所有来源中搜索").assertDoesNotExist()

        // Wait for immediate single-mode suggest call.
        composeRule.waitUntil(timeoutMillis = 3_000) {
            ShadowLooper.idleMainLooper()
            suggestRequests.any { it.startsWith("hongguo:") }
        }
        assertTrue("suggest must only query hongguo", suggestRequests.all { it.startsWith("hongguo:") })

        searchField.performTextInput("猫咪")
        searchField.performImeAction()
        composeRule.waitUntil(timeoutMillis = 3_000) {
            ShadowLooper.idleMainLooper()
            searchRequests.contains("hongguo:猫咪")
        }
        assertFalse("single-mode search must NEVER call mode=all", searchRequests.any { it.startsWith("all:") })
        assertEquals(Mode.HONGGUO, vm.search.submission?.mode)
        composeRule.runMain { vm.submitSearch("猫咪", allSources = true) }
        assertEquals(Mode.HONGGUO, vm.search.submission?.mode)

        // Pressing Back from single-mode search returns cleanly to the browse pane (not Rail, not exiting).
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()

        assertEquals(Page.FEED, vm.page)
        assertNull(vm.search.lockedMode)
        assertEquals(RemoteState.BrowseContent, vm.remote)
        assertEquals(0, exitCount)
        composeRule.onNodeWithText("短剧视频一").assertExists()

        // Top-left Rail global search icon still opens unlocked search for cross-platform aggregation.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(RemoteState.BrowseRail, vm.remote)
        composeRule.onNode(hasText("搜索") and hasClickAction()).performClick()
        pumpFrames()
        assertEquals(Page.SEARCH, vm.page)
        assertNull(vm.search.lockedMode)
        composeRule.runMain { vm.submitSearch("测试", allSources = true) }
        composeRule.waitUntil(timeoutMillis = 3_000) {
            ShadowLooper.idleMainLooper()
            searchRequests.contains("all:测试")
        }
    }

    @Test
    fun menuOnLeftRailOpensContextualMenuTrapsFocusClosesOnBackAndReachesModePicker() {
        val vm = createReadyVm(Mode.HONGGUO)
        var exitCount = 0
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm, onExit = { exitCount++ })
                }
            }
        }
        composeRule.waitUntil(timeoutMillis = 3_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds[vm.feedKey(Mode.HONGGUO, "recommend")]?.load is Load.Ready
        }
        pumpFrames()
        assertEquals(RemoteState.BrowseRail, vm.remote)

        // Pressing MENU on left rail opens ContextMenuModal wrapped in OverlayFrame.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(ModalKind.CONTEXT_MENU, (vm.remote as? RemoteState.Modal)?.kind)
        composeRule.onNode(hasText("刷新当前内容", substring = true) and hasClickAction()).assertIsFocused()
        // Both the right-pane search bar beneath and the context menu modal expose "搜索红果短剧".
        composeRule.onAllNodes(hasText("搜索红果短剧", substring = true) and hasClickAction()).assertCountEquals(2)
        composeRule.onAllNodes(hasText("平台显隐管理", substring = true)).assertCountEquals(0)
        composeRule.onNode(hasText("切换平台（全部模式）") and hasClickAction()).assertExists()

        // D-pad presses must stay trapped inside OverlayFrame.
        for (dir in listOf(Key.DirectionLeft, Key.DirectionUp, Key.DirectionRight, Key.DirectionDown)) {
            repeat(5) {
                composeRule.onRoot().performKeyInput { pressKey(dir) }
                composeRule.idleMain()
            }
            assertEquals(ModalKind.CONTEXT_MENU, (vm.remote as? RemoteState.Modal)?.kind)
        }

        // System Back dismisses ContextMenuModal cleanly without exiting and restores BrowseRail.
        composeRule.runOnUiThread {
            composeRule.activity.onBackPressedDispatcher.onBackPressed()
        }
        pumpFrames()
        assertEquals(RemoteState.BrowseRail, vm.remote)
        assertFalse(composeRule.activity.isFinishing)
        assertEquals(0, exitCount)

        // Open MENU again and reach ModePickerOverlay via "切换平台（全部模式）".
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        composeRule.onNode(hasText("切换平台（全部模式）") and hasClickAction()).performClick()
        pumpFrames()
        assertTrue("切换平台 must open ModePickerOverlay", vm.remote is RemoteState.ModePicker)
        composeRule.onAllNodes(hasText("短剧", substring = true) and hasClickAction())[0].assertExists()
    }

    @Test
    fun menuOnFocusedCardShowsCardActionsAndHistoryRemoveAndRestoresFocusOnBack() {
        val vm = createReadyVm(Mode.HONGGUO)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.waitUntil(timeoutMillis = 3_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds[vm.feedKey(Mode.HONGGUO, "recommend")]?.load is Load.Ready
        }
        pumpFrames()

        // Focus a card in the right-pane browse grid.
        val cards = vm.feeds[vm.feedKey(Mode.HONGGUO, "recommend")]!!.load.valueOrNull!!.items
        composeRule.runMain {
            vm.intent(UiIntent.FocusedContent)
            vm.onCardFocused(cards[1], "${vm.feedKey(Mode.HONGGUO, "recommend")}/grid/${cards[1].id}/1", cards, vm.feedKey(Mode.HONGGUO, "recommend"))
        }
        pumpFrames()

        // Press MENU while focused on card -> opens card-specific ContextMenuModal.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(ModalKind.CONTEXT_MENU, (vm.remote as? RemoteState.Modal)?.kind)
        // Card title appears on both the card beneath and the ContextMenuModal header above.
        composeRule.onAllNodes(hasText("短剧视频二")).assertCountEquals(2)
        composeRule.onNode(hasText("立即播放", substring = true) and hasClickAction()).assertIsFocused()
        composeRule.onNode(hasText("进入作者主页", substring = true) and hasClickAction()).assertDoesNotExist()
        composeRule.onAllNodes(hasText("搜索红果短剧", substring = true) and hasClickAction()).assertCountEquals(2)
        composeRule.onNode(hasText("刷新当前列表", substring = true) and hasClickAction()).assertExists()
        composeRule.onNode(hasText("切换平台") and hasClickAction()).assertExists()

        // Pressing MENU again dismisses ContextMenuModal cleanly back to BrowseContent.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(RemoteState.BrowseContent, vm.remote)
        assertFalse(composeRule.activity.isFinishing)

        // On History page, focused card context menu offers "从历史记录移除".
        composeRule.runMain {
            vm.showPage(Page.HISTORY)
            vm.intent(UiIntent.EnterContent)
        }
        composeRule.waitUntil(timeoutMillis = 3_000) {
            ShadowLooper.idleMainLooper()
            vm.history is Load.Ready
        }
        pumpFrames()
        val histCard = vm.history.valueOrNull!!.first()
        composeRule.runMain {
            vm.intent(UiIntent.FocusedContent)
            vm.onCardFocused(histCard, "history/${histCard.source.id}/${histCard.id}/0", vm.history.valueOrNull!!, null)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()
        composeRule.onNode(hasText("从历史记录移除") and hasClickAction()).assertExists().performClick()
        composeRule.waitUntil(timeoutMillis = 3_000) {
            ShadowLooper.idleMainLooper()
            "hongguo:hist-1" in deletedHistoryQueries
        }
        assertEquals(RemoteState.BrowseContent, vm.remote)
    }

    @Test
    fun playerContextMenusOmitAllPlatformSwitchActions() {
        val vm = createReadyVm(Mode.HONGGUO)
        val players = listOf(
            RemoteState.ShortFeed(RemoteState.BrowseContent),
            RemoteState.LongPlayer(live = false, returnTo = RemoteState.BrowseContent),
        )
        for (state in players) {
            val actions = buildContextMenu(vm, state).actions
            assertFalse(actions.any { it.id == "switch_mode" || it.id.startsWith("switch_sibling:") })
            assertFalse(actions.any { "切换平台" in it.label || "切换同组平台" in it.label })
        }

        // Platform switching stays available outside a player.
        assertTrue(buildContextMenu(vm, RemoteState.BrowseRail).actions.any { it.id == "switch_mode" })
    }

    @Test
    fun playerMenusShowContextActionsWithoutPlatformSwitch() {
        val vm = createReadyVm(Mode.HONGGUO)
        // Start with danmaku disabled so DanmakuLayer's per-frame Canvas loop does not spin Robolectric waitForIdle().
        vm.updateSettings { it.copy(danmakuEnabled = false) }
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        pumpFrames()

        // 1. ShortFeed player MENU opens ActionDock without seek/download-cover/sleep/switch-mode entries.
        val shortSession = PlaySession(
            sessionId = "s-short-466",
            source = Mode.HONGGUO,
            id = "dy-play-1",
            title = "测试短视频",
            author = "姜姜",
            authorId = "sec-dy-1",
            streamUrl = server.url("/video.mp4").toString(),
            isVertical = true,
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD),
            actions = PlayActions(canLike = true, liked = true, canCollect = true, canFollow = true),
        )
        composeRule.runMain {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(shortSession, PlayRequest(Mode.HONGGUO, "dy-play-1"), startAtSec = 0)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()
        assertEquals(ShortPhase.ACTION_DOCK, (vm.remote as? RemoteState.ShortFeed)?.phase)
        composeRule.onNode(hasText("取消点赞") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("收藏") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("作者主页") and hasClickAction()).assertDoesNotExist()
        composeRule.onNode(hasText("弹幕：关") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("快进", substring = true) and hasClickAction()).assertDoesNotExist()
        composeRule.onNode(hasText("快退", substring = true) and hasClickAction()).assertDoesNotExist()
        composeRule.onNode(hasText("下载封面") and hasClickAction()).assertDoesNotExist()
        composeRule.onNode(hasText("定时") and hasClickAction()).assertDoesNotExist()
        composeRule.onNode(hasText("切换平台") and hasClickAction()).assertDoesNotExist()

        // Pressing Back dismisses ActionDock without exiting player.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as? RemoteState.ShortFeed)?.phase)

        // 2. The resolving-player drawer keeps its actions but has no platform switch.
        composeRule.runMain {
            vm.playback.close()
            vm.intent(UiIntent.ModeChosen)
            vm.intent(UiIntent.PlayLong(live = false))
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as? RemoteState.LongPlayer)?.phase)
        assertNull(vm.playback.session)
        composeRule.onNode(hasText("定时") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("切换平台") and hasClickAction()).assertDoesNotExist()
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(LongPhase.Playing, (vm.remote as? RemoteState.LongPlayer)?.phase)

        // 3. LongPlayer MENU opens BottomDrawer with danmaku/interact/sleep, without switch-mode.
        val longSession = PlaySession(
            sessionId = "s-long-466",
            source = Mode.BILI,
            id = "BV1long",
            title = "测试长视频",
            author = "UP主",
            streamUrl = server.url("/long.mp4").toString(),
            episodes = listOf(Episode(0, "ep1", "第1集"), Episode(1, "ep2", "第2集")),
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD),
            actions = PlayActions(canLike = true, canCollect = true),
        )
        composeRule.runMain {
            vm.intent(UiIntent.ModeChosen)
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(longSession, PlayRequest(Mode.BILI, "BV1long"), startAtSec = 0)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as? RemoteState.LongPlayer)?.phase)
        composeRule.onNode(hasText("弹幕") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("互动") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("定时") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("切换平台") and hasClickAction()).assertDoesNotExist()

        // Back dismisses BottomDrawer without leaving player.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(LongPhase.Playing, (vm.remote as? RemoteState.LongPlayer)?.phase)

        // Reopening the player menu still cannot reach the platform picker.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as? RemoteState.LongPlayer)?.phase)
        composeRule.onNode(hasText("切换平台") and hasClickAction()).assertDoesNotExist()
        assertFalse(vm.remote is RemoteState.ModePicker)
    }
}
