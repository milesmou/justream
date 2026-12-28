package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.ErrorDetail
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.QrStart
import dev.margbug.mydouyin.tv.core.SourceEntry
import dev.margbug.mydouyin.tv.core.TvboxSources
import dev.margbug.mydouyin.tv.ui.designsystem.AppIcons
import dev.margbug.mydouyin.tv.ui.designsystem.BlackHoleDarkTokens
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.modeAccentFor
import dev.margbug.mydouyin.tv.ui.theme.DarkTvPalette
import dev.margbug.mydouyin.tv.ui.theme.Glyph
import dev.margbug.mydouyin.tv.ui.theme.TvIcons
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** Pure JVM tests for the Phase 3 unified icons, fixed-dark tokens, and shared TV/touch UI helpers. */
class UnifiedDesignAndUiTest {

    @Test
    fun unifiedIconCatalogPowersTvIconsPhoneIconsAndGlyphs() {
        assertSame(AppIcons, PhoneIcons)
        assertSame(AppIcons.Search, TvIcons.Search)
        assertSame(AppIcons.History, TvIcons.History)
        assertSame(AppIcons.Settings, TvIcons.Settings)
        assertSame(AppIcons.ViewModule, TvIcons.ViewModule)
        assertSame(AppIcons.Lock, TvIcons.Lock)
        assertSame(AppIcons.LockOpen, TvIcons.LockOpen)

        for (glyph in Glyph.entries) {
            val v = glyph.vector
            assertEquals(glyph.name, 24f, v.viewportWidth, 0f)
            assertEquals(glyph.name, 24f, v.viewportHeight, 0f)
            assertTrue("glyph ${glyph.name} must draw vector nodes", v.root.size > 0)
        }
    }

    @Test
    fun darkPaletteStaysBoundToBlackHoleDarkTokens() {
        assertEquals(BlackHoleDarkTokens.canvas, DarkTvPalette.ground)
        assertEquals(BlackHoleDarkTokens.surface, DarkTvPalette.surface)
        assertEquals(BlackHoleDarkTokens.surfaceElevated, DarkTvPalette.surfaceHigh)
        assertEquals(BlackHoleDarkTokens.textPrimary, DarkTvPalette.text)
        assertEquals(BlackHoleDarkTokens.danger, DarkTvPalette.danger)
        assertEquals(BlackHoleDarkTokens.positive, DarkTvPalette.ok)
        // Fixed dark theme returns identical mode accents regardless of the legacy boolean flag.
        for (mode in Mode.available) {
            assertEquals(modeAccentFor(mode, null, darkTheme = true), modeAccentFor(mode, null, darkTheme = false))
        }
    }

    @Test
    fun canonicalModeOrderAndStatusLabelsMatchAcrossShells() {
        assertEquals(
            listOf(Mode.HONGGUO, Mode.BILI, Mode.RENREN, Mode.TVBOX, Mode.LIVE),
            canonicalModeOrder(),
        )
        assertEquals(canonicalModeOrder(), modePickerVisibleModes())
        assertEquals(4, ModeGroup.visibleGroups().size)

        assertEquals("未就绪", modeStatusText(ModeInfo(Mode.BILI, ready = false)))
        assertEquals("已登录", modeStatusText(ModeInfo(Mode.BILI, signedIn = true)))
        assertEquals("需要登录", modeStatusText(ModeInfo(Mode.BILI, needsLogin = true)))
        assertEquals("免登录", modeStatusText(ModeInfo(Mode.TVBOX)))
    }

    @Test
    fun sharedSourceHelpersNormalizeActiveFlagAndValidateUrls() {
        val cineflow = SourceEntry(id = "cf", name = "CineFlow", url = BUILTIN_CINEFLOW_URL, kind = "sub")
        val custom = SourceEntry(id = "s1", name = "Custom", url = "https://example.com/sub.json", kind = "sub")
        val sources = TvboxSources(subscriptions = listOf(cineflow, custom), activeSubId = "s1")

        assertTrue(hasBuiltinCineFlow(sources))
        assertFalse(hasBuiltinCineFlow(TvboxSources(subscriptions = listOf(custom))))

        val normalized = normalizedSubscriptions(sources)
        assertFalse(normalized[0].active)
        assertTrue(normalized[1].active)

        assertEquals("请填写片源地址", validateSubscriptionUrl("   "))
        assertNull(validateSubscriptionUrl("builtin://cineflow", requireHttpScheme = false))
        assertEquals("请输入 http:// 或 https:// 开头的地址", validateSubscriptionUrl("ftp://bad", requireHttpScheme = true))
        assertNull(validateSubscriptionUrl("https://tv.example.com/sub.json", requireHttpScheme = true))
    }

    @Test
    fun qrLoginPresentationCoversLoadingReadyRetryAndFailure() {
        val loading = qrLoginPresentation(LoginUi(Mode.BILI))
        assertEquals("", loading.qrCodeContent)
        assertEquals("正在获取二维码…", loading.statusMessage)
        assertFalse(loading.showRefresh)

        val ready = qrLoginPresentation(
            LoginUi(
                mode = Mode.BILI,
                start = Load.Ready(QrStart(sessionId = "s1", qrUrl = "https://qr.example/1", userCode = "ABCD", verificationUrl = "https://verify.example")),
                message = "等待扫码…",
            ),
        )
        assertEquals("https://qr.example/1", ready.qrCodeContent)
        assertEquals("ABCD", ready.userCode)
        assertEquals("打开对应 App 扫一扫", ready.hintText)
        assertFalse(ready.showRefresh)

        val expired = qrLoginPresentation(
            LoginUi(
                mode = Mode.BILI,
                start = Load.Ready(QrStart(sessionId = "s1", qrUrl = "https://qr.example/1")),
                message = "二维码已过期",
                retry = true,
            ),
        )
        assertEquals("", expired.qrCodeContent)
        assertTrue(expired.showRefresh)
        assertTrue(expired.isError)

        val failed = qrLoginPresentation(LoginUi(Mode.BILI, start = Load.Failed(ErrorDetail(message = "网络失败"))))
        assertTrue(failed.showRefresh)
        assertTrue(failed.isError)
    }

    @Test
    fun detailFollowLabelMatchesModeAndCompactVariant() {
        assertEquals("关注主播", detailFollowLabel(Mode.LIVE, followed = false))
        assertEquals("已关注", detailFollowLabel(Mode.LIVE, followed = true))
        assertEquals("追剧", detailFollowLabel(Mode.HONGGUO, followed = false))
        assertEquals("已追剧", detailFollowLabel(Mode.HONGGUO, followed = true, compact = false))
        assertEquals("已追", detailFollowLabel(Mode.HONGGUO, followed = true, compact = true))
    }
}
