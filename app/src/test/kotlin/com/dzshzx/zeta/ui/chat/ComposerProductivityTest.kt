package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.test.withKeyDown
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.emptyStableList
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** T-07 组合 UI 回归：`@file` 补全互斥、>3 行全屏编辑器共享 `TextFieldState`、硬件快捷键、以及顶栏/底栏产品红线守护。 */
class ComposerProductivityTest : ComposeUiTest() {
    @Test
    fun fileMentionPopupReplacesQueryAndIsMutuallyExclusiveWithSlash() {
        val draft = TextFieldState("check @comp", TextRange(11))
        var slashState by mutableStateOf(ComposerSlashState())
        var mentionState by
            mutableStateOf(
                ComposerMentionState(
                    query = "comp",
                    suggestions =
                        listOf(
                            MentionFileEntry("ui/chat/Composer.kt", "Composer.kt"),
                            MentionFileEntry(
                                "ui/chat/ComposerFileMention.kt",
                                "ComposerFileMention.kt",
                            ),
                        ),
                ),
            )

        compose.setContent {
            ZetaTheme {
                Composer(
                    state = draft,
                    busy = false,
                    enabled = true,
                    attachments = emptyStableList(),
                    files = emptyStableList(),
                    onPickImages = {},
                    onTakePhoto = {},
                    onPickFiles = {},
                    onEnterPath = {},
                    onOpenPrompts = {},
                    onRemoveAttachment = {},
                    onRemoveFile = {},
                    onSend = {},
                    onStop = {},
                    slash = slashState,
                    mention = mentionState,
                    onPickMention = { entry ->
                        val trigger = parseMentionTrigger(draft.text.toString(), draft.selection)!!
                        val (nextText, nextCaret) =
                            applyFileMention(draft.text.toString(), trigger, entry.relativePath)
                        draft.edit {
                            replace(0, length, nextText)
                            selection = TextRange(nextCaret)
                        }
                        mentionState = ComposerMentionState()
                    },
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("@Composer.kt").assertExists()

        // 当 slash 建议非空时，与 @file 弹窗严格互斥（slash 优先显示）
        compose.runOnIdle {
            slashState =
                ComposerSlashState(
                    trigger = '/',
                    suggestions = listOf(SlashCommand("compact", "压缩上下文", "")),
                )
        }
        compose.waitForIdle()
        compose.onNodeWithText("/compact").assertExists()
        compose.onNodeWithText("@Composer.kt").assertDoesNotExist()

        // 恢复仅 @file 并点选
        compose.runOnIdle { slashState = ComposerSlashState() }
        compose.waitForIdle()
        compose.onNodeWithText("@Composer.kt").performClick()
        compose.waitForIdle()
        assertEquals("check @ui/chat/Composer.kt ", draft.text.toString())
    }

    @Test
    fun expandButtonAppearsAboveThreeLinesAndFullScreenSharesExactTextFieldState() {
        val draft = TextFieldState("line 1\nline 2\nline 3")
        val sent = mutableListOf<String>()

        compose.setContent {
            ZetaTheme {
                Composer(
                    state = draft,
                    busy = false,
                    enabled = true,
                    attachments = emptyStableList(),
                    files = emptyStableList(),
                    onPickImages = {},
                    onTakePhoto = {},
                    onPickFiles = {},
                    onEnterPath = {},
                    onOpenPrompts = {},
                    onRemoveAttachment = {},
                    onRemoveFile = {},
                    onSend = { sent += it },
                    onStop = {},
                )
            }
        }
        compose.waitForIdle()
        // 3 行以内不显示全屏展开按钮
        compose.onNodeWithContentDescription(Strings.composerExpandEditor()).assertDoesNotExist()

        // 增至 4 行后展开按钮浮现且保持紧凑 32dp 视觉圆
        compose.runOnIdle { draft.edit { append("\nline 4") } }
        compose.waitForIdle()
        val expandNode = compose.onNodeWithContentDescription(Strings.composerExpandEditor())
        expandNode.assertExists()
        val bounds = expandNode.getBoundsInRoot()
        assertTrue(
            "展开钮尺寸应为紧凑 32dp（实际 ${bounds.width}×${bounds.height}）",
            bounds.width in 31.5.dp..32.5.dp && bounds.height in 31.5.dp..32.5.dp,
        )

        // 点击展开全屏编辑器，修改同一份 TextFieldState 后收起并验证零丢失
        expandNode.performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.composerCollapseEditor()).assertExists()

        compose.runOnIdle { draft.edit { append("\nline 5 from fullscreen") } }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.composerCollapseEditor()).performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.composerCollapseEditor()).assertDoesNotExist()
        assertEquals(
            "line 1\nline 2\nline 3\nline 4\nline 5 from fullscreen",
            draft.text.toString(),
        )

        // 再次打开并在全屏编辑器内直接发送
        compose.onNodeWithContentDescription(Strings.composerExpandEditor()).performClick()
        compose.waitForIdle()
        compose
            .onNode(hasContentDescription(Strings.composerSend()) and hasAnyAncestor(isDialog()))
            .performClick()
        compose.waitForIdle()
        assertEquals(listOf("line 1\nline 2\nline 3\nline 4\nline 5 from fullscreen"), sent)
        compose.onNodeWithContentDescription(Strings.composerCollapseEditor()).assertDoesNotExist()
    }

