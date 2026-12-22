package com.dzshzx.zeta.assistant

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 数字助理窗口生命周期状态机不变量单测（纯 JVM）。 */
class AssistantWindowMachineTest {
    @Test
    fun homeDuringMicPermissionDropsShowingAndRevivesOnNewIntent() {
        val machine = AssistantWindowMachine()
        assertEquals(AssistantWindowPhase.Foreground, machine.phase)
        assertTrue(machine.isShowing)

        machine.onAskingMic(true)
        assertEquals(AssistantWindowPhase.AskingMicPermission, machine.phase)
        assertTrue(machine.isShowing)

        // 权限弹窗期间按 Home 进入 onStop：不立刻销毁以兼容不透明权限页，但立刻放下 showing 避免拦截后续唤起
        val stopped = machine.onStop(isChangingConfigurations = false, isFinishing = false)
        assertFalse(stopped.closeWindow)
        assertTrue(stopped.releaseSession)
        assertEquals(AssistantWindowPhase.StoppedWhileAskingMic, machine.phase)
        assertFalse("后台滞留态绝不能继续宣称 showing=true", machine.isShowing)

        // 再次经 ACTION_ASSIST / 语音交互唤起时清理僵尸态并替换新会话
        val revived = machine.onNewIntent()
        assertTrue(revived.replaceChat)
        assertFalse(revived.cancelDismiss)
        assertEquals(AssistantWindowPhase.Foreground, machine.phase)
        assertTrue(machine.isShowing)

        // 恢复前台后再次切 Home 应正常关闭
        val closed = machine.onStop(isChangingConfigurations = false, isFinishing = false)
        assertTrue(closed.closeWindow)
        assertEquals(AssistantWindowPhase.Closed, machine.phase)
        assertFalse(machine.isShowing)
    }

    @Test
    fun askingMicFalseWhileStoppedDoesNotReviveShowingOrBreakNewIntentReplace() {
        val machine = AssistantWindowMachine()
        machine.onAskingMic(true)
        machine.onStop(isChangingConfigurations = false, isFinishing = false)
        assertEquals(AssistantWindowPhase.StoppedWhileAskingMic, machine.phase)
        assertFalse(machine.isShowing)

        // singleTask 再唤起清掉 GrantPermissionsActivity 先回调 onAskingMic(false)，或后台取消权限框
        machine.onAskingMic(false)
        assertEquals(
            "后台滞留态收到 onAskingMic(false) 不得提前洗成 Foreground",
            AssistantWindowPhase.StoppedWhileAskingMic,
            machine.phase,
        )
        assertFalse("后台滞留态收到 onAskingMic(false) 后 showing 必须保持 false", machine.isShowing)

        // 紧随其后的 onNewIntent 必须仍判定为从后台滞留复活并替换会话
        val revived = machine.onNewIntent()
        assertTrue("必须返回 replaceChat=true 以接纳新的 EXTRA_CAPTURE 与 query", revived.replaceChat)
        assertFalse(revived.cancelDismiss)
        assertEquals(AssistantWindowPhase.Foreground, machine.phase)
        assertTrue(machine.isShowing)

        // 若未触发 onNewIntent 而是直接恢复到前台（如不透明权限页返回），onResume 负责转回 Foreground
        val resumeMachine = AssistantWindowMachine()
        resumeMachine.onAskingMic(true)
        resumeMachine.onStop(isChangingConfigurations = false, isFinishing = false)
        resumeMachine.onAskingMic(false)
        assertFalse(resumeMachine.isShowing)
        resumeMachine.onResume()
        assertEquals(AssistantWindowPhase.Foreground, resumeMachine.phase)
        assertTrue(resumeMachine.isShowing)
    }

    @Test
    fun resumeClearsResidualAskingMicState() {
        val machine = AssistantWindowMachine()
        machine.onAskingMic(true)
        machine.onResume()
        assertEquals(AssistantWindowPhase.Foreground, machine.phase)
        assertTrue(machine.isShowing)

        val closed = machine.onStop(isChangingConfigurations = false, isFinishing = false)
        assertTrue("onResume 清除僵尸 askingMic 后，onStop 应正常关闭窗口", closed.closeWindow)
        assertEquals(AssistantWindowPhase.Closed, machine.phase)
    }

    @Test
    fun zeroAnimationScaleDismissesImmediatelyWithNoDeadWindow() {
        val machine = AssistantWindowMachine()
        val decision = machine.beginDismiss(animationScale = 0f)
        assertFalse(decision.ignored)
        assertTrue("0x 缩放必须立即关闭，不留 200ms 不可见死窗", decision.closeImmediately)
        assertEquals(0L, decision.fallbackDelayMs)
        assertEquals(AssistantWindowPhase.Closed, machine.phase)
        assertFalse(machine.isShowing)

        val second = machine.beginDismiss(animationScale = 0f)
        assertTrue(second.ignored)
    }

    @Test
    fun scaledDismissDropsShowingImmediatelyAndScalesFallbackTimeout() {
        val machine = AssistantWindowMachine()
        val decision = machine.beginDismiss(animationScale = 5f)
        assertFalse(decision.ignored)
        assertFalse(decision.closeImmediately)
        assertEquals(
            (AssistantWindowMachine.EXIT_ANIMATION_MS +
                AssistantWindowMachine.EXIT_FALLBACK_GRACE_MS) * 5L,
            decision.fallbackDelayMs,
        )
        assertEquals(AssistantWindowPhase.Dismissing, machine.phase)
        assertFalse("退场期间立即放下 showing，不阻断再唤起", machine.isShowing)

        assertTrue(machine.onExitSettled())
        assertEquals(AssistantWindowPhase.Closed, machine.phase)
        assertFalse(machine.onExitSettled())
    }

    @Test
    fun newIntentDuringDismissRevivesAndCancelsPendingExit() {
        val machine = AssistantWindowMachine()
        machine.beginDismiss(animationScale = 1f)
        assertTrue(machine.isDismissing)

        val revived = machine.onNewIntent()
        assertTrue(revived.replaceChat)
        assertTrue(revived.cancelDismiss)
        assertEquals(AssistantWindowPhase.Foreground, machine.phase)
        assertTrue(machine.isShowing)
    }
}
