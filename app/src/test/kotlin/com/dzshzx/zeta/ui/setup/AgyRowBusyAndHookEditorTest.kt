package com.dzshzx.zeta.ui.setup

import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.AgyHookDraft
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 验证 Agy 列表行级加载态不锁整张表，以及钩子弹窗本地化字段与事件下拉选择。 */
class AgyRowBusyAndHookEditorTest : ShotTest() {
    @Test
    fun sidecarRowBusyDoesNotLockOtherRows() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val listJson =
            """[
                {"id":"sc-a","displayName":"Sidecar A","description":"First","enabled":false},
                {"id":"sc-b","displayName":"Sidecar B","description":"Second","enabled":true}
            ]"""
        val updatedJson =
            """[
                {"id":"sc-a","displayName":"Sidecar A","description":"First","enabled":true},
                {"id":"sc-b","displayName":"Sidecar B","description":"Second","enabled":true}
            ]"""
        core.respond = { call ->
            when (call.method) {
                "config.sidecars.list" -> listJson
                "config.sidecars.setEnabled" -> {
                    started.countDown()
                    assertTrue(release.await(5, TimeUnit.SECONDS))
                    updatedJson
                }
                else -> core.defaultReply(call)
            }
        }

        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                AgySidecarsScreen(
                    hub = hub,
                    backend = Backends.LOCAL,
                    harness = Harnesses.AGY,
                    onBack = {},
                )
            }
        }
        awaitNodes(hasText("Sidecar A"))
        compose.onNodeWithText("Sidecar A").assertIsEnabled()
        compose.onNodeWithText("Sidecar B").assertIsEnabled()

        compose.onNodeWithText("Sidecar A").performClick()
        assertTrue(started.await(5, TimeUnit.SECONDS))
        compose.waitForIdle()

        // 仅正在操作的 Sidecar A 进入加载不可点，Sidecar B 仍可交互
        compose.onNodeWithText("Sidecar A").assertHasNoClickAction()
        compose.onNodeWithText("Sidecar B").assertHasClickAction().assertIsEnabled()

        release.countDown()
        awaitUi {
            runCatching {
                compose.onNodeWithText("Sidecar A").assertHasClickAction().assertIsEnabled()
            }
                .isSuccess
        }
    }

    @Test
    fun hookEditorUsesLocalizedLabelsAndEventDropdown() {
        var saved: AgyHookDraft? = null
        val initial =
            AgyHookDraft(
                originalName = "check",
                name = "check",
                scope = "user",
                enabled = true,
                event = "PreToolUse",
                matcher = "",
                command = "echo ok",
                timeout = 30,
            )
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                MiuixPage(
                    title = Strings.setupAgyHooksTitle(),
                    onBack = {},
                    dialogs = {
                        HookEditorDialog(
                            draft = initial,
                            saving = false,
                            onDismiss = {},
                            onSave = { saved = it },
                        )
                    },
                ) {}
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.setupAgyHookScopeUser()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookScopeProject()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldName()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldEvent()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldMatcher()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldCommand()).assertIsDisplayed()
        compose.onNodeWithText(Strings.setupAgyHookFieldTimeout()).assertIsDisplayed()

        // 点事件下拉选 PostToolUse，再点保存
        compose.onNodeWithText("PreToolUse").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("PostToolUse").performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupClaudeSave()).performClick()
        compose.waitForIdle()

        assertNotNull(saved)
        assertEquals("PostToolUse", saved?.event)
        assertEquals(30, saved?.timeout)
    }
}
