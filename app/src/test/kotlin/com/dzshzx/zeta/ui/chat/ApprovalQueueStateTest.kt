package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.PermissionOption
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.ToolLook
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ApprovalQueueStateTest {
    private fun bashRequest(id: String, command: String, title: String = command) =
        PermissionRequest(
            requestId = id,
            toolName = "Bash",
            input = buildJsonObject { put("command", command) },
            look = ToolLook("terminal", title),
        )

    @Test
    fun emptyQueueEnforcesZeroIndexAndInactiveFlags() {
        val machine = ApprovalQueueMachine()
        val transition =
            machine.resolve(
                queue = emptyList(),
                sheetExpanded = true,
                guardActive = true,
            )
        assertFalse(transition.shouldArmSwitchGuard)
        assertEquals(0, transition.state.activeIndex)
        assertFalse(transition.state.sheetExpanded)
        assertFalse(transition.state.guardActive)
        assertNull(transition.state.highRiskWarning)
        assertNull(transition.state.displayPosition)
        assertTrue(transition.state.keepsComposerMounted)
    }

    @Test(expected = IllegalArgumentException::class)
    fun invariantRejectsExpandedEmptyQueue() {
        ApprovalQueueUiState(
            queue = emptyList(),
            activeIndex = 0,
            sheetExpanded = true,
            guardActive = false,
            highRiskWarning = null,
        )
    }

    @Test(expected = IllegalArgumentException::class)
    fun invariantRejectsOutOfBoundsActiveIndex() {
        ApprovalQueueUiState(
            queue = listOf(bashRequest("r1", "ls")),
            activeIndex = 2,
            sheetExpanded = false,
            guardActive = false,
            highRiskWarning = null,
        )
    }

    @Test
    fun queueTracksPositionRiskAndArmsGuardOnlyOnRequestSwitch() {
        val machine = ApprovalQueueMachine()
        val r1 = bashRequest("r1", "ls -la")
        val r2 = bashRequest("r2", "rm -rf build/")

        val first =
            machine.resolve(queue = listOf(r1, r2), sheetExpanded = true, guardActive = false)
        assertFalse("首个待审批不应误触切项守卫", first.shouldArmSwitchGuard)
        assertEquals("1/2", first.state.displayPosition)
        assertTrue(first.state.allowActionsEnabled)
        assertNull(first.state.highRiskWarning)

        val sameAgain =
            machine.resolve(queue = listOf(r1, r2), sheetExpanded = false, guardActive = false)
        assertFalse("同一请求收起/重绘不应重新武装守卫", sameAgain.shouldArmSwitchGuard)
        assertTrue(sameAgain.state.showsPinnedBar)
        assertTrue(sameAgain.state.keepsComposerMounted)

        val switched =
            machine.resolve(queue = listOf(r2), sheetExpanded = true, guardActive = false)
        assertTrue("切换到下一个待审批请求必须武装防误点守卫", switched.shouldArmSwitchGuard)
        assertFalse("守卫激活期应禁用允许主按钮", switched.state.allowActionsEnabled)
        assertEquals("rm -rf", switched.state.highRiskWarning)
        assertNull("仅剩 1 条时不显示 1/N 角标", switched.state.displayPosition)
    }

    @Test
    fun switchGuardDelayEnforcesFloorEvenAtZeroAnimationScale() {
        assertEquals(250L, approvalSwitchGuardDelayMs(1f))
        assertEquals(150L, approvalSwitchGuardDelayMs(0f))
        assertEquals(150L, approvalSwitchGuardDelayMs(-1f))
        assertEquals(500L, approvalSwitchGuardDelayMs(2f))
    }

    @Test
    fun inlineApprovalOptionsStrictlyEnforceLeftDenyRightAllow() {
        val serverOrder =
            listOf(
                PermissionOption("allow_once", "允许", PermissionOption.KIND_ALLOW_ONCE),
                PermissionOption("reject_once", "拒绝", PermissionOption.KIND_REJECT_ONCE),
            )
        val ordered = orderInlineApprovalOptions(serverOrder)
        assertEquals(listOf("reject_once", "allow_once"), ordered.map { it.optionId })
        assertFalse(isAllowApprovalOption(ordered[0]))
        assertTrue(isAllowApprovalOption(ordered[1]))

        val alreadyOrdered =
            listOf(
                PermissionOption("reject_once", "拒绝", PermissionOption.KIND_REJECT_ONCE),
                PermissionOption("allow_always", "始终允许", PermissionOption.KIND_ALLOW_ALWAYS),
            )
        assertEquals(
            listOf("reject_once", "allow_always"),
            orderInlineApprovalOptions(alreadyOrdered).map { it.optionId },
        )
    }

    @Test
    fun detectsHighRiskCommandsAndIgnoresSafeCommands() {
        assertEquals("rm -rf", detectHighRiskCommand("rm -rf /tmp/foo"))
        assertEquals("rm -rf", detectHighRiskCommand("cd app && rm -fr build"))
        assertEquals("rm -rf", detectHighRiskCommand("rm -r -f build"))
        assertEquals("rm -rf", detectHighRiskCommand("rm -f -r build"))
        assertEquals("rm -rf", detectHighRiskCommand("rm --recursive --force /tmp/foo"))
        assertEquals("rm -rf", detectHighRiskCommand("rm --force --recursive /tmp/foo"))
        assertEquals("rm -rf", detectHighRiskCommand("rm -r --force /tmp/foo"))
        assertEquals("rm -rf", detectHighRiskCommand("rm --recursive -f /tmp/foo"))
        assertEquals("sudo", detectHighRiskCommand("sudo apt remove pkg"))
        assertEquals("git push --force", detectHighRiskCommand("git push origin main --force"))
        assertEquals("git push --force", detectHighRiskCommand("git push -f origin dev"))
        assertEquals("git reset --hard", detectHighRiskCommand("git reset --hard HEAD~1"))
        assertEquals("DROP/TRUNCATE", detectHighRiskCommand("sqlite3 db 'DROP TABLE users;'"))
        assertEquals("chmod -R", detectHighRiskCommand("chmod -R 777 /var/www"))
        assertEquals("dd if=", detectHighRiskCommand("dd if=/dev/zero of=/dev/sda"))

        assertNull(detectHighRiskCommand("ls -la"))
        assertNull(detectHighRiskCommand("git status"))
        assertNull(detectHighRiskCommand("git push origin main"))
        assertNull(detectHighRiskCommand("echo 'hello'"))
        assertNull(detectHighRiskCommand("rm -r dir && rm -f file"))
    }

    @Test
    fun deduplicatesIdenticalTitleAndDetailForP207() {
        assertNull(deduplicateToolSummary("git status", "git status"))
        assertNull(deduplicateToolSummary("  git status  ", "git status\n"))
        assertEquals("查看工作区状态", deduplicateToolSummary("查看工作区状态", "git status"))
        assertEquals("git status", deduplicateToolSummary("git status", ""))
        assertNull(deduplicateToolSummary("   ", "git status"))
    }

    @Test
    fun extractsEditDiffAndComputesWordDiffRanges() {
        val editReq =
            PermissionRequest(
                requestId = "edit-1",
                toolName = "Edit",
                input =
                    buildJsonObject {
                        put("file_path", "src/App.kt")
                        put("old_string", "val timeout = 100\nval retry = true")
                        put("new_string", "val timeout = 250\nval retry = true")
                    },
            )
        val diff = extractPromptDiff(editReq)
        assertNotNull(diff)
        assertEquals("src/App.kt", diff!!.path)
        assertEquals(1, diff.added)
        assertEquals(1, diff.removed)
        val lines = diff.hunks.single().lines
        assertEquals(DiffKind.Removed, lines[0].kind)
        assertEquals(DiffKind.Added, lines[1].kind)
        assertEquals(DiffKind.Context, lines[2].kind)
    }
}
