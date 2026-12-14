package dev.margbug.mydouyin.tv.core

import android.webkit.CookieManager
import android.webkit.ValueCallback
import android.webkit.WebView
import okhttp3.Cookie
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** Verifies Android 9+ WebView cookie and storage setup in NativeReverseBridge (#477). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28, 35])
class NativeReverseBridgeTest {

    private class RecordingCookieManager(
        private val cookiesByUrl: Map<String, String> = emptyMap(),
    ) : CookieManager() {
        var acceptedCookie = false
        var thirdPartyWebView: WebView? = null
        var thirdPartyAccepted = false
        var flushCalls = 0

        override fun setAcceptCookie(accept: Boolean) {
            acceptedCookie = accept
        }

        override fun acceptCookie(): Boolean = acceptedCookie

        override fun setAcceptThirdPartyCookies(webview: WebView?, accept: Boolean) {
            thirdPartyWebView = webview
            thirdPartyAccepted = accept
        }

        override fun acceptThirdPartyCookies(webview: WebView?): Boolean =
            thirdPartyAccepted && thirdPartyWebView === webview

        val writes = mutableListOf<Pair<String?, String?>>()
        override fun setCookie(url: String?, value: String?) { writes.add(url to value) }
        override fun setCookie(url: String?, value: String?, callback: ValueCallback<Boolean>?) = Unit
        override fun getCookie(url: String?): String = cookiesByUrl[url].orEmpty()
        @Deprecated("Deprecated in Java")
        override fun removeSessionCookie() = Unit
        override fun removeSessionCookies(callback: ValueCallback<Boolean>?) = Unit
        @Deprecated("Deprecated in Java")
        override fun removeAllCookie() = Unit
        override fun removeAllCookies(callback: ValueCallback<Boolean>?) = Unit
        override fun hasCookies(): Boolean = cookiesByUrl.isNotEmpty()
        @Deprecated("Deprecated in Java")
        override fun removeExpiredCookie() = Unit
        override fun flush() { flushCalls++ }
    }

    @Test
    fun importedLoginSeedsAnEmptyViewAndReplacesAnotherAccount() {
        val site = WebLoginSite.DOUYIN
        val seeds = CoreJson.decodeFromString<List<SeedCookie>>(
            """[{"name":"sessionid","value":"new","domain":".douyin.com","path":"/","httpOnly":true},
                {"name":"ttwid","value":"new-device"}]""",
        )
        for (header in listOf("", "sessionid=old; ttwid=old-device")) {
            val manager = RecordingCookieManager(mapOf(site.cookieUrl to header))
            assertTrue(seedWebCookies(manager, "https://www-hj.douyin.com/", seeds))
            assertEquals(1, manager.flushCalls)
            assertEquals(2, manager.writes.size)
            for (host in listOf("www.douyin.com", "www-hj.douyin.com")) {
                val target = "https://$host/".toHttpUrl()
                val parsed = manager.writes.map { (origin, header) -> Cookie.parse(origin!!.toHttpUrl(), header!!)!! }
                assertTrue(parsed.all { it.secure && it.matches(target) })
                assertTrue(parsed.first().httpOnly)
                assertEquals(listOf("new", "new-device"), parsed.map { it.value })
            }
        }
    }

    @Test
    fun sameLoginOnlyFillsMissingCookiesAndPreservesRenewedValues() {
        val url = WebLoginSite.DOUYIN.cookieUrl
        val header = "sessionid=same; msToken=fresh=="
        val manager = RecordingCookieManager(mapOf(url to header, "https://www-hj.douyin.com/" to header))
        val seeds = listOf(SeedCookie("sessionid", "same"), SeedCookie("msToken", "stale"))
        assertFalse(seedWebCookies(manager, url, seeds))
        assertEquals(0, manager.flushCalls)
        assertFalse(seedWebCookies(manager, url, seeds + SeedCookie("ttwid", "missing")))
        assertEquals(listOf(url to "ttwid=missing; Domain=.douyin.com; Path=/; Secure"), manager.writes)
        assertEquals(1, manager.flushCalls)

        val wwwOnly = RecordingCookieManager(mapOf(url to header))
        assertFalse(seedWebCookies(wwwOnly, url, seeds))
        assertEquals(listOf(url to "sessionid=same; Domain=.douyin.com; Path=/; Secure; HttpOnly"), wwwOnly.writes)
    }

    @Test
    fun sameLoginRepairsMissingWriteCookiesWithoutReplacingFreshTokens() {
        val url = WebLoginSite.DOUYIN.cookieUrl
        val write = "https://www-hj.douyin.com/"
        val manager = RecordingCookieManager(mapOf(
            url to "sessionid=same; sessionid_ss=same; sid_tt=same; passport_csrf_token=fresh; msToken=device",
            write to "sessionid=same; sid_tt=same",
        ))
        val seeds = listOf(
            SeedCookie("sessionid", "same"), SeedCookie("sessionid_ss", "same", "www.douyin.com", httpOnly = true),
            SeedCookie("sid_tt", "same"), SeedCookie("passport_csrf_token", "old"), SeedCookie("msToken", "old"),
        )
        assertFalse(seedWebCookies(manager, url, seeds))
        val parsed = manager.writes.map { (origin, header) -> Cookie.parse(origin!!.toHttpUrl(), header!!)!! }
        assertEquals(listOf("sessionid_ss", "passport_csrf_token"), parsed.map { it.name })
        assertTrue(parsed.all { it.secure && it.matches(write.toHttpUrl()) })
        assertTrue(parsed.first().httpOnly)
        assertEquals("fresh", parsed.last().value)
    }

    @Test
    fun tiktokSidAndUntrustedCookieScopesStayIsolated() {
        val url = WebLoginSite.TIKTOK.cookieUrl
        val manager = RecordingCookieManager()
        val seeds = listOf(
            SeedCookie("sid_tt", "login", ".tiktok.com"), SeedCookie("other", "x", ".douyin.com"),
            SeedCookie("bad", "x; Domain=example.org"), SeedCookie("expired", "x", expires = 1),
        )
        assertFalse(seedWebCookies(manager, "https://www.tiktok.com.example.org/", seeds))
        assertFalse(seedWebCookies(manager, WebLoginSite.DOUYIN.cookieUrl, seeds))
        assertTrue(manager.writes.isEmpty())
        assertTrue(seedWebCookies(manager, url, seeds))
        assertEquals(listOf(url to "sid_tt=login; Domain=.tiktok.com; Path=/; Secure"), manager.writes)
    }

    @Test
    @Suppress("DEPRECATION")
    fun configureReverseWebViewEnablesDatabaseAndThirdPartyCookies() {
        val context = RuntimeEnvironment.getApplication()
        val webView = WebView(context)
        val recorder = RecordingCookieManager()

        configureReverseWebView(webView, recorder)

        assertTrue("JavaScript must be enabled", webView.settings.javaScriptEnabled)
        assertTrue("DOM storage must be enabled", webView.settings.domStorageEnabled)
        assertTrue("Database storage must be enabled for Android 9 WebView", webView.settings.databaseEnabled)
        assertTrue("Wide viewport must be enabled for desktop login layouts", webView.settings.useWideViewPort)
        assertTrue("Overview mode must be enabled for desktop login layouts", webView.settings.loadWithOverviewMode)
        assertTrue("Cookies must be accepted", recorder.acceptedCookie)
        assertSame("Third-party cookies must target the created WebView", webView, recorder.thirdPartyWebView)
        assertTrue(
            "Third-party cookies must be enabled for cross-origin QR sessions (creator.douyin.com <-> sso.douyin.com)",
            recorder.thirdPartyAccepted,
        )

        // Default CookieManager path must also succeed without throwing on Robolectric SDK 28 and 35.
        configureReverseWebView(webView)
        assertTrue(CookieManager.getInstance().acceptCookie())
    }

    @Test
    fun collectCookiesForUrlMergesDouyinSubdomainAndPrimaryCookies() {
        val recorder = RecordingCookieManager(
            mapOf(
                "https://creator.douyin.com/?tv_login=abc" to "ttwid=t1; passport_csrf_token=csrf1",
                "https://www.douyin.com/" to "sessionid=sid-main; ttwid=t2",
            ),
        )

        val cookies = collectCookiesForUrl("https://creator.douyin.com/?tv_login=abc", recorder)

        assertTrue("CookieManager.flush() should be invoked", recorder.flushCalls >= 1)
        assertEquals(listOf("ttwid=t2", "passport_csrf_token=csrf1", "sessionid=sid-main"), cookies)
    }
}
