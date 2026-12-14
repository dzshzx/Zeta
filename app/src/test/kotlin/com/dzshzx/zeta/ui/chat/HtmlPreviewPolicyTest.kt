package com.dzshzx.zeta.ui.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class HtmlPreviewPolicyTest {
    @Test
    fun automaticNavigationCannotOpenExternalApp() {
        assertEquals(
            HtmlPreviewPolicy.NavigationDecision.BlockNavigation,
            HtmlPreviewPolicy.decideNavigation("https://example.com/docs", userGesture = false),
        )
        assertEquals("图", htmlSourceText("图📄文".toByteArray(), 6))
        assertEquals("图📄", htmlSourceText("图📄文".toByteArray(), 7))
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
}
