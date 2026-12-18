package com.dzshzx.zeta.phone.browser

import android.content.Context
import android.webkit.WebSettings
import androidx.webkit.UserAgentMetadata
import androidx.webkit.WebSettingsCompat
import androidx.webkit.WebViewFeature

/**
 * 网页按哪种布局开。两种的区别是浏览器标识（[agent]）和页面排版的宽度：桌面版不管 WebView 挂在屏幕外的窗口里还是挂在手机上的浏览器页里， 都按 [DESKTOP_WIDTH] 个
 * CSS 像素排（[BrowserScripts.fixWidth]），所以 Claude 看到的和用户接管时看到的是同一种排版。
 */
internal enum class BrowserLayout(val id: String) {
    Desktop("desktop"),
    Mobile("mobile");

    /** 屏幕外的视口：宽、高（像素）和密度。桌面版一个 CSS 像素就是一个像素，截图不用缩。 */
    fun viewport(context: Context): Viewport {
        if (this == Desktop) return Viewport(DESKTOP_WIDTH, DESKTOP_HEIGHT, DESKTOP_DPI)
        val metrics = context.resources.displayMetrics
        return Viewport(
            metrics.widthPixels.coerceIn(720, 1440),
            metrics.heightPixels.coerceIn(1280, 2400),
            metrics.densityDpi,
        )
    }

    /** 浏览器标识。[original] 是 WebView 自带的；手机版就用它（返回 null 就是不改）。 */
    fun agent(original: String): String? = if (this == Desktop) desktopAgent(original) else null

    /** 把标识设给一个新建的 WebView。只改标识那一串字不够：另有一组客户端提示头（Sec-CH-UA-Mobile 这些）也说自己是不是手机，有的网站只看它。 */
    fun identify(settings: WebSettings) {
        settings.userAgentString = agent(settings.userAgentString) ?: return
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.USER_AGENT_METADATA)) return
        val own = WebSettingsCompat.getUserAgentMetadata(settings)
        WebSettingsCompat.setUserAgentMetadata(
            settings,
            UserAgentMetadata.Builder(own)
                .setBrandVersionList(own.brandVersionList.filter { it.brand != WEBVIEW_BRAND })
                .setMobile(false)
                .setPlatform("Linux")
                .setPlatformVersion("")
                .setArchitecture("x86")
                .setBitness(64)
                .setModel("")
                .build(),
        )
    }

    companion object {
        const val DESKTOP_WIDTH = 1280
        const val DESKTOP_HEIGHT = 800
        private const val DESKTOP_DPI = 160
        private const val WEBVIEW_BRAND = "Android WebView"

        val IDS = entries.map { it.id }

        fun of(id: String?): BrowserLayout? = entries.firstOrNull {
            it.id == id?.trim()?.lowercase()
        }

        fun of(desktop: Boolean) = if (desktop) Desktop else Mobile

        /** 照着 WebView 自带的标识改成桌面 Chrome 的样子：版本号不变，去掉手机和 WebView 的记号。 */
        fun desktopAgent(original: String): String =
            original
                .replaceFirst(Regex("""\([^)]*\)"""), "(X11; Linux x86_64)")
                .replace(Regex(""" Version/[\d.]+"""), "")
                .replace(" Mobile", "")
    }
}

internal data class Viewport(val width: Int, val height: Int, val dpi: Int)
