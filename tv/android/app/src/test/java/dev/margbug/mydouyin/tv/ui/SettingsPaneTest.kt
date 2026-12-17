package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
        // All enabled: short-video settings and all non-TVBox accounts show.
        val allVisible = platformSettingsVisibility(emptySet())
        assertTrue(allVisible.showShortVideoQuality)
        assertTrue(allVisible.showShortVideoSkipLive)
        assertTrue(allVisible.showDouyinOptions)
        assertEquals("抖音", shortVideoSettingsHeader(emptySet()))
        assertEquals(Mode.entries.filter { it != Mode.TVBOX }, allVisible.accountModes)

        // Hide Douyin: all short-video settings and its account disappear.
        val noDouyin = setOf(Mode.DOUYIN)
        val visNoDouyin = platformSettingsVisibility(noDouyin)
        assertFalse(visNoDouyin.showShortVideoQuality)
        assertFalse(visNoDouyin.showShortVideoSkipLive)
        assertFalse(visNoDouyin.showDouyinOptions)
        assertEquals("", shortVideoSettingsHeader(noDouyin))
        assertFalse(Mode.DOUYIN in visNoDouyin.accountModes)

        // Hide every account-backed platform (leaving only TVBox): account list is empty.
        val onlyTvBoxHidden = Mode.entries.filter { it != Mode.TVBOX }.toSet()
        assertTrue(platformSettingsVisibility(onlyTvBoxHidden).accountModes.isEmpty())
    }

    @Test
    fun nextDefaultModeAndStartupModeSkipHiddenPlatforms() {
        val hidden = Mode.entries.filter { it != Mode.BILI && it != Mode.XIMALAYA }.toSet()
        // Only BILI and XIMALAYA are visible.
        assertEquals(Mode.XIMALAYA, nextDefaultMode(Mode.BILI, hidden))
        assertEquals(Mode.BILI, nextDefaultMode(Mode.XIMALAYA, hidden))
        assertEquals(Mode.BILI, nextDefaultMode(Mode.TVBOX, hidden))

        val allInfos = Mode.entries.map { ModeInfo(it) }
        assertEquals(Mode.BILI, startupMode(Mode.DOUYIN, allInfos, hidden))
        assertEquals(Mode.XIMALAYA, startupMode(Mode.XIMALAYA, allInfos, hidden))
    }

    @Test
    fun gridFeedAspectUsesLandscapeForDouyinPicksWithoutBreakingVerticalShortFeeds() {
        val picksTab = ChannelTab("picks", "精选", ChannelKind.GRID)
        val recommendTab = ChannelTab("recommend", "推荐", ChannelKind.SHORT_FEED)
        val followTab = ChannelTab("follow", "关注", ChannelKind.GRID)
        val landscapeCard = MediaCard(Mode.DOUYIN, "jx-1", aspect = Aspect.LANDSCAPE, isVertical = false)
        val portraitCard = MediaCard(Mode.DOUYIN, "dy-2", aspect = Aspect.VERTICAL, isVertical = true)

        assertEquals(Aspect.LANDSCAPE, gridFeedAspect(Mode.DOUYIN, isVerticalMode = true, picksTab, emptyList()))
        assertEquals(Aspect.LANDSCAPE, gridFeedAspect(Mode.DOUYIN, isVerticalMode = true, picksTab, listOf(landscapeCard)))
        assertEquals(
            Aspect.VERTICAL,
            gridFeedAspect(Mode.DOUYIN, isVerticalMode = true, recommendTab, listOf(landscapeCard, portraitCard)),
        )
        assertEquals(
            Aspect.VERTICAL,
            gridFeedAspect(Mode.DOUYIN, isVerticalMode = true, followTab, listOf(portraitCard)),
        )
        assertEquals(
            Aspect.LANDSCAPE,
            gridFeedAspect(Mode.DOUYIN, isVerticalMode = true, followTab, listOf(landscapeCard)),
        )
    }
}
