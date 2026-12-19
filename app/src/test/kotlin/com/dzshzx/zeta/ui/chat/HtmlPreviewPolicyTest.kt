package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.utf8Prefix
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class HtmlPreviewPolicyTest {
    @Test
    fun automaticNavigationCannotOpenExternalApp() {
        assertEquals(
            HtmlPreviewPolicy.NavigationDecision.BlockNavigation,
            HtmlPreviewPolicy.decideNavigation("https://example.com/docs", userGesture = false),
        )
        assertEquals("图", utf8Prefix("图📄文".toByteArray(), 6))
        assertEquals("图📄", utf8Prefix("图📄文".toByteArray(), 7))
    }

    private val docPath = "/home/user/site/index.html"

    @Test
    fun virtualOriginServesMainHtmlAndSameOrSubdirAssetsOnly() {
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.ServeMainHtml,
            HtmlPreviewPolicy.decideRequest(
                url = HtmlPreviewPolicy.ENTRY_URL,
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = false,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.BlockForbidden,
            HtmlPreviewPolicy.decideRequest(
                url = HtmlPreviewPolicy.ENTRY_URL,
                method = "POST",
                htmlFilePath = docPath,
                allowExternal = false,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.ServeAsset(
                hostPath = "/home/user/site/assets/app.js",
                mime = "text/javascript",
            ),
            HtmlPreviewPolicy.decideRequest(
                url = "${HtmlPreviewPolicy.ENTRY_URL}assets/app.js?v=1",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = false,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.BlockForbidden,
            HtmlPreviewPolicy.decideRequest(
                url = "https://${HtmlPreviewPolicy.VIRTUAL_HOST}/etc/passwd",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = true,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.BlockForbidden,
            HtmlPreviewPolicy.decideRequest(
                url = "${HtmlPreviewPolicy.ENTRY_URL}../secret.txt",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = true,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.BlockForbidden,
            HtmlPreviewPolicy.decideRequest(
                url = "${HtmlPreviewPolicy.ENTRY_URL}%2e%2e/secret.txt",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = true,
            ),
        )
    }

    @Test
    fun externalHttpRequestsFollowToggleWhileFileAndContentAreAlwaysBlocked() {
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.BlockForbidden,
            HtmlPreviewPolicy.decideRequest(
                url = "https://cdn.example.com/chart.js",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = false,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.PassThrough,
            HtmlPreviewPolicy.decideRequest(
                url = "https://cdn.example.com/chart.js",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = true,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.PassThrough,
            HtmlPreviewPolicy.decideRequest(
                url = "data:image/png;base64,iVBORw0KGgo=",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = false,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.BlockForbidden,
            HtmlPreviewPolicy.decideRequest(
                url = "file:///etc/passwd",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = true,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.BlockForbidden,
            HtmlPreviewPolicy.decideRequest(
                url = "content://com.android.contacts/contacts",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = true,
            ),
        )
    }

    @Test
    fun topLevelNavigationAllowsOnlyLocalAnchorAndSafeExternalBrowser() {
        assertEquals(
            HtmlPreviewPolicy.NavigationDecision.AllowInWebView,
            HtmlPreviewPolicy.decideNavigation(
                userGesture = true,
                url = "${HtmlPreviewPolicy.ENTRY_URL}#section-2",
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.NavigationDecision.OpenExternalBrowser("https://example.com/docs"),
            HtmlPreviewPolicy.decideNavigation(
                userGesture = true,
                url = "https://example.com/docs",
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.NavigationDecision.OpenExternalBrowser("mailto:user@example.com"),
            HtmlPreviewPolicy.decideNavigation(userGesture = true, url = "mailto:user@example.com"),
        )
        assertTrue(
            HtmlPreviewPolicy.decideNavigation(userGesture = true, url = "file:///etc/passwd")
                is HtmlPreviewPolicy.NavigationDecision.BlockNavigation,
        )
        assertTrue(
            HtmlPreviewPolicy.decideNavigation(userGesture = true, url = "javascript:alert(1)")
                is HtmlPreviewPolicy.NavigationDecision.BlockNavigation,
        )
        assertTrue(
            HtmlPreviewPolicy.decideNavigation(
                userGesture = true,
                url = "https://${HtmlPreviewPolicy.VIRTUAL_HOST}/etc/passwd",
            ) is HtmlPreviewPolicy.NavigationDecision.BlockNavigation,
        )
    }

    @Test
    fun whitelistedPublicCdnsPassThroughOnHttpsGetByDefault() {
        val allowed =
            listOf(
                "https://cdn.jsdelivr.net/npm/chart.js",
                "https://cdnjs.cloudflare.com/ajax/libs/d3/7.9.0/d3.min.js",
                "https://unpkg.com/react@18/umd/react.production.min.js",
                "https://www.gstatic.com/charts/loader.js",
                "https://fonts.googleapis.com/css2?family=Inter",
                "https://fonts.gstatic.com/s/inter/v1/font.woff2",
            )
        for (url in allowed) {
            assertEquals(
                url,
                HtmlPreviewPolicy.RequestDecision.PassThrough,
                HtmlPreviewPolicy.decideRequest(
                    url = url,
                    method = "GET",
                    htmlFilePath = docPath,
                    allowExternal = false,
                ),
            )
            // 非只读 POST 请求在默认状态下必须拦截
            assertEquals(
                url,
                HtmlPreviewPolicy.RequestDecision.BlockForbidden,
                HtmlPreviewPolicy.decideRequest(
                    url = url,
                    method = "POST",
                    htmlFilePath = docPath,
                    allowExternal = false,
                ),
            )
        }
        // 非 HTTPS 或子域欺骗拦截
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.BlockForbidden,
            HtmlPreviewPolicy.decideRequest(
                url = "http://cdn.jsdelivr.net/npm/chart.js",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = false,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.BlockForbidden,
            HtmlPreviewPolicy.decideRequest(
                url = "https://evil.cdn.jsdelivr.net/a.js",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = false,
            ),
        )
        // 后缀域名欺骗、userinfo、非 443 端口均拦截
        for (bypass in
            listOf(
                "https://cdn.jsdelivr.net.evil.com/a.js",
                "https://evil@cdn.jsdelivr.net/a.js",
                "https://cdn.jsdelivr.net:8443/a.js",
            )) {
            assertEquals(
                bypass,
                HtmlPreviewPolicy.RequestDecision.BlockForbidden,
                HtmlPreviewPolicy.decideRequest(
                    url = bypass,
                    method = "GET",
                    htmlFilePath = docPath,
                    allowExternal = false,
                ),
            )
        }
        // 显式 :443 仍属于标准 HTTPS 端口
        assertEquals(
            HtmlPreviewPolicy.RequestDecision.PassThrough,
            HtmlPreviewPolicy.decideRequest(
                url = "https://cdn.jsdelivr.net:443/npm/chart.js",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = false,
            ),
        )
    }

    private fun themeStyle(html: String) =
        html.substringAfter("<style id=\"zeta-theme\">").substringBefore("</style>")

    @Test
    fun wrapsHtmlFragmentsWithThemeShellAndPreservesFullDocs() {
        val fragment = "<div id=\"chart\">Hello</div><script>console.log(1)</script>"
        val wrappedDark = wrapHtmlFragmentIfNeeded(fragment, dark = true)
        assertTrue(wrappedDark.contains("<!doctype html>"))
        assertTrue(wrappedDark.contains("color-scheme:dark"))
        assertTrue(wrappedDark.contains("img,svg,canvas{max-width:100%;height:auto;}"))
        assertTrue(wrappedDark.contains(fragment))

        val wrappedLight = wrapHtmlFragmentIfNeeded(fragment, dark = false)
        assertTrue(wrappedLight.contains("color-scheme:light"))

        // 切主题时就地替换的样式与直接按该主题套出的一致，且能放进单引号字符串
        val script = htmlFragmentThemeScript(dark = false)
        val css = script.substringAfter("textContent='").substringBefore("';")
        assertTrue(wrappedLight.contains("<style id=\"zeta-theme\">$css</style>"))
        assertFalse(wrappedDark.contains(css))
        assertEquals(
            wrappedLight,
            wrappedDark.replace(themeStyle(wrappedDark), themeStyle(wrappedLight)),
        )

        // 自定义标签 <html-widget> 与脚本字面量 "<html>" 不应被误判为完整文档
        val customTag = "<html-widget>Hi</html-widget>"
        assertTrue(wrapHtmlFragmentIfNeeded(customTag, dark = true).contains("<!doctype html>"))
        val scriptLiteral = "<div><script>const s = \"<html>\";</script></div>"
        assertTrue(
            wrapHtmlFragmentIfNeeded(scriptLiteral, dark = false).contains("<!doctype html>"),
        )

        val fullDoc = "<!DOCTYPE html><html><body><p>Full</p></body></html>"
        assertEquals(fullDoc, wrapHtmlFragmentIfNeeded(fullDoc, dark = true))
        val commentedFullDoc = "<!-- header -->\n<html lang=\"zh\"><body>ok</body></html>"
        assertEquals(commentedFullDoc, wrapHtmlFragmentIfNeeded(commentedFullDoc, dark = false))
    }

    @Test
    fun cspHeadersMatchStrictRelaxedAndSvgPolicies() {
        for (host in HtmlPreviewPolicy.ALLOWED_CDN_HOSTS) {
            assertTrue(host, "https://$host" in HtmlPreviewPolicy.strictHTMLCSP)
        }
        assertTrue("connect-src 'self' data: blob:;" in HtmlPreviewPolicy.strictHTMLCSP)
        assertTrue("frame-src 'self' data: blob:;" in HtmlPreviewPolicy.strictHTMLCSP)
        assertTrue("media-src 'self' data: blob:;" in HtmlPreviewPolicy.strictHTMLCSP)
        assertTrue("worker-src 'self' blob:;" in HtmlPreviewPolicy.strictHTMLCSP)
        assertTrue("object-src 'none';" in HtmlPreviewPolicy.strictHTMLCSP)
        assertTrue("base-uri 'self'" in HtmlPreviewPolicy.strictHTMLCSP)

        assertTrue(
            "script-src 'self' 'unsafe-inline' 'unsafe-eval' http: https: data: blob:;" in
                HtmlPreviewPolicy.relaxedHTMLCSP,
        )
        assertTrue("script-src 'none';" in HtmlPreviewPolicy.strictSVGCSP)

        val mainStrictHeaders =
            HtmlPreviewPolicy.responseHeadersFor(
                HtmlPreviewPolicy.RequestDecision.ServeMainHtml,
                allowExternal = false,
            )
        assertEquals(HtmlPreviewPolicy.strictHTMLCSP, mainStrictHeaders["Content-Security-Policy"])

        val mainRelaxedHeaders =
            HtmlPreviewPolicy.responseHeadersFor(
                HtmlPreviewPolicy.RequestDecision.ServeMainHtml,
                allowExternal = true,
            )
        assertEquals(
            HtmlPreviewPolicy.relaxedHTMLCSP,
            mainRelaxedHeaders["Content-Security-Policy"],
        )

        val svgAsset =
            HtmlPreviewPolicy.RequestDecision.ServeAsset(
                hostPath = "/home/user/site/icon.svg",
                mime = "image/svg+xml",
            )
        assertEquals(
            HtmlPreviewPolicy.strictSVGCSP,
            HtmlPreviewPolicy.responseHeadersFor(svgAsset, allowExternal = false)[
                    "Content-Security-Policy",
                ],
        )
        assertEquals(
            HtmlPreviewPolicy.strictSVGCSP,
            HtmlPreviewPolicy.responseHeadersFor(svgAsset, allowExternal = true)[
                    "Content-Security-Policy",
                ],
        )

        val jsAsset =
            HtmlPreviewPolicy.RequestDecision.ServeAsset(
                hostPath = "/home/user/site/app.js",
                mime = "text/javascript",
            )
        assertEquals(
            HtmlPreviewPolicy.strictHTMLCSP,
            HtmlPreviewPolicy.responseHeadersFor(jsAsset, allowExternal = false)[
                    "Content-Security-Policy",
                ],
        )
        assertEquals(
            HtmlPreviewPolicy.relaxedHTMLCSP,
            HtmlPreviewPolicy.responseHeadersFor(jsAsset, allowExternal = true)[
                    "Content-Security-Policy",
                ],
        )
    }

    @Test
    fun virtualHostRejectsUserInfoAndExplicitPort() {
        val blockedUrls =
            listOf(
                "https://evil@${HtmlPreviewPolicy.VIRTUAL_HOST}${HtmlPreviewPolicy.VIRTUAL_DOC_PREFIX}",
                "https://@${HtmlPreviewPolicy.VIRTUAL_HOST}${HtmlPreviewPolicy.VIRTUAL_DOC_PREFIX}assets/app.js",
                "https://${HtmlPreviewPolicy.VIRTUAL_HOST}:8443${HtmlPreviewPolicy.VIRTUAL_DOC_PREFIX}",
                "https://${HtmlPreviewPolicy.VIRTUAL_HOST}:443${HtmlPreviewPolicy.VIRTUAL_DOC_PREFIX}assets/app.js",
            )
        for (url in blockedUrls) {
            assertEquals(
                url,
                HtmlPreviewPolicy.RequestDecision.BlockForbidden,
                HtmlPreviewPolicy.decideRequest(
                    url = url,
                    method = "GET",
                    htmlFilePath = docPath,
                    allowExternal = true,
                ),
            )
            assertEquals(
                url,
                HtmlPreviewPolicy.NavigationDecision.BlockNavigation,
                HtmlPreviewPolicy.decideNavigation(url = url, userGesture = true),
            )
        }
    }

    @Test
    fun subframeNavigationBlocksCdnsAndExternalHostsUnlessAllowed() {
        // 默认（allowExternal = false）：仅放行同虚拟域合法文档/资源及 data:/blob:/about:
        val allowedStrict =
            listOf(
                HtmlPreviewPolicy.ENTRY_URL,
                "${HtmlPreviewPolicy.ENTRY_URL}sub/frame.html",
                "data:text/html,<h1>Hi</h1>",
                "blob:https://${HtmlPreviewPolicy.VIRTUAL_HOST}/1234",
                "about:blank",
            )
        for (url in allowedStrict) {
            assertEquals(
                url,
                HtmlPreviewPolicy.NavigationDecision.AllowInWebView,
                HtmlPreviewPolicy.decideSubframeNavigation(
                    url = url,
                    method = "GET",
                    htmlFilePath = docPath,
                    allowExternal = false,
                ),
            )
        }

        // 默认（allowExternal = false）：阻断 CDN 与一切外部域名、非法虚拟域及危险协议
        val blockedStrict =
            listOf(
                "https://cdn.jsdelivr.net/npm/chart.js",
                "https://unpkg.com/react@18/umd/react.production.min.js",
                "https://example.com/embed.html",
                "https://user@${HtmlPreviewPolicy.VIRTUAL_HOST}${HtmlPreviewPolicy.VIRTUAL_DOC_PREFIX}sub.html",
                "https://${HtmlPreviewPolicy.VIRTUAL_HOST}:8443${HtmlPreviewPolicy.VIRTUAL_DOC_PREFIX}sub.html",
                "https://${HtmlPreviewPolicy.VIRTUAL_HOST}/etc/passwd",
                "${HtmlPreviewPolicy.ENTRY_URL}../secret.html",
                "file:///etc/passwd",
                "javascript:alert(1)",
            )
        for (url in blockedStrict) {
            assertEquals(
                url,
                HtmlPreviewPolicy.NavigationDecision.BlockNavigation,
                HtmlPreviewPolicy.decideSubframeNavigation(
                    url = url,
                    method = "GET",
                    htmlFilePath = docPath,
                    allowExternal = false,
                ),
            )
        }

        // 允许外部资源时放行外站子框架，但仍阻断非法虚拟域与危险协议
        assertEquals(
            HtmlPreviewPolicy.NavigationDecision.AllowInWebView,
            HtmlPreviewPolicy.decideSubframeNavigation(
                url = "https://example.com/embed.html",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = true,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.NavigationDecision.BlockNavigation,
            HtmlPreviewPolicy.decideSubframeNavigation(
                url =
                    "https://user@${HtmlPreviewPolicy.VIRTUAL_HOST}${HtmlPreviewPolicy.VIRTUAL_DOC_PREFIX}",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = true,
            ),
        )
        assertEquals(
            HtmlPreviewPolicy.NavigationDecision.BlockNavigation,
            HtmlPreviewPolicy.decideSubframeNavigation(
                url = "file:///etc/passwd",
                method = "GET",
                htmlFilePath = docPath,
                allowExternal = true,
            ),
        )
    }
}
