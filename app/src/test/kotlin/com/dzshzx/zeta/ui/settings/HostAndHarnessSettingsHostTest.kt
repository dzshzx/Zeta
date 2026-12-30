package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

private fun ComposeUiTest.scrollUnmergedBaseTo(text: String) {
    val previous = compose.mainClock.autoAdvance
    compose.mainClock.autoAdvance = true
    try {
        compose
            .onAllNodes(hasScrollToNodeAction(), useUnmergedTree = true)
            .onFirst()
            .performScrollToNode(hasText(text))
    } finally {
        compose.mainClock.autoAdvance = previous
    }
}

class HostAndHarnessSettingsHostTest : ComposeUiTest() {
    private fun occludedClickableRow(text: String, excludeText: String? = null) =
        compose.onNode(
            (hasClickAction() and hasAnyDescendant(hasText(text))).let { base ->
                if (excludeText != null) base and !hasAnyDescendant(hasText(excludeText)) else base
            },
            useUnmergedTree = true,
        )

    @Test
    fun hostSettingsKeepsWatchedQuotasPollingWhileHarnessSubPageIsOpenAndPausesWhenOuterOccluded() {
        compose.mainClock.autoAdvance = false
        val transport = InMemoryHubTransport()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val bridge = checkNotNull(runtime.host.hubBridge)
        bridge.accounts.setForeground(true)
        val quota = runtime.accounts.quota(Fixtures.workstation.id, Harnesses.CODEX)
        quota.watch()
        bridge.flush()
        transport.clearCalls()

        var outerOccluded by mutableStateOf(false)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ProvidePageOcclusion(occluded = outerOccluded) {
                        HostSettingsScreen(
                            backend = Fixtures.workstation.id,
                            onBack = {},
                            onShowChat = {},
                            initialHarness = Harnesses.CODEX,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsHostAccountAndCli()).assertExists()

        // 先放过首帧 LaunchedEffect（service.refresh / quota.watch）并清空记录，确保后续只观测 60s 周期轮询。
        compose.mainClock.advanceTimeBy(1_000L)
        compose.waitForIdle()
        bridge.flush()
        transport.clearCalls()

        // 打开 HarnessSettingsScreen 遮住 RemoteHostScreen 后，KeepWatchedQuotasCurrent 仍在遮挡外侧持续轮询。
        compose.mainClock.advanceTimeBy(61_000L)
        compose.waitForIdle()
        bridge.flush()
        assertTrue(
            "HostSettingsScreen 打开子页期间应保持 60s 配额轮询供 AccountsEntry 使用",
            transport.calls("accounts").isNotEmpty(),
        )

        // 外层（如 SettingsScreen 顶层子页或退后台）遮挡整个 HostSettingsScreen 时，轮询正常暂停。
        compose.runOnIdle { outerOccluded = true }
        compose.waitForIdle()
        bridge.flush()
        transport.clearCalls()

        compose.mainClock.advanceTimeBy(180_000L)
        compose.waitForIdle()
        bridge.flush()
        assertEquals(
            "外层遮挡 HostSettingsScreen 时应暂停配额轮询",
            0,
            transport.calls("accounts").size,
        )

        // 解除外层遮挡后应恢复 60s 轮询。
        compose.runOnIdle { outerOccluded = false }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(61_000L)
        compose.waitForIdle()
        bridge.flush()
        assertTrue(
            "解除外层遮挡后应恢复 60s 配额轮询",
            transport.calls("accounts").isNotEmpty(),
        )
    }

    @Test
    fun hostSettingsEnforcesWriteMutexBetweenHarnessAndHostPage() {
        val runtime = Fixtures.readyRuntime(app)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onShowChat = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        // 1. 先打开 HarnessSettingsScreen（Codex）
        compose.onNodeWithText(Harnesses.title(Harnesses.CODEX)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsHostAccountAndCli()).assertExists()

        compose.onAllNodesWithText(Strings.settingsTitleSchedules()).assertCountEquals(0)
        scrollUnmergedBaseTo(Strings.settingsTitleSchedules())
        occludedClickableRow(Strings.settingsTitleSchedules())
            .performSemanticsAction(SemanticsActions.OnClick)
        compose.waitForIdle()
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsHostAccountAndCli()).assertExists()

        // 3. 返回关闭 HarnessSettingsScreen 后，再打开 HostPage（定时任务）应正常生效
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.settingsHostAccountAndCli()).assertCountEquals(0)

