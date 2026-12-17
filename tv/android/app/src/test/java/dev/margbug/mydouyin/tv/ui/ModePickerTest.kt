package dev.margbug.mydouyin.tv.ui

import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Mode
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Mode picker groups all 8 channels into Scheme B's 6 cards with remembered sub-modes and symmetrical rows. */
class ModePickerTest {
    @Test
    fun schemeBSixGroupsCoverAllEightChannelsWithoutDuplicatesOrOmissions() {
        val groups = ModeGroup.entries
        assertEquals(6, groups.size)
        assertEquals(8, Mode.entries.size)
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

        assertEquals(listOf(Mode.RENREN, Mode.TVBOX), ModeGroup.VOD_DRAMA.modes)
        assertNull(ModeGroup.SHORT_VIDEO.siblingOf(Mode.DOUYIN))
        assertNull(ModeGroup.VIDEO_COMMUNITY.siblingOf(Mode.BILI))
        assertEquals(Mode.TVBOX, ModeGroup.VOD_DRAMA.siblingOf(Mode.RENREN))
        assertEquals(Mode.RENREN, ModeGroup.VOD_DRAMA.siblingOf(Mode.TVBOX))
        assertEquals(listOf(Mode.TVBOX), ModeGroup.VOD_DRAMA.siblingsOf(Mode.RENREN))
        assertEquals(listOf(Mode.RENREN), ModeGroup.VOD_DRAMA.siblingsOf(Mode.TVBOX))
        assertEquals(Mode.XIMALAYA, ModeGroup.READ_LISTEN.siblingOf(Mode.FANQIE))
        assertEquals(Mode.FANQIE, ModeGroup.READ_LISTEN.siblingOf(Mode.XIMALAYA))

        assertFalse(ModeGroup.HONGGUO.isMulti)
        assertNull(ModeGroup.HONGGUO.siblingOf(Mode.HONGGUO))
        assertTrue(ModeGroup.HONGGUO.siblingsOf(Mode.HONGGUO).isEmpty())
        assertFalse(ModeGroup.LIVE_HUB.isMulti)
        assertNull(ModeGroup.LIVE_HUB.siblingOf(Mode.LIVE))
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
            .remember(Mode.TVBOX)
            .remember(Mode.XIMALAYA)
            .remember(Mode.HONGGUO)

        assertEquals(Mode.TVBOX, updated.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.HONGGUO))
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

        // 2-mode VOD_DRAMA with TVBOX hidden leaves only RENREN visible.
        assertEquals(listOf(Mode.RENREN), ModeGroup.VOD_DRAMA.visibleModes(hidden))
        assertNull(ModeGroup.VOD_DRAMA.siblingOf(Mode.RENREN, hidden))
        assertTrue(ModeGroup.VOD_DRAMA.siblingsOf(Mode.RENREN, hidden).isEmpty())

        assertEquals(listOf(Mode.BILI), ModeGroup.VIDEO_COMMUNITY.visibleModes(hidden))
        assertNull(ModeGroup.VIDEO_COMMUNITY.siblingOf(Mode.BILI, hidden))

        // Remembered hidden sub-mode falls back to the remaining visible sub-mode.
        val mem = ModeGroupMemory().remember(Mode.TVBOX)
        assertEquals(Mode.RENREN, mem.primaryMode(ModeGroup.VOD_DRAMA, currentMode = Mode.HONGGUO, hidden = hidden))
    }

}
