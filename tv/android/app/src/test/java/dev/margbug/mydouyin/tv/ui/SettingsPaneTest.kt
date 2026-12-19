package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Verifies categorized settings and per-platform compatibility filtering. */
class SettingsPaneTest {
    @Test
    fun settingsCategoriesRemovePlatformManagement() {
        assertEquals(
            listOf("通用与播放", "弹幕与字幕", "平台与账号"),
            SettingsCategory.entries.map { it.title },
        )
    }

    @Test
    fun hidingPlatformsFiltersPlatformSpecificSettingsAndAccountRows() {
        assertEquals(Mode.entries.filter { it != Mode.TVBOX }, accountSettingsModes(emptySet()))

        // Hide every account-backed platform (leaving only TVBox): account list is empty.
        val onlyTvBoxHidden = Mode.entries.filter { it != Mode.TVBOX }.toSet()
        assertTrue(accountSettingsModes(onlyTvBoxHidden).isEmpty())
    }

    @Test
    fun nextDefaultModeAndStartupModeSkipHiddenPlatforms() {
        val hidden = Mode.entries.filter { it != Mode.BILI && it != Mode.LIVE }.toSet()
        // Only BILI and LIVE are visible.
        assertEquals(Mode.LIVE, nextDefaultMode(Mode.BILI, hidden))
        assertEquals(Mode.BILI, nextDefaultMode(Mode.LIVE, hidden))
        assertEquals(Mode.BILI, nextDefaultMode(Mode.TVBOX, hidden))

        val allInfos = Mode.entries.map { ModeInfo(it) }
        assertEquals(Mode.BILI, startupMode(Mode.of("douyin"), allInfos, hidden))
        assertEquals(Mode.LIVE, startupMode(Mode.LIVE, allInfos, hidden))
    }

}
