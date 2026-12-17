package dev.margbug.mydouyin.tv.ui

import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.ModesResponse
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Mode picker groups all 9 modes into Scheme B's 6 cards with remembered sub-modes and symmetrical rows. */
class ModePickerTest {
    @Test
    fun schemeBSixGroupsCoverAllElevenModesWithoutDuplicatesOrOmissions() {
        val groups = ModeGroup.entries
        assertEquals(6, groups.size)
        assertEquals(9, Mode.entries.size)
        assertEquals(
            listOf(
                ModeGroup.SHORT_VIDEO,
                ModeGroup.HONGGUO,
                ModeGroup.VIDEO_COMMUNITY,
                ModeGroup.VOD_DRAMA,
                ModeGroup.LIVE_HUB,
                ModeGroup.READ_LISTEN,
            ),
            groups,
        )

        val flattened = groups.flatMap { it.modes }
        assertEquals(Mode.entries.size, flattened.size)
        assertEquals(Mode.entries.toSet(), flattened.toSet())

        for (group in groups) {
            for (mode in group.modes) {
                assertEquals(group, ModeGroup.of(mode))
            }
        }

        assertEquals(listOf(Mode.RENREN, Mode.DONGPIAN, Mode.TVBOX), ModeGroup.VOD_DRAMA.modes)
        assertNull(ModeGroup.SHORT_VIDEO.siblingOf(Mode.DOUYIN))
        assertNull(ModeGroup.VIDEO_COMMUNITY.siblingOf(Mode.BILI))
        assertEquals(Mode.DONGPIAN, ModeGroup.VOD_DRAMA.siblingOf(Mode.RENREN))
        assertEquals(Mode.RENREN, ModeGroup.VOD_DRAMA.siblingOf(Mode.TVBOX))
        assertEquals(Mode.TVBOX, ModeGroup.VOD_DRAMA.siblingOf(Mode.DONGPIAN))
        assertEquals(listOf(Mode.DONGPIAN, Mode.TVBOX), ModeGroup.VOD_DRAMA.siblingsOf(Mode.RENREN))
        assertEquals(listOf(Mode.RENREN, Mode.DONGPIAN), ModeGroup.VOD_DRAMA.siblingsOf(Mode.TVBOX))
        assertEquals(listOf(Mode.RENREN, Mode.TVBOX), ModeGroup.VOD_DRAMA.siblingsOf(Mode.DONGPIAN))
        assertEquals(Mode.XIMALAYA, ModeGroup.READ_LISTEN.siblingOf(Mode.FANQIE))
        assertEquals(Mode.FANQIE, ModeGroup.READ_LISTEN.siblingOf(Mode.XIMALAYA))

        assertFalse(ModeGroup.HONGGUO.isMulti)
        assertNull(ModeGroup.HONGGUO.siblingOf(Mode.HONGGUO))
        assertTrue(ModeGroup.HONGGUO.siblingsOf(Mode.HONGGUO).isEmpty())
        assertFalse(ModeGroup.LIVE_HUB.isMulti)
        assertNull(ModeGroup.LIVE_HUB.siblingOf(Mode.LIVE))
        assertFalse(modeSupportsQrLogin(Mode.DONGPIAN))
    }

    @Test
    fun tvViewportsFitAllAvailableModesInTwoFourByTwoRowsWithinViewportWidth() {
        val modes = modePickerVisibleModes()
        assertEquals(Mode.available.size, modes.size)
        assertTrue(Mode.FANQIE in modes)
        assertTrue(Mode.XIMALAYA in modes)
        for (viewportWidth in listOf(640.dp, 853.dp, 960.dp)) {
            val available = viewportWidth - 16.dp
            val rows = modePickerRows(modes, available)
            assertEquals("viewport=$viewportWidth", 2, rows.size)
            assertEquals("viewport=$viewportWidth row0", 4, rows[0].size)
            assertEquals("viewport=$viewportWidth first row order", listOf(Mode.HONGGUO, Mode.BILI, Mode.RENREN, Mode.TVBOX), rows[0])
            assertEquals("viewport=$viewportWidth row1", 4, rows[1].size)
            assertEquals("viewport=$viewportWidth flatten", modes, rows.flatten())
            assertEquals("viewport=$viewportWidth last mode present", modes.last(), rows.last().last())
            val maxRowWidth = rows.maxOf { row ->
                MODE_PICKER_CARD_WIDTH.value * row.size + MODE_PICKER_H_SPACING.value * (row.size - 1)
            }
            assertTrue("viewport=$viewportWidth rowWidth=$maxRowWidth > $available", maxRowWidth <= available.value)
        }
    }

