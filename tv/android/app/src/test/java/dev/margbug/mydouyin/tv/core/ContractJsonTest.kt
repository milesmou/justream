package dev.margbug.mydouyin.tv.core

import java.io.File
import kotlinx.serialization.KSerializer
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Every JSON wire fixture generated from Go's internal/core structs
 * (internal/core/testdata/contract_fixtures.json) must decode cleanly into the shell's models.
 */
class ContractJsonTest {
    private val fixtures: JsonObject by lazy {
        val file = generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "internal/core/testdata/contract_fixtures.json") }
            .first { it.exists() }
        CoreJson.parseToJsonElement(file.readText()).jsonObject
    }

    private fun raw(key: String): String =
        (fixtures[key] ?: error("missing fixture $key")).toString()

    private fun <T> fixture(key: String, s: KSerializer<T>): T =
        CoreJson.decodeFromString(s, raw(key))

    @Test
    fun startCoreConfigAndResult() {
        val cfg = fixture("startCoreConfig", CoreStartConfig.serializer())
        assertEquals("android-tv-uuid", cfg.deviceId)
        val reencoded = CoreJson.parseToJsonElement(CoreJson.encodeToString(CoreStartConfig.serializer(), cfg)) as JsonObject
        assertEquals(fixtures["startCoreConfig"]!!.jsonObject.keys, reencoded.keys)

        val ready = CoreRuntime.parse(raw("startCoreResult"))
        assertTrue(ready is CoreStart.Ready)
        val endpoint: CoreEndpoint = (ready as CoreStart.Ready).endpoint
        assertEquals("http://127.0.0.1:43210", endpoint.apiBaseUrl)
        assertTrue(CoreRuntime.parse("""{"error":"bind: address in use"}""") is CoreStart.Failed)
    }

    @Test
    fun errorBody() {
        val e: ErrorDetail = fixture("errorBody", ErrorBody.serializer()).error
        assertEquals("need_login", e.code)
        assertEquals(ErrorAction.LOGIN, e.action)
    }

    @Test
    fun domainModels() {
        val mode = fixture("modeInfo", ModeInfo.serializer())
        assertEquals(Mode.TVBOX, mode.id)
        assertEquals("#0EA5E9", mode.accentColor)
        val modes = fixture("modesResponse", ModesResponse.serializer()).modes
        assertEquals(listOf(Mode.TVBOX, Mode.LIVE), modes.map { it.id })

        val card = fixture("mediaCard", MediaCard.serializer())
        assertEquals(Mode.BILI, card.source)
        assertEquals(Aspect.LANDSCAPE, card.aspect)
        assertEquals(CoverFormat.AUTO, card.coverFormat)
        assertEquals(145, card.progressSec)

        val channelsResponse = fixture("channelsResponse", ChannelsResponse.serializer())
        val channels: List<ChannelTab> = channelsResponse.channels
        assertEquals(listOf(ChannelKind.SHELVES, ChannelKind.LIVE), channels.map { it.kind })

        val feed = fixture("feedPage", FeedPage.serializer())
        assertNull(feed.hero)
        assertEquals(Aspect.POSTER, feed.shelves.single().aspect)
        assertEquals("全部", feed.filters.single().options.single().label)

        val detail = fixture("detail", Detail.serializer())
        assertEquals("BV1xx411c7mD", detail.card!!.id)
        assertEquals(2700, detail.routes.single().episodes.single().durationSec)
        assertTrue(detail.routes.single().episodes.single().watched)
        assertTrue(detail.canCollect)
        assertNull(detail.postBody)
        val article = fixture("dynamicDetail", Detail.serializer()).postBody!!
        assertEquals(listOf("heading", "image", "quote"), article.blocks.map { it.kind })
        assertEquals("https://example.com/post.jpg", article.images[article.blocks[1].imageIndex])
        assertEquals(1.5f, article.blocks[1].ratio)
        assertEquals("https://example.com/", article.blocks.last().runs.single().url)

        val placeholderDetail = CoreJson.decodeFromString(Detail.serializer(), """{"card":{},"routes":[]}""")
        assertNull("placeholder card {} is read as absent", placeholderDetail.card)
    }

    @Test
    fun playRequestSessionProgressAndSocial() {
        val req = fixture("playRequest", PlayRequest.serializer())
        assertEquals(Mode.BILI, req.source)
        assertEquals("30280", req.audioQuality)
        val session = fixture("playSession", PlaySession.serializer())
        assertEquals("12345", session.authorId)
        assertEquals(req.audioQuality, session.audioQualities.single { it.active }.id)
        assertEquals(req.audioTrack, session.audioTracks.single { it.active }.id)
        assertEquals(listOf("ja.3", "en.4"), session.audioTracks.map { it.id })
        assertTrue(session.authorAvatar.contains("source=bili"))
        assertEquals(StreamType.HLS, session.streamKind)
        assertEquals(DanmakuMode.VOD, session.danmaku.mode)
        assertEquals(listOf("BV1"), session.routes.single { it.id == "season" }.episodes.map { it.id })
        assertEquals(Chapter("正文", 15, 90, "https://example.com/chapter.jpg"), session.chapters.single())
        assertTrue(session.subtitles.single().bilingual)
        assertEquals(SubtitleFormat.VTT, session.subtitles.single().format)
        val actions: PlayActions = session.actions
        assertEquals(1234L, actions.likeCount)
        assertEquals(listOf(321L, 456L, 78L), listOf(actions.coinCount, actions.favoriteCount, actions.shareCount))
        assertFalse(actions.coined)
        assertNull(session.nextCard)
        assertTrue(session.seekPreviewEndpoint.startsWith("/api/v1/seek-preview?"))
        val preview = fixture("seekPreview", SeekPreview.serializer())
        assertEquals(listOf(3, 10, 10, 160, 90), listOf(preview.count, preview.cols, preview.rows, preview.width, preview.height))
        assertEquals(listOf(0L, 4000L, 8000L), preview.timesMs)
        assertTrue(preview.sheets.single().contains("source=bili"))
        assertEquals(session, CoreJson.decodeFromString(PlaySession.serializer(), CoreJson.encodeToString(PlaySession.serializer(), session)))

        val progress = fixture("progressReport", ProgressReport.serializer())
        assertEquals("sess-1", progress.sessionId)
        assertEquals(145, progress.positionSec)

        val interact = fixture("interaction", InteractRequest.serializer())
        assertEquals(InteractAction.LIKE, interact.action)
        assertTrue(interact.on)

        val comments = fixture("commentPage", CommentPage.serializer())
        val comment: Comment = comments.items.single()
        assertEquals("c1", comment.id)
        assertEquals("https://example.com/comment.jpg", comment.images.single())
        assertEquals("https://example.com/reply.jpg", comment.replies.single().images.single())
        assertTrue(comments.hasMore)
        assertEquals(26000L, comments.total)
        assertFalse(comments.canPost)
        assertEquals(listOf("广东", "作者"), listOf(comment.location, comment.replyTo))
        assertTrue(comment.liked && comment.pinned && comment.vip && comment.isAuthor)
        assertEquals(6, comment.level)
        assertEquals(CommentSegment("emote", "[doge]", "https://example.com/doge.png", size = 2), comment.segments[1])
        val reply: CommentReply = comment.replies.single()
        assertEquals(listOf("r1", "https://example.com/avatar.jpg", "观众", "刚刚", "浙江"), listOf(reply.id, reply.avatar, reply.replyTo, reply.timeText, reply.location))
        assertEquals(2L, reply.likeCount)
        assertEquals("mention", reply.segments.first().kind)

        val postReq = fixture("commentPostRequest", CommentPostRequest.serializer())
        assertEquals(CommentPostRequest("BV1xx411c7mD", "回复一下", "c1", "r1"), postReq)
        assertEquals(fixtures["commentPostRequest"], CoreJson.parseToJsonElement(CoreJson.encodeToString(CommentPostRequest.serializer(), postReq)))
        // A top-level comment leaves the reply fields out, as Go's omitempty does.
        val topLevel = CoreJson.parseToJsonElement(CoreJson.encodeToString(CommentPostRequest.serializer(), CommentPostRequest("BV1", "hi"))).jsonObject
        assertEquals(setOf("id", "text"), topLevel.keys)
        val likeReq = fixture("commentLikeRequest", CommentLikeRequest.serializer())
        assertEquals(fixtures["commentLikeRequest"], CoreJson.parseToJsonElement(CoreJson.encodeToString(CommentLikeRequest.serializer(), likeReq)))
        assertTrue(fixture("commentLikeResult", CommentLikeResult.serializer()).liked)
        val panel = fixture("emotePanel", EmotePanel.serializer())
        val emotePkg: EmotePackage = panel.packages.first()
        assertEquals(Emote("[doge]", "https://example.com/doge.png"), emotePkg.emotes.single())
        assertTrue(panel.packages[1].text)
        assertEquals("", panel.packages[1].emotes.single().url)

        val search = fixture("searchResponse", SearchResponse.serializer())
        assertEquals(Mode.BILI, search.sections.single().source)
        assertEquals("video", search.sections.single().kind)
        assertEquals("2", search.sections.single().nextCursor)
        val tvboxSearch = fixture("tvboxSearch", SearchSection.serializer())
        assertEquals(Mode.TVBOX, tvboxSearch.source)

        val danmaku: DanmakuItem = fixture("danmakuPage", DanmakuPage.serializer()).items.single()
        assertEquals("前方高能", danmaku.text)
        assertEquals("观众A" to "荣誉 8", danmaku.user to danmaku.badge)

        val qrStart = fixture("qrStart", QrStart.serializer())
        assertEquals(5, qrStart.pollIntervalSec)

        val qrPoll = fixture("qrPoll", QrPoll.serializer())
        assertEquals("https://example.com/qr-refreshed", qrPoll.qrUrl)
        assertTrue(qrPoll.slowDown)
    }

    @Test
    fun healthHistorySourcesAndAuthModels() {
        val health = fixture("health", Health.serializer())
        assertTrue(health.ok)

        val update = fixture("tvUpdate", TvUpdate.serializer())
        assertTrue(update.newer)
        assertEquals("0.2.91", update.latest)
        assertEquals("justream-tv-0.2.91-arm64-v8a.apk", update.asset)
        val download = fixture("tvDownload", TvDownload.serializer())
        assertEquals("ready", download.state)
        assertEquals(18145861L, download.total)
        assertTrue(download.path.endsWith("/cache/core/update/1/justream-tv-0.2.91-arm64-v8a.apk"))

        val suggest = fixture("suggestResponse", SuggestResponse.serializer())
        assertEquals(listOf("三体"), suggest.suggestions)

        val history = fixture("historyResponse", HistoryResponse.serializer())
        assertEquals("BV1xx411c7mD", history.items.single().id)

        val sources = fixture("tvboxSources", TvboxSources.serializer())
        assertEquals("sub-1", sources.activeSubId)
        assertEquals("sub-1", sources.subscriptions.single().id)
        val site: TvboxSiteSummary = sources.sites.single()
        assertEquals(TvboxSiteSummary("cms", "测试站", "CMS", searchable = true, active = true), site)
        assertTrue(sources.filterAds)
        val addSub = fixture("addSourceRequest", AddSourceRequest.serializer())
        assertEquals(listOf("sub", "主源", "AptvPlayer/1.4.10"), listOf(addSub.kind, addSub.name, addSub.userAgent))
        val sentSub = CoreJson.parseToJsonElement(CoreJson.encodeToString(AddSourceRequest.serializer(), addSub)).jsonObject
        fixtures["addSourceRequest"]!!.jsonObject.forEach { (k, v) -> assertEquals(k, v, sentSub[k]) }

        val auth = fixture("authStatus", AuthStatus.serializer())
        val biliAuth: AuthModeStatus = auth.modes["bili"]!!
        assertTrue(biliAuth.signedIn)
        assertEquals("user1", biliAuth.account)
        assertTrue(biliAuth.canQr && !biliAuth.canImport)
        assertTrue(auth.modes["live"]!!.canImport)
    }

    @Test
    fun tvSkipRule() {
        val skip = fixture("tvSkipRule", TvSkipRule.serializer())
        assertEquals(fixtures["tvSkipRule"], CoreJson.parseToJsonElement(CoreJson.encodeToString(TvSkipRule.serializer(), skip)))
    }

    @Test
    fun everyEventTypeParses() {
        val frames = mapOf(
            """{"type":"auth.updated","payload":{"mode":"bili","signedIn":true,"account":"u"}}""" to CoreEvent.AuthUpdated(Mode.BILI, true, "u"),
            """{"type":"auth.updated","payload":{"mode":"ximalaya","signedIn":true,"account":"客厅听友"}}""" to CoreEvent.AuthUpdated(Mode.of("ximalaya"), true, "客厅听友"),
            """{"type":"toast","payload":{"message":"已添加","level":"warn"}}""" to CoreEvent.Toast("已添加", ToastLevel.WARN),
            """{"type":"future.thing","payload":{}}""" to CoreEvent.Unknown("future.thing"),
        )
        frames.forEach { (frame, expected) -> assertEquals(frame, expected, CoreEvent.parse(frame)) }

        assertTrue(CoreEvent.parse("""{"type":"auth.updated","payload":{}}""") is CoreEvent.Unknown)
        assertTrue(CoreEvent.parse("not json") is CoreEvent.Unknown)
    }

    @Test
    fun danmakuAcceptsBilibiliNumbersAndStrings() {
        val page = CoreJson.decodeFromString(
            DanmakuPage.serializer(),
            """{"items":[{"timeSec":1.5,"text":"前方高能","color":16711680,"mode":5,"size":25},{"timeSec":2,"text":"hi","color":"#00ff00","mode":"scroll"}]}""",
        )
        assertEquals("16711680", page.items[0].color)
        assertEquals("5", page.items[0].mode)
        assertEquals("#00ff00", page.items[1].color)
    }

    /** Go encodes nil slices, maps and pointers as null, and empty strings for unset enums. */
    @Test
    fun goStyleNullsAndEmptyStrings() {
        val page = CoreJson.decodeFromString(
            FeedPage.serializer(),
            """{"hero":null,"shelves":[{"id":"s","title":"t","aspect":"","items":null,"hasMore":false,"cursor":""}],"items":null,"filters":null,"nextCursor":"","hasMore":false}""",
        )
        assertEquals(Aspect.LANDSCAPE, page.shelves.single().aspect)
        assertTrue(page.items.isEmpty())
        val card = CoreJson.decodeFromString(
            MediaCard.serializer(),
            """{"source":"tvbox","id":"a","coverFormat":"","aspect":"2:3","watchedAt":null,"extra":null,"episode":3}""",
        )
        assertEquals(CoverFormat.AUTO, card.coverFormat)
        assertEquals("1-based episode number → 0-based index", 2, card.episodeIndex)
        assertEquals(0, MediaCard(source = Mode.TVBOX, id = "x").episodeIndex)
    }

    /** PUT /api/v1/settings replaces the whole object: every Go Settings field must survive a round trip. */
    @Test
    fun settingsRoundTripTheCoreFieldNames() {
        val core = fixtures["settings"]!!.jsonObject
        val s = CoreJson.decodeFromString(TvSettings.serializer(), core.toString())
        assertEquals(listOf("剧透"), s.danmakuBlock)
        assertEquals(VideoScaleMode.FIT_CENTER, s.shortVideoScale)
        assertEquals(Mode.HONGGUO, s.defaultMode)
        assertTrue(s.allowAdSources)
        // Settings saved before #748 keep filling the danmaku area.
        assertEquals(0, CoreJson.decodeFromString(TvSettings.serializer(), "{}").danmakuLines)
        assertEquals("flac", s.biliAudioQuality)
        assertEquals(2.5f, s.defaultSpeed)
        assertEquals(listOf(Mode.RENREN), s.hiddenModes)
        assertTrue(s.newModesDisabled)
        assertEquals(Mode.available, s.knownModes)
        assertEquals(TapToPause.SINGLE, s.tapToPause)
        assertTrue(s.backgroundPlayback)
        val back = CoreJson.parseToJsonElement(CoreJson.encodeToString(TvSettings.serializer(), s)) as JsonObject
        assertEquals(core.keys, back.keys)
        core.forEach { (k, v) ->
            val a = (v as? kotlinx.serialization.json.JsonPrimitive)?.content?.toDoubleOrNull()
            val b = (back[k] as? kotlinx.serialization.json.JsonPrimitive)?.content?.toDoubleOrNull()
            if (a != null && b != null) assertEquals(k, a, b, 1e-6) else assertEquals(k, v, back[k])
        }

        for (mode in VideoScaleMode.entries) {
            val encoded = CoreJson.encodeToString(TvSettings.serializer(), s.copy(shortVideoScale = mode))
            val obj = CoreJson.parseToJsonElement(encoded).jsonObject
            assertEquals(mode.id, obj["shortVideoScale"]!!.jsonPrimitive.content)
            val decoded = CoreJson.decodeFromString(TvSettings.serializer(), encoded)
            assertEquals(mode, decoded.shortVideoScale)
        }

        // Legacy JSON without #414 visibility or #519 shortVideoScale fields decodes cleanly to defaults.
        val legacy = CoreJson.decodeFromString(TvSettings.serializer(), """{"theme":"dark","defaultMode":"bili"}""")
        assertEquals(Mode.BILI, legacy.defaultMode)
        assertEquals(VideoScaleMode.FIT_CENTER, legacy.shortVideoScale)
        assertTrue(legacy.hiddenModes.isEmpty())
        assertFalse(legacy.newModesDisabled)
        assertTrue(legacy.knownModes.isEmpty())
        assertEquals(TapToPause.DOUBLE, legacy.tapToPause)
        assertFalse(legacy.backgroundPlayback)

        // Unknown or blank shortVideoScale values coerce safely to FIT_CENTER.
        val unknownScale = CoreJson.decodeFromString(TvSettings.serializer(), """{"shortVideoScale":"future_mode"}""")
        assertEquals(VideoScaleMode.FIT_CENTER, unknownScale.shortVideoScale)
        val emptyScale = CoreJson.decodeFromString(TvSettings.serializer(), """{"shortVideoScale":""}""")
        assertEquals(VideoScaleMode.FIT_CENTER, emptyScale.shortVideoScale)
    }

    /** The core decodes `card.watchedAt` as Go `*time.Time`: an empty string would fail the whole report. */
    @Test
    fun progressReportNeverSendsAnEmptyTime() {
        val report = ProgressReport(sessionId = "s", source = Mode.BILI, id = "BV1", positionSec = 10, durationSec = 60, flush = true, card = MediaCard(source = Mode.BILI, id = "BV1", title = "t"))
        val json = CoreJson.parseToJsonElement(CoreJson.encodeToString(ProgressReport.serializer(), report)) as JsonObject
        assertFalse((json["card"] as JsonObject).containsKey("watchedAt"))
        assertEquals("t", (json["card"] as JsonObject)["title"]!!.jsonPrimitive.content)
        assertEquals("true", json["flush"]!!.jsonPrimitive.content)

        val resCard = CoreJson.decodeFromString(
            MediaCard.serializer(),
            """{"source":"hongguo","id":"7300010","extra":{"isReservation":true,"reservationOnline":true,"subscribeItemId":"990010"}}""",
        )
        assertTrue(resCard.isHongguoReservation)
        assertTrue(resCard.hongguoReservationOnline)
        assertEquals("990010", resCard.hongguoSubscribeItemId)
    }

    @Test
    fun tvboxSourcesCarrySkippedType3() {
        val s = CoreJson.decodeFromString(TvboxSources.serializer(), """{"subscriptions":[],"disks":null,"lives":[],"activeSubId":"","tmdbKey":"","sites":[],"skippedType3":["csp_XBPQ","csp_Bili"],"engineUrl":"","filterAds":true}""")
        assertEquals(listOf("csp_XBPQ", "csp_Bili"), s.skippedType3)
    }

    /** The core's spider.init script is an expression; it is inlined (no eval, which CSP may block). */
    @Test
    fun unknownFieldsAndMissingOptionalsAreTolerated() {
        val card = CoreJson.decodeFromString(MediaCard.serializer(), """{"source":"hongguo","id":"d1","aspect":"9:16","coverFormat":"heic","newField":42}""")
        assertEquals(Aspect.VERTICAL, card.aspect)
        assertEquals(CoverFormat.HEIC, card.coverFormat)
        assertFalse(card.isLive)
        val detail = CoreJson.decodeFromString(Detail.serializer(), """{"card":{"source":"renren","id":"r1","title":"t"},"routes":[]}""")
        assertEquals("r1", detail.card!!.id)
    }

    @Test
    fun retiredSourcesCannotBeSelected() {
        assertNull(Mode.fromId("ximalaya"))
        assertNull(Mode.fromId("fanqie"))
    }

    @Test
    fun fixedChannelsRejectRemovedModes() {
        assertEquals(5, Mode.entries.size)
        assertNull(Mode.fromId("douyin"))
        assertEquals(Mode.entries, Mode.available)
        assertNull(Mode.fromId("dongpian"))
        assertNull(Mode.fromId("novavod"))

        val legacyDongpian = Mode.of("dongpian")
        assertEquals("dongpian", legacyDongpian.id)
        assertEquals(0, legacyDongpian.icon)
        assertFalse(legacyDongpian in Mode.entries)
        val legacyCard = CoreJson.decodeFromString(
            MediaCard.serializer(),
            """{"source":"dongpian","id":"av1","title":"旧条目"}""",
        )
        assertEquals(legacyDongpian, legacyCard.source)

        val info = CoreJson.decodeFromString(
            ModeInfo.serializer(),
            """{"id":"tvbox","name":"MyTV","label":"影视","accentColor":"#0EA5E9","ready":true,"capabilities":["search"],"iconUrl":"/icon","isPlugin":true}""",
        )
        assertEquals(Mode.TVBOX, info.id)
        assertEquals("MyTV", info.name)
    }

    @Test
    fun tvboxAddSourceAndCustomUserAgentRoundTrip() {
        val req = AddSourceRequest(
            kind = "sub",
            name = "家用订阅",
            url = "https://box.example/tv.json",
            userAgent = "AptvPlayer/1.4.10",
        )
        val encoded = CoreJson.encodeToString(AddSourceRequest.serializer(), req)
        val reqObj = CoreJson.parseToJsonElement(encoded).jsonObject
        assertEquals("sub", reqObj["kind"]!!.jsonPrimitive.content)
        assertEquals("AptvPlayer/1.4.10", reqObj["userAgent"]!!.jsonPrimitive.content)
        assertEquals(req, CoreJson.decodeFromString(AddSourceRequest.serializer(), encoded))

        val res = CoreJson.decodeFromString(
            AddSourceResult.serializer(),
            """{"id":"sub-1","kind":"sub","name":"家用订阅"}""",
        )
        assertEquals("sub-1", res.id)
        assertEquals("sub", res.kind)
        assertEquals("家用订阅", res.name)

        val sources = CoreJson.decodeFromString(
            TvboxSources.serializer(),
            """{"subscriptions":[{"id":"sub-1","name":"订阅","url":"https://box.example/tv.json","userAgent":"SubUA/1.0","active":true}],"activeSubId":"sub-1","tmdbKey":""}""",
        )
        assertEquals("SubUA/1.0", sources.subscriptions.single().userAgent)
    }

}