        compose.onNodeWithText(Strings.settingsTitleSchedules()).performClick()
        compose.waitForIdle()
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)

        compose
            .onAllNodes(
                hasText(Harnesses.title(Harnesses.CODEX)) and
                    hasClickAction() and
                    !hasText(Strings.settingsHostDefaultHarness()),
            )
            .assertCountEquals(0)
        scrollUnmergedBaseTo(Harnesses.title(Harnesses.CODEX))
        occludedClickableRow(
                text = Harnesses.title(Harnesses.CODEX),
                excludeText = Strings.settingsHostDefaultHarness(),
            )
            .performSemanticsAction(SemanticsActions.OnClick)
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.settingsHostAccountAndCli()).assertCountEquals(0)
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)

        // 5. 返回关闭 HostPage
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(0)
    }

    @Test
    fun fourLayerSettingsChainIsolatesNavigationAndPopsOneLayerPerBack() {
        val runtime = Fixtures.readyRuntime(app)
        var settingsBackHits = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    BackHandler { settingsBackHits++ }
                    SettingsScreen(onBack = { settingsBackHits++ })
                }
            }
        }
        compose.waitForIdle()

        // Layer 1 (SettingsScreen) -> Layer 2 (HostSettingsScreen)
        compose.onNodeWithText(Fixtures.workstation.name).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsHostHarnesses()).assertExists()

        // Layer 2 (HostSettingsScreen) -> Layer 3 (HarnessSettingsScreen)
        compose.onNodeWithText(Harnesses.title(Harnesses.CODEX)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsHostAccountAndCli()).assertExists()

        // Layer 3 (HarnessSettingsScreen) -> Layer 4 (AccountsScreen)
        compose.onNodeWithText(Strings.settingsAccountsTitle()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsAccountsGroup()).assertExists()

        // Back #1：仅关闭 Layer 4 (AccountsScreen)
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.settingsAccountsGroup()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsHostAccountAndCli()).assertExists()
        assertEquals(0, settingsBackHits)

        // Back #2：仅关闭 Layer 3 (HarnessSettingsScreen)
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.settingsHostAccountAndCli()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsHostHarnesses()).assertExists()
        assertEquals(0, settingsBackHits)

        // Back #3：仅关闭 Layer 2 (HostSettingsScreen)
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.settingsHostHarnesses()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsHomeDevices()).assertExists()
        assertEquals(0, settingsBackHits)

        // Back #4：回到最外层 SettingsScreen 返回处理
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(1, settingsBackHits)
    }

    @Test
    fun harnessSettingsBlocksOccludedRowClicksAndIsolatesBackWhileSubPageIsOpen() {
        val runtime = Fixtures.readyRuntime(app)
        var page by mutableStateOf<HarnessPage?>(null)
        var harnessBackHits = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HarnessSettingsScreen(
                        backend = Fixtures.workstation.id,
                        harness = Harnesses.CODEX,
                        page = page,
                        onOpen = { page = it },
                        onBack = { harnessBackHits++ },
                    )
                }
            }
        }
        compose.waitForIdle()

        // 打开 Accounts 子页
        compose.onNodeWithText(Strings.settingsAccountsTitle()).performClick()
        compose.waitForIdle()
        assertEquals(HarnessPage.Accounts, page)
        compose.onNodeWithText(Strings.settingsAccountsGroup()).assertExists()

        compose.onAllNodesWithText(Strings.settingsHostRules()).assertCountEquals(0)
        scrollUnmergedBaseTo(Strings.settingsHostRules())
        occludedClickableRow(Strings.settingsHostRules())
            .performSemanticsAction(SemanticsActions.OnClick)
        compose.waitForIdle()
        assertEquals(HarnessPage.Accounts, page)

        // 返回键仅关闭子页，不透传给外层 HarnessSettingsScreen
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertNull(page)
        assertEquals(0, harnessBackHits)
        compose.onAllNodesWithText(Strings.settingsAccountsGroup()).assertCountEquals(0)

        // 关闭子页后可再次打开其他子页
        compose.onNodeWithText(Strings.settingsHostRules()).performClick()
        compose.waitForIdle()
        assertEquals(HarnessPage.Rules, page)
    }

    @Test
    fun hostSettingsRestoresSavedHarnessAndHostPageState() {
        val runtime = Fixtures.readyRuntime(app)
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onShowChat = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        // 恢复 HarnessSettingsScreen + HarnessPage.Accounts 状态
        compose.onNodeWithText(Harnesses.title(Harnesses.CODEX)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsAccountsTitle()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsAccountsGroup()).assertExists()

        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsAccountsGroup()).assertExists()
        compose.onAllNodesWithText(Strings.settingsHostAccountAndCli()).assertCountEquals(0)
        compose
            .onNodeWithText(Strings.settingsHostAccountAndCli(), useUnmergedTree = true)
            .assertExists()

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsHostAccountAndCli()).assertExists()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()

        compose.scrollListTo(Strings.settingsTitleSchedules()).performClick()
        compose.waitForIdle()
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)

        restoration.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)
    }
}

