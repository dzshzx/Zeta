package com.dzshzx.zeta.ui

import com.dzshzx.zeta.sourcesMatching
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 界面测试源码守卫：
 * - 禁止直接调用 Compose 测试规则的 `waitUntil`（不执行主线程排队消息，等待后台线程投回结果时容易偶发超时），统一改用 core 的 `awaitMain()` 或
 *   [ComposeUiTest.awaitUi]。
 * - 禁止在 `ui/` 测试中直接写固定 `Thread.sleep`（仅允许条件轮询等待工具内部的退避休眠）。
 * - 涉及 `fontScale`、像素采样、毛玻璃背景录制或真实 `Bitmap` 编解码的界面测试必须显式标注
 *   `@GraphicsMode(GraphicsMode.Mode.NATIVE)`，防止在 `LEGACY` 图形模式下文字宽度与像素退化导致假绿。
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

    @Test
    fun noFixedSleepInUiTests() {
        assertEquals(
            "界面测试禁止直接写 Thread.sleep，纯时钟推进用 advanceUi()，等后台结果用 awaitUi() / awaitNodes()",
            emptyList<String>(),
            sourcesMatching(
                "src/test/kotlin/com/dzshzx/zeta/ui",
                Regex("""Thread\.sleep\("""),
                except =
                    setOf(
                        "ComposeUiTest.kt",
                        "AnswerRevealTest.kt",
                        "ToolPermissionsDetailTest.kt",
                        "UiTestSourcesTest.kt",
                    ),
            ),
        )
        // ComposeUiTest 本身只允许 awaitUi 轮询退避这一处 Thread.sleep
        val sleepLines =
            File("src/test/kotlin/com/dzshzx/zeta/ui/ComposeUiTest.kt").readLines().count {
                it.contains("Thread.sleep(")
            }
        assertEquals("ComposeUiTest 仅允许 awaitUi 保留 1 处轮询退避 Thread.sleep", 1, sleepLines)
    }

    @Test
    fun textMetricAndPixelUiTestsRequireNativeGraphics() {
        val sensitive =
            Regex(
                """\b(fontScale|captureToImage|rememberPageBackdrop|Bitmap\.createBitmap|BitmapFactory|StaticLayout)\b""",
            )
        val nativeAnnotation = Regex("""@GraphicsMode\(GraphicsMode\.Mode\.NATIVE\)""")
        val missing =
            File("src/test/kotlin/com/dzshzx/zeta/ui")
                .walk()
                .filter {
                    it.extension == "kt" &&
                        it.name.endsWith("Test.kt") &&
                        it.name != "UiTestSourcesTest.kt"
                }
                .filter { file ->
                    val text = file.readText()
                    sensitive.containsMatchIn(text) && !nativeAnnotation.containsMatchIn(text)
                }
                .map { it.name }
                .sorted()
                .toList()
        assertEquals(
            "依赖真实排版度量、像素采样、背景录制或位图编解码的 UI 测试须标注 @GraphicsMode(GraphicsMode.Mode.NATIVE)",
            emptyList<String>(),
            missing,
        )
    }
}
