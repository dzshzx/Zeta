package com.dzshzx.zeta.shots

import com.dzshzx.zeta.sourcesMatching
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 测试里不直接用这几个 Compose 测试函数：
 * - performScrollTo / performScrollToNode（截图测试）：时钟不自动前进时会死循环，用 [ShotTest.scrollIntoView]；
 * - Compose 测试规则的 waitUntil（所有测试）：不执行主线程排队的消息，等后台线程投回来的结果会偶尔等不到，用 core 的
 *   awaitMain；等页面协程（rememberCoroutineScope）的结果用 [ShotTest.awaitUi]。
 */
class ShotSourcesTest {
    /** [dir] 下有一行匹配 [pattern] 的源文件，ShotTest 自己和这个检查除外。 */
    private fun offenders(dir: String, pattern: Regex) =
        sourcesMatching(dir, pattern, except = setOf("ShotTest.kt", "ShotSourcesTest.kt"))

    @Test
    fun noRawScrollTo() =
        assertEquals(
            "改用 scrollIntoView()",
            emptyList<String>(),
            offenders(
                "src/test/kotlin/com/dzshzx/zeta/shots",
                Regex("""\.performScrollTo(Node)?\("""),
            ),
        )

    @Test
    fun noComposeWaitUntil() =
        assertEquals(
            "改用 awaitMain() 或 ShotTest.awaitUi()",
            emptyList<String>(),
            offenders("src/test/kotlin", Regex("""compose\.waitUntil\(""")),
        )

    /**
     * 截图测试找节点用的字（onNodeWithText、hasContentDescription、tap 等的字面量参数）不抄文字表（app/src/main/locales）里的句子，
     * 用 Strings 的取字函数。截图测试不在合入前检查里跑，抄来的字在改文案后要到每晚的全量检查才失败；这个检查在合入前检查里跑。
     * 测试数据里的字（会话标题、消息正文）照写，和文字表里的句子撞上时换一个。只看简体中文那份：截图测试用简体中文。
     */
    @Test
    fun findersUseStringsNotCatalogCopy() {
        val catalog = catalogSentences()
        assertTrue("文字表里没读到句子，路径不对？", catalog.size > 100)
        val copied =
            File(SHOTS)
                .walk()
                .filter { it.extension == "kt" }
                .sortedBy { it.name }
                .flatMap { file ->
                    file.readLines().withIndex().flatMap { (i, line) ->
                        FINDER.findAll(line)
                            .filter { m ->
                                catalog.any {
                                    it.covers(m.groupValues[2], "substring = true" in line)
                                }
                            }
                            .map { m -> "${file.name}:${i + 1}  \"${m.groupValues[2]}\"" }
                    }
                }
                .toList()
        assertEquals("这些找节点的字抄自文字表，改用 Strings 的取字函数", emptyList<String>(), copied)
    }

    /** 文字表里的一句：[pattern] 把占位符 `{…}` 换成任意文字；[pieces] 是占位符之间的固定文字。 */
    private class Sentence(text: String) {
        private val parts = text.split(PLACEHOLDER)
        private val pattern = Regex(parts.joinToString(".+") { Regex.escape(it) })
        private val pieces = parts.map { it.trim() }.filter { it.length >= 2 }

        /** [literal] 能由这句得到：整句匹配，或 [substring] 时字面量里的一段固定文字出自这句。 */
        fun covers(literal: String, substring: Boolean): Boolean {
            val filled = literal.replace(TEMPLATE, "0")
            if (pattern.matches(filled)) return true
            if (!substring) return false
            return filled
                .split(Regex("""\d+"""))
                .map { it.trim() }
                .filter { it.length >= 2 }
                .any { lit ->
                    pieces.any { lit in it }
                }
        }
    }

    private fun catalogSentences(): List<Sentence> =
        Json.parseToJsonElement(File(CATALOG).readText())
            .jsonObject
            .filterKeys { !it.startsWith("@") }
            .values
            .mapNotNull { (it as? JsonPrimitive)?.takeIf { p -> p.isString }?.content }
            // 只有占位符、没有固定文字的句子（如「{name}：{value}」）对得上一切，不算
            .filter { it.replace(PLACEHOLDER, "").trim().length >= 2 }
            .map(::Sentence)

    private companion object {
        const val SHOTS = "src/test/kotlin/com/dzshzx/zeta/shots"
        const val CATALOG = "src/main/locales/zh-Hans.json"
        val FINDER =
            Regex(
                """\b(onNodeWithText|onAllNodesWithText|onNodeWithContentDescription|""" +
                    """onAllNodesWithContentDescription|hasText|hasContentDescription|waitForText|awaitText|tap|longPress|scrollListTo)""" +
                    """\("((?:[^"\\]|\\.)*)"""",
            )
        val PLACEHOLDER = Regex("""\{[^{}]*\}""")
        val TEMPLATE = Regex("""\$\{[^}]*\}|\$\w+""")
    }
}