class HostAndHarnessSettingsMotionTest : ComposeUiTest(motionScale = 1f) {
    private fun settleClock() {
        advanceUi(1_200L)
        advanceUi(32L)
    }

    private fun harnessRowMatcher(harness: String) =
        hasText(Harnesses.title(harness)) and
            hasClickAction() and
            !hasText(Strings.settingsHostDefaultHarness())

    private fun treeOrderIndex(root: SemanticsNode, targetId: Int): Int {
        var index = 0
        var found = -1
        fun walk(node: SemanticsNode) {
            if (found != -1) return
            if (node.id == targetId) {
                found = index
                return
            }
            index++
            node.children.forEach(::walk)
        }
        walk(root)
        return found
    }

    private fun assertAboveInDrawOrder(
        belowNode: SemanticsNode,
        aboveNode: SemanticsNode,
        message: String,
    ) {
        val root = compose.onRoot().fetchSemanticsNode()
        val belowIndex = treeOrderIndex(root, belowNode.id)
        val aboveIndex = treeOrderIndex(root, aboveNode.id)
        assertTrue(
            "应在语义树中同时定位到下层与顶层节点（below=$belowIndex, above=$aboveIndex）",
            belowIndex >= 0 && aboveIndex >= 0,
        )
        assertTrue(
            "$message（below=$belowIndex, above=$aboveIndex）",
            aboveIndex > belowIndex,
        )
    }