    @OptIn(ExperimentalTestApi::class)
    @Test
    fun keyboardShortcutsModifierDispatchesAllActions() {
        val fired = mutableListOf<String>()
        val focus = FocusRequester()
        val draft = TextFieldState("hello")

        compose.setContent {
            ZetaTheme {
                Box(
                    modifier =
                        Modifier.fillMaxSize()
                            .testTag("shortcut-root")
                            .chatKeyboardShortcuts(
                                ChatShortcutHandlers(
                                    onSend = {
                                        fired += "send"
                                        true
                                    },
                                    onOpenSessionSearch = {
                                        fired += "search"
                                        true
                                    },
                                    onNewChat = {
                                        fired += "new"
                                        true
                                    },
                                    onOpenFind = {
                                        fired += "find"
                                        true
                                    },
                                    onEscape = {
                                        fired += "escape"
                                        true
                                    },
                                    onPrevUserTurn = {
                                        fired += "prev"
                                        true
                                    },
                                    onNextUserTurn = {
                                        fired += "next"
                                        true
                                    },
                                ),
                            ),
                ) {
                    Composer(
                        state = draft,
                        busy = false,
                        enabled = true,
                        attachments = emptyStableList(),
                        files = emptyStableList(),
                        onPickImages = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = {},
                        onStop = {},
                        focus = focus,
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.runOnIdle { focus.requestFocus() }
        compose.waitForIdle()

        val root = compose.onNodeWithTag("shortcut-root")
        root.performKeyInput { withKeyDown(Key.CtrlLeft) { pressKey(Key.Enter) } }
        root.performKeyInput { withKeyDown(Key.CtrlLeft) { pressKey(Key.K) } }
        root.performKeyInput { withKeyDown(Key.CtrlLeft) { pressKey(Key.N) } }
        root.performKeyInput { withKeyDown(Key.MetaLeft) { pressKey(Key.F) } }
        root.performKeyInput { pressKey(Key.Escape) }
        root.performKeyInput { withKeyDown(Key.AltLeft) { pressKey(Key.DirectionUp) } }
        root.performKeyInput { withKeyDown(Key.AltLeft) { pressKey(Key.DirectionDown) } }
        compose.waitForIdle()

        assertEquals(listOf("send", "search", "new", "find", "escape", "prev", "next"), fired)
    }

    @Test
    fun hardRedlinesNoTopBarNewChatButtonAndUnchangedBottomBarIconSizes() {
        val draft = TextFieldState()
        compose.setContent {
            ZetaTheme {
                Box(Modifier.fillMaxSize()) {
                    ChatTopBar(
                        listState = null,
                        onOpenPane = {},
                        onNewChat = {},
                        onEnd = null,
                        onOpenSettings = {},
                        onFind = null,
                        onLaunch = null,
                        launchActive = false,
                        backgroundCount = null,
                        onBackground = {},
                        artifactCount = 0,
                        onArtifacts = {},
                        onCopyLink = null,
                        title = {},
                    )
                    Composer(
                        state = draft,
                        busy = false,
                        enabled = true,
                        attachments = emptyStableList(),
                        files = emptyStableList(),
                        onPickImages = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = {},
                        onStop = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        // 顶栏禁止出现独立「新对话」图标按钮（必须保留在右上角溢出菜单里）
        compose.onNodeWithContentDescription(Strings.chatNewChat()).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatNewChat()).assertDoesNotExist()

        // 底栏按钮保持紧凑 36dp/20dp 视觉与命中规格（不再外扩 48dp 透明框）
        assertEquals(36.dp, IconButtonSize.Medium.box)
        assertEquals(20.dp, IconButtonSize.Medium.icon)
        val attachBounds =
            compose.onNodeWithContentDescription(Strings.composerAttach()).getBoundsInRoot()
        assertEquals(36f, attachBounds.width.value, 0.5f)
        assertEquals(36f, attachBounds.height.value, 0.5f)
    }
}