    @Test
    fun narrowTouchViewportsWrapWithoutHorizontalOverflow() {
        val modes = modePickerVisibleModes()
        val compactRows = modePickerRows(modes, 320.dp)
        assertEquals(2, compactRows.first().size)
        assertEquals(modes, compactRows.flatten())

        val phoneRows = modePickerRows(modes, 372.dp)
        assertEquals(3, phoneRows.first().size)
        assertEquals(modes, phoneRows.flatten())

        assertTrue(modePickerRows(emptyList(), 640.dp).isEmpty())
    }

    @Test
    fun initialFocusModeTargetsCurrentModeAndFallsBackToFirst() {
        val modes = modePickerVisibleModes()
        for (m in modes) {
            assertEquals("mode=$m", m, modePickerInitialFocusMode(modes, m))
        }
        assertEquals(Mode.HONGGUO, modePickerInitialFocusMode(listOf(Mode.HONGGUO, Mode.LIVE), Mode.XIMALAYA))
        assertNull(modePickerInitialFocusMode(emptyList(), Mode.FANQIE))
    }

    @Test
    fun visibleModesFilterHiddenAndFallbackWhenAllHidden() {
        val filtered = modePickerVisibleModes(setOf(Mode.DOUYIN, Mode.XIMALAYA))
        assertFalse(Mode.DOUYIN in filtered)
        assertFalse(Mode.XIMALAYA in filtered)
        assertEquals(Mode.available.size - 2, filtered.size)

        val fallback = modePickerVisibleModes(Mode.entries.toSet())
        assertEquals(modePickerVisibleModes(), fallback)
    }

    @Test
    fun rememberedSubModeDefaultsCleanlyUpdatesAcrossSiblingsAndRoundTripsPersistence() {
        val fresh = ModeGroupMemory()
        // Defaults to each group's first mode when current mode is elsewhere.
        assertEquals(Mode.DOUYIN, fresh.primaryMode(ModeGroup.SHORT_VIDEO, currentMode = Mode.HONGGUO))
        assertEquals(Mode.BILI, fresh.primaryMode(ModeGroup.VIDEO_COMMUNITY, currentMode = Mode.HONGGUO))
        assertEquals(Mode.RENREN, fresh.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.HONGGUO))
        assertEquals(Mode.FANQIE, fresh.primaryMode(ModeGroup.READ_LISTEN, currentMode = Mode.HONGGUO))

