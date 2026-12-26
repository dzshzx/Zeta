package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.snapshots.SnapshotStateObserver
import androidx.compose.ui.graphics.Color
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.userTurns
import com.dzshzx.zeta.ui.markdown.MarkdownDocument
import com.dzshzx.zeta.ui.markdown.MarkdownInlineStyle
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 测试：紧凑列表预解析识别与 [TurnIndexHolder] 隔离历史轮次订阅。 */
class ChatListPerfTest {
    @Test
    fun looksLikeMultiBlockMarkdownDetectsCompactListsHeadingsAndFences() {
        val compactBullet = buildString {
            append("下面列出本次需要依次检查的核心事项：\n")
            repeat(6) { i -> append("- 第 $i 项：检查滑动帧率与重组路径\n") }
        }
        assertTrue("长紧凑无序列表必须进入后台预解析", looksLikeMultiBlockMarkdown(compactBullet))

        val compactOrdered = buildString {
            append("按照以下顺序完成验证：\n")
            repeat(6) { i -> append("${i + 1}. 步骤 ${i + 1}：核对索引与布局偏移\n") }
        }
        assertTrue("长紧凑有序列表必须进入后台预解析", looksLikeMultiBlockMarkdown(compactOrdered))

        val headingsAndFence = buildString {
            append("# 第一章 概览与性能基线说明文档正文填充字符字符字符字符字符字符字符字符字符字符\n")
            append("## 第二章 优化细节说明正文填充字符字符字符字符字符字符字符字符字符字符\n")
            append("```kotlin\nval x = 1\nval y = 2\nval z = x + y\nprintln(z)\n```\n")
        }
        assertTrue("含多个标题与围栏代码的文本必须进入后台预解析", looksLikeMultiBlockMarkdown(headingsAndFence))

        val plainParagraph =
            "这是一段没有空行、没有列表项、没有标题、也没有围栏代码的连续长文本。" +
                "它只用于验证普通纯文本长段不会被误判为多块 Markdown 而浪费后台解析资源。" +
                "继续补充一点文字以确保长度超过阈值一百二十字符。"
        assertFalse("单段纯文本不应误触发后台预解析", looksLikeMultiBlockMarkdown(plainParagraph))
    }

    @Test
    fun turnIndexHolderKeepsHistoricalTurnLookupStableWhenRoundLastAdvances() {
        val initialItems =
            listOf(
                UserItem("u1", "第一问", roundLast = "a1"),
                AnswerItem("a1", "第一答", streaming = false),
                UserItem("u2", "第二问", roundLast = "w1"),
            )
        val holder = TurnIndexHolder(TurnIndex(userTurns(initialItems)))
        val oldEntry = derivedStateOf { holder.value.byLast["a1"] }
        val nonLastEntry = derivedStateOf { holder.value.byLast["w1"] }
        val newEntry = derivedStateOf { holder.value.byLast["a2"] }

        var oldInvalidations = 0
        var nonLastInvalidations = 0
        var newInvalidations = 0
        var beforeOld: com.dzshzx.zeta.core.Turn? = null
        val observer = SnapshotStateObserver { it() }
        observer.start()
        try {
            observer.observeReads("old", { oldInvalidations++ }) { beforeOld = oldEntry.value }
            observer.observeReads("nonLast", { nonLastInvalidations++ }) { nonLastEntry.value }
            observer.observeReads("new", { newInvalidations++ }) { newEntry.value }
            assertNotNull(beforeOld)
            assertNotNull(nonLastEntry.value)
            assertNull(newEntry.value)

            // 模拟当前轮追加新条目，roundLast 从 w1 推进到 a2。
            val updatedItems =
                listOf(
                    UserItem("u1", "第一问", roundLast = "a1"),
                    AnswerItem("a1", "第一答", streaming = false),
                    UserItem("u2", "第二问", roundLast = "a2"),
                    AnswerItem("a2", "第二答", streaming = false),
                )
            Snapshot.withMutableSnapshot {
                holder.value = TurnIndex(userTurns(updatedItems))
            }

            assertEquals("历史条目 u1/a1 的 Turn 应完全相等且保持稳定", beforeOld, oldEntry.value)
            assertNull("旧当轮尾部 w1 应不再命中", nonLastEntry.value)
            assertEquals("u2", newEntry.value?.user?.id)
            assertEquals("历史条目 derivedStateOf 结果未变不应触发下游回调", 0, oldInvalidations)
            assertEquals("旧当轮尾部 w1 变更应触发回调", 1, nonLastInvalidations)
            assertEquals("新当轮尾部 a2 变更应触发回调", 1, newInvalidations)
        } finally {
            observer.stop()
        }
    }

    @Test
    fun flattenedChatPlanSupportsDualLayerActiveOverlayWithoutCopyingStaticMap() {
        val items =
            listOf(
                UserItem("u1", "问"),
                AnswerItem("a1", "静态答", streaming = false),
                AnswerItem("a2", "流式答", streaming = true),
            )
        val plan =
            buildFlattenedChatPlan(
                shown = items,
                leading = 0,
                virtualizedById = emptyMap(),
                activeVirtualizedById = emptyMap(),
            )
        assertEquals(3, plan.index.totalItems)
        assertFalse(plan.isVirtualized("a1"))
        assertEquals(0, plan.totalVirtualizedBlocks())
        assertEquals(1, plan.index.indexOfKey("a1"))
        assertEquals(2, plan.index.indexOfKey("a2"))
    }

    @Test
    fun themeChangePreservesExistingParsedStaticDocUntilNewStyleFinishes() {
        val lightStyle = MarkdownInlineStyle(linkColor = Color.Blue, codeColor = Color.Black)
        val darkStyle = MarkdownInlineStyle(linkColor = Color.Cyan, codeColor = Color.White)
        val text = "同一段长回答文本"
        val lightDoc = MarkdownDocument(emptyList())
        val darkDoc = MarkdownDocument(emptyList())
        val cached = ParsedStaticDoc(text = text, inlineStyle = lightStyle, document = lightDoc)

        // 切到深色瞬间：旧文档在全局缓存尚未命中深色配色前仍作为结构兜底保留，防止列表坍缩跳位；
        // 但 isParsedStaticDocFresh 为 false，仍会触发后台按深色配色重解析。
        assertTrue(isParsedStaticDocFresh(cached, text, lightStyle))
        assertFalse(isParsedStaticDocFresh(cached, text, darkStyle))
        assertSame(
            lightDoc,
            resolveStaticMarkdownDocument(
                text = text,
                inlineStyle = darkStyle,
                globalCached = null,
                localCached = cached,
            ),
        )
        // 文本改变时不可复用旧文档。
        assertNull(
            resolveStaticMarkdownDocument(
                text = "另一段不同文本",
                inlineStyle = darkStyle,
                globalCached = null,
                localCached = cached,
            ),
        )
        // 全局缓存命中深色配色后优先返回新文档。
        assertSame(
            darkDoc,
            resolveStaticMarkdownDocument(
                text = text,
                inlineStyle = darkStyle,
                globalCached = darkDoc,
                localCached = cached,
            ),
        )
    }
}
