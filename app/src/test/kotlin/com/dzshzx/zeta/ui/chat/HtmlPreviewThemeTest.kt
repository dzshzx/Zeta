package com.dzshzx.zeta.ui.chat

import android.view.View
import android.view.ViewGroup
import android.webkit.WebView
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.withTestDir
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test
import org.robolectric.Shadows.shadowOf

class HtmlPreviewThemeTest : ComposeUiTest() {
    private fun findWebView(view: View): WebView? =
        when (view) {
            is WebView -> view
            is ViewGroup ->
                (0 until view.childCount).firstNotNullOfOrNull { findWebView(view.getChildAt(it)) }
            else -> null
        }

    private fun webView() = findWebView(compose.activity.window.decorView)

    /** 切主题只改开着的页面的外壳样式：WebView 还是原来那个，不重新加载，也不再读文件（这里已经删掉）。 */
    @Test
    fun themeSwitchKeepsTheWebViewAndDoesNotReadTheFileAgain() {
        withTestDir("html-theme") { dir ->
            val file = File(dir, "fragment.html").apply { writeText("<p>片段</p>") }
            var dark by mutableStateOf(false)
            compose.setContent {
                ZetaTheme(darkTheme = dark) {
                    HtmlPreviewPage(
                        target =
                            HtmlPreviewTarget(
                                title = "片段",
                                backend = Fixtures.workstation.id,
                                path = "",
                                localFile = file,
                            ),
                        onBack = {},
                    )
                }
            }
            awaitUi { webView() != null }
            val opened = checkNotNull(webView())
            assertNull(shadowOf(opened).lastEvaluatedJavascript)
            assertEquals(HtmlPreviewPolicy.ENTRY_URL, shadowOf(opened).lastLoadedUrl)
            file.delete()

            dark = true
            advanceUi()
            assertEquals(htmlFragmentThemeScript(true), shadowOf(opened).lastEvaluatedJavascript)
            assertSame(opened, webView())
            assertEquals(0, shadowOf(opened).reloadInvocations)

            dark = false
            advanceUi()
            assertEquals(htmlFragmentThemeScript(false), shadowOf(opened).lastEvaluatedJavascript)
            assertSame(opened, webView())
        }
    }
}
