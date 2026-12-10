package com.dzshzx.zeta.ui

import com.dzshzx.zeta.sourcesMatching
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 界面测试源码守卫：禁止直接调用 Compose 测试规则的 waitUntil（不执行主线程排队消息，等待后台线程投回结果时容易偶发超时）， 统一改用 core 的 awaitMain() 或
 * [ComposeUiTest.awaitUi]。
 */
class UiTestSourcesTest {
    @Test
    fun noComposeWaitUntil() =
        assertEquals(
            "改用 awaitMain() 或 ComposeUiTest.awaitUi()",
            emptyList<String>(),
            sourcesMatching(
                "src/test/kotlin",
                Regex("""compose\.waitUntil\("""),
                except = setOf("ComposeUiTest.kt", "UiTestSourcesTest.kt"),
            ),
        )
}
