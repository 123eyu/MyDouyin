package dev.margbug.mydouyin.tv.core

import android.webkit.CookieManager
import dev.margbug.mydouyin.tv.ui.phone.LoginMethod
import dev.margbug.mydouyin.tv.ui.phone.loginMethodsFor
import dev.margbug.mydouyin.tv.ui.prefersWebLogin
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/** The web sign-in any plugin declares in its manifest's `auth`. */
@RunWith(RobolectricTestRunner::class)
class PluginWebLoginTest {
    private val forum = Mode.of("forum")
    private val auth = PluginWebAuth(
        loginUrl = "https://www.forum.example/login",
        domain = "forum.example",
        extraDomains = listOf("forum-intl.example"),
        oauthDomains = listOf("github.com"),
        sessionCookies = listOf("sid"),
        requiredCookies = listOf("csrf"),
        userAgent = "Forum/1",
    )

    private fun info(auth: PluginWebAuth?, vararg caps: String = arrayOf("cookie_auth")) =
        ModeInfo(forum, isPlugin = true, capabilities = caps.toList(), auth = auth)

    @Test
    fun aDeclaredSiteIsOfferedAndTakesOnlyItsLogin() {
        val site = requireNotNull(WebLoginSite.forMode(info(auth)))
        assertEquals(forum, site.mode)
        assertEquals("Forum/1", site.desktopUserAgent("system"))
        assertTrue(site.ownsUrl("https://m.forum-intl.example/"))
        assertTrue(site.allowsNavigation("https://github.com/login/oauth"))
        assertFalse(site.ownsUrl("https://github.com/login/oauth"))
        assertFalse(site.allowsNavigation("https://forum.example.evil.test/"))

        assertNull(site.cookiesForImport("sid=a"))
        assertNull(site.cookiesForImport("csrf=b"))
        assertNotNull(site.cookiesForImport("sid=a; csrf=b"))
        assertEquals("csrf=b; sid=a", site.sessionKey("sid=a; theme=dark; csrf=b"))

        assertEquals(
            listOf(LoginMethod.WEB, LoginMethod.COOKIE, LoginMethod.COMPANION),
            loginMethodsFor(forum, info(auth), AuthModeStatus()),
        )
        assertFalse(LoginMethod.WEB in loginMethodsFor(forum, info(null), AuthModeStatus()))
    }

    @Test
    fun withoutDeclaredCookiesOnlyTheUserSaysTheySignedIn() {
        val site = requireNotNull(WebLoginSite.forMode(info(auth.copy(sessionCookies = emptyList(), requiredCookies = emptyList()))))
        assertNull(site.sessionKey("anything=1"))
        assertNotNull(site.cookiesForImport("anything=1"))
        assertNull(site.cookiesForImport(""))
    }

    @Test
    fun anUnsafeLoginPageIsNotOffered() {
        for (url in listOf("http://www.forum.example/login", "https://evil.test/login", "https://u@www.forum.example/", "https://www.forum.example:8443/", "")) {
            assertNull(url, WebLoginSite.forMode(info(auth.copy(loginUrl = url))))
        }
    }

    @Test
    fun aQrCodeStaysAheadOfAPluginsPageAndTheBuiltInSitesOfTheirs() {
        assertTrue(prefersWebLogin(info(auth)))
        assertFalse(prefersWebLogin(info(auth, "cookie_auth", "qr_login")))
        assertFalse(prefersWebLogin(info(null)))
        assertTrue(prefersWebLogin(ModeInfo(Mode.DOUYIN)))
        assertEquals(WebLoginSite.TWITTER, WebLoginSite.forMode(ModeInfo(Mode.of("twitter"), auth = auth)))
    }

    /** The WebViews hold every login of the app: a plugin naming another site must not get that one's along with its own. */
    @Test
    fun anExtraDomainsCookiesComeOnlyFromAPageThere() {
        val manager = CookieManager.getInstance()
        manager.removeAllCookies(null)
        val intl = "https://www.forum-intl.example/"
        manager.setCookie(intl, "sid=other; Path=/; Secure")
        manager.setCookie(intl, "csrf=other; Path=/; Secure")
        manager.setCookie("https://www.forum.example/", "sid=mine; Path=/; Secure")
        val site = requireNotNull(WebLoginSite.forMode(info(auth)))
        assertEquals("sid=mine", loginCookieHeader(site, auth.loginUrl, manager))
        assertEquals("sid=mine", loginCookieHeader(site, "https://github.com/login", manager))
        val there = loginCookieHeader(site, intl, manager)
        assertEquals("csrf=other; sid=other", site.sessionKey(there))
        assertEquals("the login already there is not a new one", setOf(site.sessionKey(there)), sessionsHeldElsewhere(site, manager))
    }

    @Test
    fun signingOutClearsTheDeclaredCookies() {
        val manager = CookieManager.getInstance()
        manager.removeAllCookies(null)
        val url = "https://www.forum.example/"
        // Robolectric's cookie manager keeps an expired cookie, emptied.
        fun held() = manager.getCookie(url).orEmpty().split("; ").filter { it.substringAfter('=', "").isNotEmpty() }
        manager.setCookie(url, "sid=a; Path=/; Secure")
        manager.setCookie(url, "device=d; Path=/; Secure")
        clearPluginLogin(manager, info(auth.copy(clearCookies = listOf("sid"))))
        assertEquals(listOf("device=d"), held())
        clearPluginLogin(manager, info(auth))
        assertEquals(emptyList<String>(), held())
    }

    @Test
    fun pluginsReadThePlatformAndThePlainVersion() {
        assertEquals("android_tv", CoreRuntime.hostPlatform(isTv = true))
        assertEquals("android", CoreRuntime.hostPlatform(isTv = false))
        assertEquals("0.4.22", CoreRuntime.hostVersion("0.4.22-tv-api22"))
    }
}