    @Test
    fun openingHarnessMidHostPageExitPlacesNewPageOnTopWithoutReverseIsolationAndHandlesBack() {
        val runtime = Fixtures.readyRuntime(app)
        var hostBackHits = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { hostBackHits++ },
                        onShowChat = {},
                    )
                }
            }
        }
        advanceUi(200L)

        // 第一轮：关闭 HostPage（定时任务）退场动画中段点击底层露出的 Codex，验证新页置顶且按返回关闭新页而非被旧退场页吞掉
        compose.scrollListTo(Strings.settingsTitleSchedules()).performClick()
        settleClock()
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)

        // 预先将底层列表滚回 Codex 位置，确保定时任务退场右移后 Codex 行左侧直接露出
        scrollUnmergedBaseTo(Harnesses.title(Harnesses.CODEX))
        advanceUi(32L)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(80L)
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)

        compose.onNode(harnessRowMatcher(Harnesses.CODEX)).performTouchInput {
            click(Offset(width * 0.15f, centerY))
        }
        advanceUi(32L)

        // 退场旧页仍在树中时，新开 HarnessSettingsScreen 必须位于其之上
        val exitingSchedule =
            compose
                .onNode(hasContentDescription(Strings.settingsScheduleNew()))
                .fetchSemanticsNode()
        val activeHarness =
            compose.onNodeWithText(Strings.settingsHostAccountAndCli()).fetchSemanticsNode()
        assertAboveInDrawOrder(
            belowNode = exitingSchedule,
            aboveNode = activeHarness,
            message = "退场中段新开的 HarnessSettingsScreen 应绘制在退场中的 HostPage 之上",
        )

        // 旧 HostPage 仍在退场时按返回键：必须关闭新前景页，不得被旧退场页守门吞掉，也不得穿透到外层 HostSettingsScreen
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settleClock()
        assertEquals(0, hostBackHits)
        compose.onAllNodesWithText(Strings.settingsHostAccountAndCli()).assertCountEquals(0)
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsHostHarnesses()).assertExists()

        // 第二轮：退场中段打开 Codex 后立刻进入 L4（AccountsScreen），验证新前景页及其 L4 未被旧退场页反向导航隔离
        compose.scrollListTo(Strings.settingsTitleSchedules()).performClick()
        settleClock()
        scrollUnmergedBaseTo(Harnesses.title(Harnesses.CODEX))
        advanceUi(32L)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(80L)
        compose.onNode(harnessRowMatcher(Harnesses.CODEX)).performTouchInput {
            click(Offset(width * 0.15f, centerY))
        }
        advanceUi(32L)

        compose
            .onNodeWithText(Strings.settingsAccountsTitle())
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(32L)
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)
        compose.onNodeWithText(Strings.settingsAccountsGroup()).assertExists()

        // 旧 HostPage 仍在退场期间按返回键：仅弹出 L4 AccountsScreen，保留 L3 Codex
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settleClock()
        assertEquals(0, hostBackHits)
        compose.onAllNodesWithText(Strings.settingsAccountsGroup()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsHostAccountAndCli()).assertExists()
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(0)

        // 再按返回关闭 L3 Codex
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settleClock()
        assertEquals(0, hostBackHits)
        compose.onAllNodesWithText(Strings.settingsHostAccountAndCli()).assertCountEquals(0)
    }

    @Test
    fun switchingHarnessMidExitDoesNotLeakHarnessPageOrStaleCallbacksIntoExitingHarness() {
        val runtime = Fixtures.readyRuntime(app)
        var hostBackHits = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { hostBackHits++ },
                        onShowChat = {},
                    )
                }
            }
        }
        advanceUi(200L)

        // 打开 Codex 并等待进场落定
        compose.onNode(harnessRowMatcher(Harnesses.CODEX)).performClick()
        settleClock()
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.CODEX)).assertCountEquals(1)

        // 关闭 Codex，在退场动画中段点击底层露出的 Antigravity
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(80L)
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.CODEX)).assertCountEquals(1)

        compose.onNode(harnessRowMatcher(Harnesses.AGY)).performTouchInput {
            click(Offset(width * 0.15f, centerY))
        }
        advanceUi(32L)

        // 退场中的 Codex 与新开的 Antigravity 同时在树中，且 Antigravity 位于顶层
        val exitingCodex =
            compose.onNodeWithText(Harnesses.cliName(Harnesses.CODEX)).fetchSemanticsNode()
        val activeAgy =
            compose.onNodeWithText(Harnesses.cliName(Harnesses.AGY)).fetchSemanticsNode()
        assertAboveInDrawOrder(
            belowNode = exitingCodex,
            aboveNode = activeAgy,
            message = "新开的 Antigravity 应绘制在退场中的 Codex 之上",
        )
        compose.onAllNodesWithText(Strings.settingsAccountsTitle()).assertCountEquals(2)
        compose.onAllNodes(hasContentDescription(Strings.commonBack())).assertCountEquals(3)

        // 退场中的 Codex 的 onOpen 回调被 isCurrent 守卫拦截，不得写入 harnessPage
        compose
            .onAllNodesWithText(Strings.settingsAccountsTitle())
            .onFirst()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16L)
        compose.onAllNodesWithText(Strings.settingsAccountsGroup()).assertCountEquals(0)

        // 退场中的 Codex 的 onBack 回调被 isCurrent 守卫拦截，不得误关新开的 Antigravity
        compose
            .onAllNodes(hasContentDescription(Strings.commonBack()))[1]
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16L)
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.AGY)).assertCountEquals(1)
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.CODEX)).assertCountEquals(1)

        // 在顶层 Antigravity 中打开 L4 AccountsScreen：harnessPage 绝不得泄漏进仍在退场中的 Codex
        compose
            .onAllNodesWithText(Strings.settingsAccountsTitle())
            .onLast()
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(32L)
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.CODEX)).assertCountEquals(1)
        compose.onAllNodesWithText(Strings.settingsAccountsGroup()).assertCountEquals(1)
        val accountsNode =
            compose.onNodeWithText(Strings.settingsAccountsGroup()).fetchSemanticsNode()
        val latestAgy =
            compose.onNodeWithText(Harnesses.cliName(Harnesses.AGY)).fetchSemanticsNode()
        assertAboveInDrawOrder(
            belowNode = latestAgy,
            aboveNode = accountsNode,
            message = "唯一挂载的 L4 AccountsScreen 应归属顶层 Antigravity 而非退场中的 Codex",
        )

        settleClock()
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.CODEX)).assertCountEquals(0)
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.AGY)).assertCountEquals(0)
        compose
            .onAllNodesWithText(Harnesses.cliName(Harnesses.AGY), useUnmergedTree = true)
            .assertCountEquals(1)
        compose.onAllNodesWithText(Strings.settingsAccountsGroup()).assertCountEquals(1)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settleClock()
        assertEquals(0, hostBackHits)
        compose.onAllNodesWithText(Strings.settingsAccountsGroup()).assertCountEquals(0)
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.AGY)).assertCountEquals(1)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settleClock()
        assertEquals(0, hostBackHits)
        compose.onAllNodesWithText(Harnesses.cliName(Harnesses.AGY)).assertCountEquals(0)
    }

    @Test
    fun switchingHostPageMidExitGuardsStaleCloseCallback() {
        val runtime = Fixtures.readyRuntime(app)
        var hostBackHits = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { hostBackHits++ },
                        onShowChat = {},
                    )
                }
            }
        }
        advanceUi(200L)

        // 滚到定时任务/通知触发相邻区域后打开定时任务并落定
        compose.scrollListTo(Strings.settingsTitleNotifyTriggers())
        advanceUi(32L)
        compose.onNodeWithText(Strings.settingsTitleSchedules()).performClick()
        settleClock()
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)

        // 关闭定时任务，在退场动画中段点击底层露出的通知触发
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(80L)
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)

        compose
            .onNode(hasText(Strings.settingsTitleNotifyTriggers()) and hasClickAction())
            .performTouchInput { click(Offset(width * 0.15f, centerY)) }
        advanceUi(32L)

        val exitingSchedule =
            compose
                .onNode(hasContentDescription(Strings.settingsScheduleNew()))
                .fetchSemanticsNode()
        val activeNotify =
            compose.onNode(hasContentDescription(Strings.notifyNewRule())).fetchSemanticsNode()
        assertAboveInDrawOrder(
            belowNode = exitingSchedule,
            aboveNode = activeNotify,
            message = "新开的 NotifyTriggerScreen 应绘制在退场中的 ScheduleScreen 之上",
        )
        compose.onAllNodes(hasContentDescription(Strings.commonBack())).assertCountEquals(3)

        // 退场中的 ScheduleScreen 的 close 回调被 page == entry.page 守卫拦截，不得误关新开的 NotifyTriggerScreen
        compose
            .onAllNodes(hasContentDescription(Strings.commonBack()))[1]
            .performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(16L)
        compose.onAllNodes(hasContentDescription(Strings.notifyNewRule())).assertCountEquals(1)
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(1)

        settleClock()
        compose
            .onAllNodes(hasContentDescription(Strings.settingsScheduleNew()))
            .assertCountEquals(0)
        compose.onAllNodes(hasContentDescription(Strings.notifyNewRule())).assertCountEquals(1)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settleClock()
        assertEquals(0, hostBackHits)
        compose.onAllNodes(hasContentDescription(Strings.notifyNewRule())).assertCountEquals(0)
    }
}
