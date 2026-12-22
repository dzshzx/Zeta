package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.assistant.SuggestionRow
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.browser.BrowserTopBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LargeFontElasticityTest : ComposeUiTest() {
    @Test
    fun pageTopBarExpandsForTwoLineTitleAtDoubleFontScale() {
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(
                    LocalDensity provides Density(density = 2f, fontScale = 2f),
                ) {
                    Box(Modifier.width(320.dp)) {
                        PageTopBar(
                            title = "",
                            isContentScrolled = false,
                            modifier = Modifier.testTag("elastic-top-bar"),
                            titleContent = {
                                Column {
                                    Text(
                                        text = "很长的会话标题",
                                        style = MiuixTheme.textStyles.headline2,
                                        maxLines = 1,
                                    )
                                    Text(
                                        text = "工作站 · Opus 5.5",
                                        style = MiuixTheme.textStyles.footnote2,
                                        maxLines = 1,
                                    )
                                }
                            },
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val bar = compose.onNodeWithTag("elastic-top-bar").getBoundsInRoot()
        val line1 = compose.onNodeWithText("很长的会话标题").getBoundsInRoot()
        val line2 = compose.onNodeWithText("工作站 · Opus 5.5").getBoundsInRoot()
        assertTrue("2.0x 大字号双行顶栏应突破 52dp 撑高：actual=${bar.height}", bar.height > 56.dp)
        assertTrue("首行不超出顶栏上界", line1.top >= bar.top)
        assertTrue(
            "次行不超出顶栏下界：line2Bottom=${line2.bottom} barBottom=${bar.bottom}",
            line2.bottom <= bar.bottom + 1.dp,
        )
    }

    @Test
    fun buttonBarWrapsUnderLargeFontScalePreservingOrder() {
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(
                    LocalDensity provides Density(density = 2f, fontScale = 1.5f),
                ) {
                    Box(Modifier.width(300.dp)) {
                        ButtonBar(
                            ButtonBarAction("取消归档", onClick = {}),
                            ButtonBarAction("稍后再说", onClick = {}),
                            ButtonBarAction("立即允许", role = ButtonRole.Primary, onClick = {}),
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val first = compose.onNodeWithText("取消归档").getBoundsInRoot()
        val second = compose.onNodeWithText("稍后再说").getBoundsInRoot()
        val primary = compose.onNodeWithText("立即允许").getBoundsInRoot()
        assertTrue("1.5x 三按钮应自动换到第二行避免挤压", primary.top >= first.bottom)
        assertTrue("同行按钮左到右不重叠", first.right <= second.left)
        assertTrue("所有按钮均保持在 300dp 宽度内", second.right <= 301.dp && primary.right <= 301.dp)
    }

    @Test
    fun dialogOptionRowBadgeStaysUnclippedAtDoubleFontScale() {
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(
                    LocalDensity provides Density(density = 2f, fontScale = 2f),
                ) {
                    Box(Modifier.width(300.dp)) {
                        DialogOptionRow(
                            title = "极长选项标题用于验证大字号弹性排版",
                            checked = true,
                            kind = DialogOptionKind.Radio,
                            badge = "推荐方案",
                            onCheckedChange = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val title =
            compose.onNodeWithText("极长选项标题用于验证大字号弹性排版", useUnmergedTree = true).getBoundsInRoot()
        val badge = compose.onNodeWithText("推荐方案", useUnmergedTree = true).getBoundsInRoot()
        assertTrue(
            "徽标应在标题右侧且不重叠：titleRight=${title.right} badgeLeft=${badge.left}",
            title.right <= badge.left + 1.dp,
        )
        assertTrue("徽标不被容器右缘裁切：badgeRight=${badge.right}", badge.right <= 301.dp)
    }

    @Test
    fun browserTopBarExpandsForDoubleFontScale() {
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(
                    LocalDensity provides Density(density = 2f, fontScale = 2f),
                ) {
                    Box(Modifier.width(320.dp).testTag("browser-bar")) {
                        BrowserTopBar(
                            editing = false,
                            host = "docs.example.com",
                            address = TextFieldValue("https://docs.example.com"),
                            url = "https://docs.example.com",
                            canGoBack = true,
                            onGoBack = {},
                            onExit = {},
                            onStartEdit = {},
                            onAddressChange = {},
                            onGo = {},
                            onCancelEdit = {},
                            menu = emptyList(),
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val bar = compose.onNodeWithTag("browser-bar").getBoundsInRoot()
        val host = compose.onNodeWithText("docs.example.com").getBoundsInRoot()
        assertTrue(
            "地址文字垂直完整容纳在顶栏内：host=$host bar=$bar",
            host.top >= bar.top && host.bottom <= bar.bottom + 1.dp,
        )
    }

    @Test
    fun assistantSuggestionChipsRespectMaxWidthAtLargeFontScale() {
        val longChip = "帮我把当前页面里的关键数据和待办事项全部整理成清单"
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(
                    LocalDensity provides Density(density = 2f, fontScale = 1.5f),
                ) {
                    Box(Modifier.width(320.dp)) {
                        SuggestionRow(
                            suggestions = listOf(longChip, "总结要点"),
                            shown = true,
                            onPick = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val chipBounds = compose.onNodeWithText(longChip).getBoundsInRoot()
        compose.onNodeWithText(longChip).assertIsDisplayed()
        assertTrue(
            "大字号建议胶囊应受 260dp 宽上限约束折成两行不劈半：width=${chipBounds.width}",
            chipBounds.width <= 261.dp,
        )
    }
}
