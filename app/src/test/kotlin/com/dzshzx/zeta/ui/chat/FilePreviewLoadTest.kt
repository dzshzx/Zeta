package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Text

class FilePreviewLoadTest : ComposeUiTest() {
    /** 换文件后旧的那次才载入完：不得盖掉新内容，它打开的资源也得释放。 */
    @Test
    fun supersededLoadNeitherOverwritesNorLeaksItsContent() {
        val oldMayFinish = CountDownLatch(1)
        val oldStarted = CountDownLatch(1)
        val released = CopyOnWriteArrayList<String>()
        var target by mutableStateOf("old")
        var shown by mutableStateOf(true)
        compose.setContent {
            ZetaTheme {
                if (!shown) return@ZetaTheme
                val current = target
                val load =
                    rememberPreviewLoad(current, release = { released += it }) {
                        if (current == "old") {
                            oldStarted.countDown()
                            check(oldMayFinish.await(20, TimeUnit.SECONDS))
                        }
                        PreviewState.Ready("content-$current")
                    }
                PreviewLoadBody(load, PaddingValues()) { Text(it) }
            }
        }
        assertTrue(oldStarted.await(20, TimeUnit.SECONDS))
        target = "new"
        advanceUi()
        awaitNodes(hasText("content-new"))
        assertEquals(emptyList<String>(), released)

        oldMayFinish.countDown()
        awaitUi { released.isNotEmpty() }
        advanceUi()
        assertEquals(listOf("content-old"), released)
        compose.onNodeWithText("content-new").assertExists()
        compose.onNodeWithText("content-old").assertDoesNotExist()

        shown = false
        advanceUi()
        awaitUi { released.size == 2 }
        assertEquals(listOf("content-old", "content-new"), released)
    }

    /** 载入时抛出的异常当失败显示，重试后换成内容；重试期间不留着旧的失败提示。 */
    @Test
    fun thrownLoadShowsFailureAndRetryReplacesIt() {
        var attempts = 0
        val retryMayFinish = CountDownLatch(1)
        compose.setContent {
            ZetaTheme {
                val load =
                    rememberPreviewLoad<String>(Unit) {
                        if (attempts++ == 0) error("磁盘读不出来")
                        check(retryMayFinish.await(20, TimeUnit.SECONDS))
                        PreviewState.Ready("content")
                    }
                PreviewLoadBody(load, PaddingValues()) { Text(it) }
            }
        }
        awaitNodes(hasText(Strings.filePreviewLoadFailed("磁盘读不出来")))
        compose.onNodeWithText(Strings.commonRetry()).performClick()
        awaitUi { attempts == 2 }
        compose.onNodeWithText(Strings.commonRetry()).assertDoesNotExist()
        retryMayFinish.countDown()
        awaitNodes(hasText("content"))
    }
}
