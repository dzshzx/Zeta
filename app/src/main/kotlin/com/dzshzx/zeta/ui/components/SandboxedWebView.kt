package com.dzshzx.zeta.ui.components

import android.annotation.SuppressLint
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import java.io.ByteArrayInputStream

/** 配置沙盒 WebView 的通用安全默认值（禁用文件/内容/跨源访问、DOM 存储、定位、多窗与第三方 Cookie）。 */
@Suppress("DEPRECATION")
@SuppressLint("SetJavaScriptEnabled")
internal fun applySandboxedWebViewDefaults(
    webView: WebView,
    allowMixedContent: Boolean = false,
) {
    webView.settings.apply {
        allowFileAccess = false
        allowContentAccess = false
        allowFileAccessFromFileURLs = false
        allowUniversalAccessFromFileURLs = false
        javaScriptEnabled = true
        domStorageEnabled = false
        databaseEnabled = false
        setSupportMultipleWindows(false)
        javaScriptCanOpenWindowsAutomatically = false
        setGeolocationEnabled(false)
        mixedContentMode =
            if (allowMixedContent) WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
            else WebSettings.MIXED_CONTENT_NEVER_ALLOW
    }
    CookieManager.getInstance().setAcceptThirdPartyCookies(webView, false)
}

/** 从视图树摘除并彻底销毁沙盒 WebView，避免驻留内存或泄漏上下文。 */
internal fun destroySandboxedWebView(webView: WebView?) {
    val wv = webView ?: return
    try {
        (wv.parent as? ViewGroup)?.removeView(wv)
        wv.stopLoading()
        wv.loadUrl("about:blank")
        wv.clearHistory()
        wv.removeAllViews()
        wv.destroy()
    } catch (_: Throwable) {}
}

internal fun forbiddenWebResponse(): WebResourceResponse =
    WebResourceResponse(
        "text/plain",
        "utf-8",
        403,
        "Forbidden",
        emptyMap(),
        ByteArrayInputStream(ByteArray(0)),
    )
