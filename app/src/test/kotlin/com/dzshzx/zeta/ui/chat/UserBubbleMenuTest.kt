package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.markdown.LocalTextFinder
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.TestInlineStyle
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

class UserBubbleMenuTest : ComposeUiTest() {
    @Test
    fun imageOnlyUserMessageOpensLongPressMenu() {
        val runtime = Fixtures.readyRuntime(app)
        var deleted = false
        val item =
            UserItem(
                id = "u-img",
                text = "",
                images = listOf(InlineImage(key = "img-1", base64 = PNG)),
            )
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        UserBubble(
                            item = item,
                            onEdit = {},
                            onDelete = { deleted = true },
                            onSave = {},
                        )
                    }
                }
            }
        }
        awaitNodes(hasContentDescription(Strings.chatImage()))
        compose.onNodeWithContentDescription(Strings.chatImage()).performTouchInput { longClick() }
        advanceUi(1000)

        compose.onAllNodesWithText(Strings.chatCopy()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatSaveAsPrompt()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatEdit()).assertCountEquals(1)
        compose.onNodeWithText(Strings.chatDelete()).performClick()
        advanceUi(400)
        assertTrue("点击删除应触发回调", deleted)
    }

    @Test
    fun fileOnlyUserMessageOpensLongPressMenu() {
        val runtime = Fixtures.readyRuntime(app)
        var edited = false
        val item = UserItem(id = "u-file", text = "", files = listOf("/workspace/report.pdf"))
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        UserBubble(
                            item = item,
                            onEdit = { edited = true },
                            onDelete = {},
                            onSave = {},
                        )
                    }
                }
            }
        }
        advanceUi(400)
        compose.onNodeWithText("report.pdf").performTouchInput { longClick() }
        advanceUi(1000)

        compose.onAllNodesWithText(Strings.chatCopy()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatSaveAsPrompt()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.chatDelete()).assertCountEquals(1)
        compose.onNodeWithText(Strings.chatEdit()).performClick()
        advanceUi(400)
        assertTrue("点击编辑应触发回调", edited)
    }

    @Test
    fun textUserMessageKeepsCopyAndSaveInMenu() {
        val runtime = Fixtures.readyRuntime(app)
        val item = UserItem(id = "u-text", text = "帮我查一下日志")
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        UserBubble(item = item, onEdit = {}, onDelete = {}, onSave = {})
                    }
                }
            }
        }
        advanceUi(400)
        compose.onNodeWithText("帮我查一下日志").performTouchInput { longClick() }
        advanceUi(1000)

        compose.onAllNodesWithText(Strings.chatCopy()).assertCountEquals(1)
        compose.onAllNodesWithText(Strings.chatSaveAsPrompt()).assertCountEquals(1)
        compose.onAllNodesWithText(Strings.chatEdit()).assertCountEquals(1)
        compose.onAllNodesWithText(Strings.chatDelete()).assertCountEquals(1)
    }

    @Test
    fun longUserBubbleCollapsesExpandsAndAutoExpandsOnFind() {
        val runtime = Fixtures.readyRuntime(app)
        val find = ChatFindState()
        val body =
            (1..28).joinToString("\n") { i ->
                "$i. 检查 `pkg_$i/file_$i.kt` 与 **条目 $i**" + if (i == 28) " NEEDLE_TAIL" else ""
            }
        val item = UserItem(id = "u-long", text = body)
        var expandedCalls = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    CompositionLocalProvider(LocalTextFinder provides find) {
                        Scaffold {
                            UserBubble(
                                item = item,
                                onExpandText = { expandedCalls++ },
                                collapsedLines = 12,
                            )
                        }
                    }
                }
            }
        }
        advanceUi(400)
        compose.onNodeWithText(Strings.chatExpand()).assertExists()
        compose.onAllNodesWithText("NEEDLE_TAIL", substring = true).assertCountEquals(0)

        compose.onNodeWithText(Strings.chatExpand()).performClick()
        advanceUi(400)
        assertEquals(1, expandedCalls)
        compose.onNodeWithText(Strings.chatCollapse()).assertExists()
        compose.onNodeWithText("NEEDLE_TAIL", substring = true).assertExists()

        compose.onNodeWithText(Strings.chatCollapse()).performClick()
        advanceUi(400)
        compose.onNodeWithText(Strings.chatExpand()).assertExists()
        compose.onAllNodesWithText("NEEDLE_TAIL", substring = true).assertCountEquals(0)

        val segments = FindSegments(TestInlineStyle).of(listOf(item))
        val matches = ChatFind.matches(segments, "NEEDLE_TAIL")
        assertEquals(1, matches.size)
        compose.runOnUiThread { find.update("NEEDLE_TAIL", matches, mapOf(item.id to 0)) }
        advanceUi(400)
        compose.onNodeWithText("NEEDLE_TAIL", substring = true).assertExists()
        compose.onAllNodesWithText(Strings.chatCollapse()).assertCountEquals(0)
    }

    @Test
    fun markdownSourceTextSkipsWeightSpanOnPlainCodeBackticksAndCachesResult() {
        val runtime = Fixtures.readyRuntime(app)
        val text = "普通 `code_a` 与 **粗体** 和 # 标题"
        val denseLine = "`a` ".repeat(2000)
        var firstResult: androidx.compose.ui.text.AnnotatedString? = null
        var secondResult: androidx.compose.ui.text.AnnotatedString? = null
        var afterDenseResult: androidx.compose.ui.text.AnnotatedString? = null
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    val style = rememberMarkdownStyle(MarkdownTone.Answer)
                    firstResult = cachedMarkdownSourceText(text, style)
                    secondResult = cachedMarkdownSourceText(text, style)
                    // 单条高密度长行权重超过单条准入上限时不应冲刷掉已有缓存。
                    cachedMarkdownSourceText(denseLine, style)
                    afterDenseResult = cachedMarkdownSourceText(text, style)
                }
            }
        }
        compose.waitForIdle()
        val styled = firstResult!!
        assertSame("同内容同配色应命中缓存", styled, secondResult)
        assertSame("超权重密排长行不应驱逐已有缓存", styled, afterDenseResult)
        val openTick = text.indexOf('`')
        val tickSpans = styled.spanStyles.filter { it.start == openTick && it.end == openTick + 1 }
        assertTrue("反引号应有颜色标记", tickSpans.isNotEmpty())
        assertTrue(
            "普通行内代码反引号不应额外挂 fontWeight 触发 TypefaceSpan",
            tickSpans.all { it.item.fontWeight == null },
        )
        val boldStar = text.indexOf("**")
        val boldMarkerSpan =
            styled.spanStyles.firstOrNull { it.start == boldStar && it.end == boldStar + 2 }
        assertEquals(ZetaFontWeight.Body, boldMarkerSpan?.item?.fontWeight)
        assertNull(
            "普通正文前缀不应附加 SpanStyle",
            styled.spanStyles.firstOrNull { it.start == 0 && it.end == 2 },
        )
    }

    @Test
    fun longPeerMessageTruncatesAndMatchesChunkedFind() {
        val runtime = Fixtures.readyRuntime(app)
        val find = ChatFindState()
        val body =
            (1..28).joinToString("\n") { i ->
                "第 $i 行跨会话消息内容" + if (i == 28) " PEER_TAIL_HIT" else ""
            }
        val item = UserItem(id = "u-peer-long", text = body, peer = "worker-1")
        var expandedCalls = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    CompositionLocalProvider(LocalTextFinder provides find) {
                        Scaffold {
                            UserBubble(
                                item = item,
                                onExpandText = { expandedCalls++ },
                            )
                        }
                    }
                }
            }
        }
        advanceUi(400)
        compose.onAllNodesWithText("PEER_TAIL_HIT", substring = true).assertCountEquals(0)

        compose.onNodeWithText("worker-1", substring = true).performClick()
        advanceUi(400)
        assertEquals(1, expandedCalls)
        compose.onNodeWithText("PEER_TAIL_HIT", substring = true).assertExists()

        compose.onNodeWithText("worker-1", substring = true).performClick()
        advanceUi(400)
        compose.onAllNodesWithText("PEER_TAIL_HIT", substring = true).assertCountEquals(0)

        val segments = FindSegments(TestInlineStyle).of(listOf(item))
        val matches = ChatFind.matches(segments, "PEER_TAIL_HIT")
        assertEquals(1, matches.size)
        assertTrue("后半段应落在非 0 的 chunk block 上", matches.single().block > 0)
        compose.runOnUiThread { find.update("PEER_TAIL_HIT", matches, mapOf(item.id to 0)) }
        advanceUi(400)
        compose.onNodeWithText("PEER_TAIL_HIT", substring = true).assertExists()
        assertTrue("分段查找应上报当前命中坐标", find.placedFor(matches.single()) != null)
        assertEquals(1, expandedCalls)
    }

    private companion object {
        const val PNG =
            "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"
    }
}
