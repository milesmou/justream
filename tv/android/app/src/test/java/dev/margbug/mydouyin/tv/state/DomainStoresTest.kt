package dev.margbug.mydouyin.tv.state

import android.content.SharedPreferences
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.HistoryResponse
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.RouteOption
import dev.margbug.mydouyin.tv.core.SourceEntry
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.TvboxSources
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.player.buildPlayerHudModel
import dev.margbug.mydouyin.tv.player.formatPlaybackTimePair
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.ui.BUILTIN_CINEFLOW_URL
import dev.margbug.mydouyin.tv.ui.FOCUS_FIRST
import dev.margbug.mydouyin.tv.ui.FeedState
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.SleepTimerPreset
import dev.margbug.mydouyin.tv.ui.SleepTimerState
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Pure JVM tests for the Phase 2 extracted domain stores and shared player HUD model. */
class DomainStoresTest {

    @Test
    fun accountStoreRollsBackOptimisticSettingsOnCoreFailure() = runBlocking {
        val server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse =
                MockResponse().setResponseCode(500).setBody("""{"code":"internal","message":"save failed"}""")
        }
        server.start()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        val client = CoreClient(CoreEndpoint(server.url("/").toString(), "tok"))
        var errorSeen: Throwable? = null
        try {
            val store = AccountAndSourceStore(
                scope = scope,
                clientProvider = { client },
                showsTv = { false },
                remoteState = { RemoteState.BrowseContent },
                modeInfoOf = { ModeInfo(it) },
                dispatchIntent = {},
                onSettingsApplied = { _, _ -> },
                onSyncSeamlessAutoAdvance = {},
                onReloadModes = {},
                onInvalidateMode = {},
                onReloadChannels = {},
                showToast = { _, _ -> },
                showError = { errorSeen = it },
            )
            store.setLoadedSettings(TvSettings(danmakuEnabled = true))
            store.updateSettings { it.copy(danmakuEnabled = false) }
            awaitCondition { errorSeen != null }
            assertTrue("failed save should roll back optimistic settings", store.settings.danmakuEnabled)
        } finally {
            scope.cancel()
            client.http.dispatcher.executorService.shutdown()
            server.shutdown()
        }
    }

    @Test
    fun accountStoreRejectsBlankSourceUrlAndActivatesExistingCineFlow() = runBlocking {
        val server = MockWebServer()
        val paths = mutableListOf<String>()
        val cineflow = SourceEntry(id = "sub-cf", name = "CineFlow 内置源", url = BUILTIN_CINEFLOW_URL, kind = "sub")
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl!!.encodedPath
                paths += path
                return when (path) {
                    "/api/v1/tvbox/sources" -> MockResponse().setBody(
                        CoreJson.encodeToString(TvboxSources(subscriptions = listOf(cineflow))),
                    )
                    "/api/v1/tvbox/sources/sub-cf/activate" -> MockResponse().setBody("""{"ok":true}""")
                    else -> MockResponse().setBody("{}")
                }
            }
        }
        server.start()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        val client = CoreClient(CoreEndpoint(server.url("/").toString(), "tok"))
        val toasts = mutableListOf<String>()
        var blankError = ""
        try {
            val store = AccountAndSourceStore(
                scope = scope,
                clientProvider = { client },
                showsTv = { true },
                remoteState = { RemoteState.BrowseContent },
                modeInfoOf = { ModeInfo(it) },
                dispatchIntent = {},
                onSettingsApplied = { _, _ -> },
                onSyncSeamlessAutoAdvance = {},
                onReloadModes = {},
                onInvalidateMode = {},
                onReloadChannels = {},
                showToast = { msg, _ -> toasts += msg },
                showError = {},
            )
            store.addSource(kind = "sub", name = "Empty", url = "   ", onError = { blankError = it })
            assertEquals("请填写片源地址", blankError)
            assertTrue("blank url must not call core", paths.isEmpty())

            store.refreshSources()
            awaitCondition { store.sources is Load.Ready }
            store.addBuiltinCineFlowSource()
            awaitCondition { "/api/v1/tvbox/sources/sub-cf/activate" in paths }
            assertTrue("existing CineFlow source should activate instead of re-adding", toasts.any { it.contains("已切换片源") })
        } finally {
            scope.cancel()
            client.http.dispatcher.executorService.shutdown()
            server.shutdown()
        }
    }

    @Test
    fun libraryStoreLockedSearchRestoresReturnPageAndFocus() {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        var page = Page.FEED
        var exitDest: Page? = null
        var exitRestore: String? = null
        try {
            val store = LibraryStore(
                scope = scope,
                clientProvider = { null },
                activeMode = { Mode.BILI },
                activePage = { page },
                showPage = { page = it },
                onEnterLockedSearch = { _, _ -> page = Page.SEARCH },
                onExitLockedSearch = { dest, restore ->
                    exitDest = dest
                    exitRestore = restore
                    page = dest
                },
                currentCardFocusKey = { "card:bili:BV1" },
                onAppendSearchQueue = { _, _ -> },
                onRefreshHongguoTrackFeed = {},
                onPruneHongguoTrackFilter = { _, _ -> },
                onEndHistoryPicksFocus = {},
                showToast = { _, _ -> },
                showError = {},
            )
            store.openModeSearch(Mode.BILI, Page.FEED)
            assertEquals(Page.SEARCH, page)
            assertEquals(Mode.BILI, store.search.lockedMode)

            assertTrue(store.exitModeSearch())
            assertEquals(Page.FEED, exitDest)
            assertEquals("card:bili:BV1", exitRestore)
            assertNull(store.search.lockedMode)
            assertFalse("exiting unlocked search is a no-op", store.exitModeSearch())
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun libraryStoreHistoryPicksToggleAllAndExit() = runBlocking {
        val server = MockWebServer()
        val c1 = MediaCard(Mode.BILI, "BV1", "Video 1")
        val c2 = MediaCard(Mode.HONGGUO, "hg1", "Drama 1")
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse =
                MockResponse().setBody(CoreJson.encodeToString(HistoryResponse(items = listOf(c1, c2))))
        }
        server.start()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        val client = CoreClient(CoreEndpoint(server.url("/").toString(), "tok"))
        var endedAfterDelete: Boolean? = null
        try {
            val store = LibraryStore(
                scope = scope,
                clientProvider = { client },
                activeMode = { Mode.HONGGUO },
                activePage = { Page.HISTORY },
                showPage = {},
                onEnterLockedSearch = { _, _ -> },
                onExitLockedSearch = { _, _ -> },
                currentCardFocusKey = { null },
                onAppendSearchQueue = { _, _ -> },
                onRefreshHongguoTrackFeed = {},
                onPruneHongguoTrackFilter = { _, _ -> },
                onEndHistoryPicksFocus = { endedAfterDelete = it },
                showToast = { _, _ -> },
                showError = {},
            )
            store.refreshHistory()
            awaitCondition { store.history.valueOrNull?.size == 2 }

            store.startHistoryPicks(c1)
            assertEquals(setOf("bili:BV1"), store.historyPicks)
            store.toggleAllHistoryPicks()
            assertEquals(setOf("bili:BV1", "hongguo:hg1"), store.historyPicks)
            store.toggleAllHistoryPicks()
            assertEquals(emptySet<String>(), store.historyPicks)
            store.toggleHistoryPick(c2)
            assertEquals(setOf("hongguo:hg1"), store.historyPicks)

            store.endHistoryPicks(afterDelete = false)
            assertNull(store.historyPicks)
            assertEquals(false, endedAfterDelete)
        } finally {
            scope.cancel()
            client.http.dispatcher.executorService.shutdown()
            server.shutdown()
        }
    }

    @Test
    fun browseStoreUpdatesSignedInHeroFollowAndPrunesTrackFilter() {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        var searchResetCount = 0
        try {
            val store = BrowseStore(
                scope = scope,
                prefs = FakeSharedPreferences(),
                clientProvider = { null },
                hiddenModesProvider = { emptySet() },
                playingFeedKeyProvider = { null },
                onAppendFeedQueue = { _, _ -> },
                onModeChangedResetSearch = { searchResetCount++ },
                onClearSearchLock = {},
                onRefreshSources = {},
                onResetCardFocus = {},
                showToast = { _, _ -> },
                showError = {},
            )
            store.selectMode(Mode.BILI)
            assertEquals(Mode.BILI, store.mode)
            assertEquals(1, searchResetCount)

            store.updateModeSignedIn(Mode.BILI, signedIn = true)
            assertTrue(store.modeInfo(Mode.BILI).signedIn)

            val trackKey = store.feedKey(Mode.HONGGUO, "track")
            val kept = MediaCard(Mode.HONGGUO, "s1", "Kept")
            val removed = MediaCard(Mode.HONGGUO, "s2", "Removed")
            val authorHero = MediaCard(Mode.BILI, "user:42", "Author")
            store.feeds[trackKey] = FeedState(
                load = Load.Ready(FeedPage(hero = authorHero, items = listOf(kept, removed))),
                filter = mapOf("track" to "recent"),
            )
            store.updateFeedHeroFollowed(trackKey, followed = true)
            assertEquals(
                true,
                store.feeds[trackKey]?.load?.valueOrNull?.hero?.extra?.get("followed")?.jsonPrimitive?.booleanOrNull,
            )

            store.pruneHongguoTrackFilter("recent") { it.id == "s2" }
            assertEquals(listOf(kept), store.feeds[trackKey]?.load?.valueOrNull?.items)

            store.evictFeeds(listOf(trackKey))
            assertNull(store.feeds[trackKey])
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun playerHudModelBuildsConsistentVodAndLiveMetadata() {
        val vodSession = PlaySession(
            sessionId = "s-vod",
            source = Mode.TVBOX,
            id = "mv-1",
            title = "长剧示例",
            subtitle = "HD",
            author = "官源",
            cover = "https://example.com/c.jpg",
            streamUrl = "https://example.com/a.m3u8",
            qualities = listOf(
                QualityOption("1080", "1080P", active = true),
                QualityOption("720", "720P", active = false),
            ),
            routes = listOf(
                RouteOption("r1", "线路一", active = true),
                RouteOption("r2", "线路二", active = false),
            ),
            episodes = listOf(
                Episode(index = 0, id = "e1", title = "第1集"),
                Episode(index = 1, id = "e2", title = "第2集"),
            ),
            currentEpisodeIndex = 1,
            danmaku = DanmakuInfo(supported = true),
        )
        val vodHud = buildPlayerHudModel(
            session = vodSession,
            fallbackCard = null,
            isPlaying = true,
            speed = 1.5f,
            danmakuEnabled = true,
            sleepTimerState = SleepTimerState.Countdown(SleepTimerPreset.MIN_30, 900),
            hasEmbeddedSubtitles = true,
            shortVideoScale = VideoScaleMode.CROP_ZOOM,
        )
        assertEquals("长剧示例", vodHud.title)
        assertEquals("HD · 官源", vodHud.subtitle)
        assertEquals("第2集", vodHud.episodePill)
        assertEquals("1080P · 线路一", vodHud.qualityAndRouteSummary)
        assertEquals("1.5×", vodHud.speedLabel)
        assertEquals("1.5x", vodHud.compactSpeedLabel)
        assertTrue(vodHud.hasMultipleEpisodes)
        assertTrue(vodHud.hasSubtitles)
        assertTrue(vodHud.danmakuSupported)
        assertTrue(vodHud.sleepTimerActive)
        assertTrue(vodHud.canDownloadCover)
        assertTrue(vodHud.canOpenDetail)
        assertEquals("01:05/02:30", formatPlaybackTimePair(65_000L, 150_000L, isLive = false, compact = true))
        assertEquals("01:05 / 02:30", formatPlaybackTimePair(65_000L, 150_000L, isLive = false, compact = false))

        val liveSession = PlaySession(
            sessionId = "s-live",
            source = Mode.LIVE,
            id = "room-9",
            title = "直播间",
            author = "主播A",
            isLive = true,
            streamUrl = "https://example.com/live.flv",
        )
        val liveHud = buildPlayerHudModel(
            session = liveSession,
            fallbackCard = null,
            isPlaying = true,
            speed = 1f,
            danmakuEnabled = false,
            sleepTimerState = SleepTimerState.Off,
            hasEmbeddedSubtitles = false,
        )
        assertTrue(liveHud.isLive)
        assertEquals("LIVE", liveHud.episodePill)
        assertEquals("倍速", liveHud.compactSpeedLabel)
        assertFalse(liveHud.canOpenDetail)
        assertFalse(liveHud.sleepTimerActive)
        assertEquals("LIVE · 实时直连", formatPlaybackTimePair(0L, 0L, isLive = true, compact = true))
        assertEquals("直播中", formatPlaybackTimePair(0L, 0L, isLive = true, compact = false))
    }

    private suspend fun awaitCondition(timeoutMs: Long = 3_000L, check: () -> Boolean) {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (!check() && System.currentTimeMillis() < deadline) {
            delay(20)
        }
        assertTrue("condition did not become true within ${timeoutMs}ms", check())
    }
}

private class FakeSharedPreferences : SharedPreferences {
    private val map = linkedMapOf<String, Any?>()
    override fun getAll(): MutableMap<String, *> = map
    override fun getString(key: String?, defValue: String?): String? = map[key] as? String ?: defValue
    @Suppress("UNCHECKED_CAST")
    override fun getStringSet(key: String?, defValues: MutableSet<String>?): MutableSet<String>? =
        map[key] as? MutableSet<String> ?: defValues
    override fun getInt(key: String?, defValue: Int): Int = map[key] as? Int ?: defValue
    override fun getLong(key: String?, defValue: Long): Long = map[key] as? Long ?: defValue
    override fun getFloat(key: String?, defValue: Float): Float = map[key] as? Float ?: defValue
    override fun getBoolean(key: String?, defValue: Boolean): Boolean = map[key] as? Boolean ?: defValue
    override fun contains(key: String?): Boolean = map.containsKey(key)
    override fun registerOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
    override fun unregisterOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
    override fun edit(): SharedPreferences.Editor = object : SharedPreferences.Editor {
        override fun putString(key: String?, value: String?) = apply { if (key != null) map[key] = value }
        override fun putStringSet(key: String?, values: MutableSet<String>?) = apply { if (key != null) map[key] = values }
        override fun putInt(key: String?, value: Int) = apply { if (key != null) map[key] = value }
        override fun putLong(key: String?, value: Long) = apply { if (key != null) map[key] = value }
        override fun putFloat(key: String?, value: Float) = apply { if (key != null) map[key] = value }
        override fun putBoolean(key: String?, value: Boolean) = apply { if (key != null) map[key] = value }
        override fun remove(key: String?) = apply { map.remove(key) }
        override fun clear() = apply { map.clear() }
        override fun commit(): Boolean = true
        override fun apply() = Unit
    }
}