        // Active mode always wins for its own group even before remember() is called.
        assertEquals(Mode.TVBOX, fresh.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.TVBOX))

        // Choosing sibling modes updates memory and persists across switching to another group.
        val updated = fresh
            .remember(Mode.DONGPIAN)
            .remember(Mode.XIMALAYA)
            .remember(Mode.HONGGUO)

        assertEquals(Mode.DONGPIAN, updated.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.HONGGUO))
        assertEquals(Mode.XIMALAYA, updated.primaryMode(ModeGroup.READ_LISTEN, currentMode = Mode.HONGGUO))

        // Flipping back to the first sibling overwrites the remembered sub-mode for that group only.
        val flippedBack = updated.remember(Mode.RENREN)
        assertEquals(Mode.RENREN, flippedBack.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.LIVE))
        assertEquals(Mode.XIMALAYA, flippedBack.primaryMode(ModeGroup.READ_LISTEN, currentMode = Mode.LIVE))

        // Encode/decode round-trip preserves remembered modes and ignores invalid entries.
        val restored = ModeGroupMemory.decode(updated.encode())
        assertEquals(updated, restored)

        val sanitized = ModeGroupMemory.decode("SHORT_VIDEO=tiktok,BAD_GROUP=bili,VOD_DRAMA=douyin,READ_LISTEN=ximalaya,malformed")
        assertEquals(Mode.DOUYIN, sanitized.primaryMode(ModeGroup.SHORT_VIDEO, currentMode = Mode.HONGGUO))
        assertEquals(Mode.RENREN, sanitized.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.HONGGUO))
        assertEquals(Mode.XIMALAYA, sanitized.primaryMode(ModeGroup.READ_LISTEN, currentMode = Mode.HONGGUO))
    }

    @Test
    fun hidingModesFiltersGroupsCollapsesMultiGroupsAndSkipsHiddenRememberedModes() {
        val hidden = setOf(Mode.DOUYIN, Mode.FANQIE, Mode.XIMALAYA, Mode.LIVE, Mode.TVBOX)

        // Fully hidden groups disappear; partially hidden multi-mode groups stay visible with remaining siblings.
        val visibleGroups = ModeGroup.visibleGroups(hidden)
        assertEquals(
            listOf(
                ModeGroup.HONGGUO,
                ModeGroup.VIDEO_COMMUNITY,
                ModeGroup.VOD_DRAMA,
            ),
            visibleGroups,
        )
        assertTrue(ModeGroup.SHORT_VIDEO.visibleModes(hidden).isEmpty())

        // 3-mode VOD_DRAMA with TVBOX hidden cycles cleanly between RENREN and DONGPIAN.
        assertEquals(listOf(Mode.RENREN, Mode.DONGPIAN), ModeGroup.VOD_DRAMA.visibleModes(hidden))
        assertEquals(Mode.DONGPIAN, ModeGroup.VOD_DRAMA.siblingOf(Mode.RENREN, hidden))
        assertEquals(Mode.RENREN, ModeGroup.VOD_DRAMA.siblingOf(Mode.DONGPIAN, hidden))
        assertEquals(listOf(Mode.DONGPIAN), ModeGroup.VOD_DRAMA.siblingsOf(Mode.RENREN, hidden))

        assertEquals(listOf(Mode.BILI), ModeGroup.VIDEO_COMMUNITY.visibleModes(hidden))
        assertNull(ModeGroup.VIDEO_COMMUNITY.siblingOf(Mode.BILI, hidden))

        // Remembered hidden sub-mode falls back to the remaining visible sub-mode.
        val mem = ModeGroupMemory().remember(Mode.TVBOX)
        assertEquals(Mode.RENREN, mem.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.HONGGUO, hidden = hidden))
    }

    @Test
    fun dynamicRuntimePluginJoinsVodDramaCyclesSiblingsRemembersSubModeAndRespectsHiddenModes() {
        val novaJson = """
            {"modes":[
              {"id":"renren","name":"MyRenren","label":"人人视频","group":"vod_drama","accentColor":"#00B2FF","ready":true},
              {"id":"tvbox","name":"MyTV","label":"影视","group":"vod_drama","accentColor":"#0EA5E9","ready":true},
              {"id":"dongpian","name":"MyDongpian","label":"懂片帝","group":"vod_drama","accentColor":"#6366F1","ready":true,"isPlugin":true},
              {"id":"novavod","name":"NovaVOD","label":"新影视","group":"vod_drama","accentColor":"#8B5CF6","ready":true,"isPlugin":true,"capabilities":["home","detail","cookie_auth"],"iconUrl":"/api/v1/modes/novavod/icon"}
            ]}
        """.trimIndent()
        val modeInfos = CoreJson.decodeFromString(ModesResponse.serializer(), novaJson).modes
        val nova = Mode.of("novavod")
        val novaInfo = modeInfos.first { it.id == nova }

        assertEquals(0, nova.icon)
        assertFalse(modeSupportsQrLogin(nova, novaInfo))
        assertTrue(modeSupportsQrLogin(nova, novaInfo.copy(capabilities = listOf("qr_auth"))))

        assertEquals(ModeGroup.VOD_DRAMA, ModeGroup.of(nova, modeInfos))
        assertEquals(
            listOf(Mode.RENREN, Mode.DONGPIAN, Mode.TVBOX, nova),
            ModeGroup.VOD_DRAMA.modes(modeInfos),
        )
        assertEquals(nova, modePickerInitialFocusMode(modePickerVisibleModes(modeInfos = modeInfos), nova))

        // Sibling cycling across all 4 modes in VOD_DRAMA.
        assertEquals(Mode.DONGPIAN, ModeGroup.VOD_DRAMA.siblingOf(Mode.RENREN, modeInfos = modeInfos))
        assertEquals(Mode.TVBOX, ModeGroup.VOD_DRAMA.siblingOf(Mode.DONGPIAN, modeInfos = modeInfos))
        assertEquals(nova, ModeGroup.VOD_DRAMA.siblingOf(Mode.TVBOX, modeInfos = modeInfos))
        assertEquals(Mode.RENREN, ModeGroup.VOD_DRAMA.siblingOf(nova, modeInfos = modeInfos))
        assertEquals(
            listOf(Mode.RENREN, Mode.DONGPIAN, Mode.TVBOX),
            ModeGroup.VOD_DRAMA.siblingsOf(nova, modeInfos = modeInfos),
        )

        // Sub-mode memory remembers novavod across encode/decode (including cold boot before modeInfos load).
        val mem = ModeGroupMemory().remember(nova, modeInfos)
        assertEquals(nova, mem.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.HONGGUO, modeInfos = modeInfos))
        val coldDecoded = ModeGroupMemory.decode(mem.encode())
        assertEquals(nova, coldDecoded.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.HONGGUO, modeInfos = modeInfos))

        // Hiding novavod removes it from visible siblings and falls back remembered primaryMode cleanly.
        val hiddenNova = setOf(nova)
        assertEquals(
            listOf(Mode.RENREN, Mode.DONGPIAN, Mode.TVBOX),
            ModeGroup.VOD_DRAMA.visibleModes(hiddenNova, modeInfos),
        )
        assertEquals(Mode.TVBOX, ModeGroup.VOD_DRAMA.siblingOf(Mode.DONGPIAN, hiddenNova, modeInfos))
        assertEquals(
            Mode.RENREN,
            coldDecoded.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.HONGGUO, hidden = hiddenNova, modeInfos = modeInfos),
        )
    }
}
