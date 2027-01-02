package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.conv.AgentTreeWorktree
import com.dzshzx.zeta.core.conv.toConvSubagent
import com.dzshzx.zeta.core.conv.userPromptOf
import com.dzshzx.zeta.core.conv.worktreeBaseName
import com.dzshzx.zeta.core.delegatedWorktreeTarget
import com.dzshzx.zeta.core.hub.wire.ChatAgentTreeRootWire
import com.dzshzx.zeta.core.hub.wire.ChatAgentTreeWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SubagentPageWire
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.ui.tasks.formatAgentTreeWorktreeLabel
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class HubAgentTreeDecoderTest {
    @Test
    fun decodesDelegatedPermissionAndElicitationPromptFields() {
        val permJson =
            Json.parseToJsonElement(
                    """{
                "kind": "permission",
                "request_id": "del:1:req-1",
                "tool_name": "Bash",
                "input": {"command": "git status"},
                "notice": "需要确认",
                "delegated_task_id": "del-wt",
                "delegated_harness": "codex",
                "delegated_session": "sess-codex-1",
                "delegated_round": 2,
                "delegated_title": "修复单测",
                "delegated_access_mode": "write",
                "delegated_worktree_path": "/repo/.worktrees/del-wt",
                "delegated_worktree_branch": "task/del-wt"
            }""",
                )
                .jsonObject
        val perm = userPromptOf(permJson) as PermissionRequest
        assertTrue(perm.isDelegated)
        assertTrue(perm.isDelegatedWrite)
        assertEquals("del-wt", perm.delegatedTaskId)
        assertEquals("codex", perm.delegatedHarness)
        assertEquals("sess-codex-1", perm.delegatedSession)
        assertEquals(2, perm.delegatedRound)
        assertEquals("修复单测", perm.delegatedTitle)
        assertEquals(UserPrompt.DELEGATED_ACCESS_WRITE, perm.delegatedAccessMode)
        assertEquals("/repo/.worktrees/del-wt", perm.delegatedWorktreePath)
        assertEquals("task/del-wt", perm.delegatedWorktreeBranch)

        val elicitJson =
            Json.parseToJsonElement(
                    """{
                "kind": "elicitation",
                "request_id": "del:2:elicit-1",
                "server": "mcp-srv",
                "message": "填写参数",
                "notice": "需要填写表单",
                "delegated_task_id": "del-ro",
                "delegated_harness": "agy",
                "delegated_session": "sess-agy-2",
                "delegated_round": 1,
                "delegated_title": "分析日志",
                "delegated_access_mode": "read-only"
            }""",
                )
                .jsonObject
        val elicit = userPromptOf(elicitJson) as ElicitationRequest
        assertTrue(elicit.isDelegated)
        assertFalse(elicit.isDelegatedWrite)
        assertEquals("del-ro", elicit.delegatedTaskId)
        assertEquals("agy", elicit.delegatedHarness)
        assertEquals("sess-agy-2", elicit.delegatedSession)
        assertEquals(1, elicit.delegatedRound)
        assertEquals("分析日志", elicit.delegatedTitle)
        assertEquals(UserPrompt.DELEGATED_ACCESS_READ_ONLY, elicit.delegatedAccessMode)
        assertEquals("", elicit.delegatedWorktreePath)
        assertEquals("", elicit.delegatedWorktreeBranch)

        val plainPerm =
            userPromptOf(
                Json.parseToJsonElement(
                        """{"kind":"permission","request_id":"req-plain","tool_name":"Read","input":{},"notice":"读取"}""",
                    )
                    .jsonObject,
            )
                as PermissionRequest
        assertFalse(plainPerm.isDelegated)
        assertFalse(plainPerm.isDelegatedWrite)
        assertEquals("", plainPerm.delegatedHarness)
        assertEquals(0, plainPerm.delegatedRound)
        assertEquals("", plainPerm.delegatedTitle)
        assertEquals("", plainPerm.delegatedAccessMode)
        assertEquals("", plainPerm.delegatedWorktreePath)
        assertEquals("", plainPerm.delegatedWorktreeBranch)
    }

    @Test
    fun decodesChatAgentTreeRootWorktreeFlags() {
        val wire =
            ChatAgentTreeWire(
                mode = "tree",
                title = "执行树",
                hasNonSwarm = true,
                totalNodes = 2,
                roots =
                    listOf(
                        ChatAgentTreeRootWire(
                            id = "delegation:del-wt",
                            label = "可写改动",
                            hasWritableWorktree = true,
                            dirtyWorktrees = 1,
                        ),
                        ChatAgentTreeRootWire(
                            id = "delegation:del-ro",
                            label = "只读调研",
                        ),
                    ),
            )
        val decoded = HubAgentTreeDecoder.decodeChatAgentTree(wire)
        assertEquals(2, decoded.roots.size)
        assertTrue(decoded.roots[0].hasWritableWorktree)
        assertEquals(1, decoded.roots[0].dirtyWorktrees)
        assertFalse(decoded.roots[1].hasWritableWorktree)
        assertEquals(0, decoded.roots[1].dirtyWorktrees)

        // 从 JSON 经 ChatAgentTreeRootWire 反序列化核对 camelCase 字段名
        val rawJson = """{"id":"r1","hasWritableWorktree":true,"dirtyWorktrees":3}"""
        val decodedWire = Json.decodeFromString<ChatAgentTreeRootWire>(rawJson)
        assertTrue(decodedWire.hasWritableWorktree)
        assertEquals(3, decodedWire.dirtyWorktrees)
    }

    @Test
    fun decodesAgentTreeNodeDelegatedAndWorktreeFields() {
        val pageObj =
            ZetaHubProtocol.parseObject(
                """{"watched":true,"loaded":true,"mode":"tree","nodes":[
                    {
                        "id": "delegation:del-wt",
                        "depth": 1,
                        "delegated": true,
                        "harness": "codex",
                        "round": 3,
                        "access_mode": "write",
                        "worktree": {
                            "path": "/repo/.worktrees/del-wt",
                            "branch": "task/del-wt",
                            "base_commit": "abc1234",
                            "dirty": true,
                            "changed_files": 2,
                            "ahead_commits": 1,
                            "status": "preserved"
                        },
                        "worktreeLabel": "task/del-wt · 2 个改动文件 · 领先 1 个提交 · 已保留",
                        "displayStatusText": "已完成"
                    },
                    {
                        "id": "plain-node",
                        "depth": 1,
                        "displayStatusText": "运行中"
                    }
                ]}""",
            )
        val page = HubAgentTreeDecoder.decodeAgentTreePage(pageObj)
        assertEquals(2, page.nodes.size)

        val delegatedNode = page.nodes[0]
        assertTrue(delegatedNode.delegated)
        assertEquals("codex", delegatedNode.harness)
        assertEquals(3, delegatedNode.round)
        assertEquals("write", delegatedNode.accessMode)
        assertEquals("task/del-wt · 2 个改动文件 · 领先 1 个提交 · 已保留", delegatedNode.worktreeLabel)
        val wt = delegatedNode.worktree
        assertNotNull(wt)
        assertEquals("/repo/.worktrees/del-wt", wt!!.path)
        assertEquals("task/del-wt", wt.branch)
        assertEquals("abc1234", wt.baseCommit)
        assertTrue(wt.dirty)
        assertEquals(2, wt.changedFiles)
        assertEquals(1, wt.aheadCommits)
        assertEquals(AgentTreeWorktree.STATUS_PRESERVED, wt.status)
        assertTrue(wt.isDirtyPreserved)

        val plainNode = page.nodes[1]
        assertFalse(plainNode.delegated)
        assertEquals("", plainNode.harness)
        assertEquals(0, plainNode.round)
        assertEquals("", plainNode.accessMode)
        assertNull(plainNode.worktree)
        assertEquals("", plainNode.worktreeLabel)
    }

    @Test
    fun decodesSubagentWorktreeFieldsAndDefaults() {
        val fullSub =
            HubWireJson.decode(
                    SubagentPageWire.serializer(),
                    ZetaHubProtocol.parseObject(
                        """{
                        "state": "completed",
                        "access_mode": "write",
                        "worktree": {
                            "path": "/repo/.worktrees/del-wt",
                            "branch": "task/del-wt",
                            "base_commit": "def5678",
                            "dirty": true,
                            "changed_files": 4,
                            "ahead_commits": 2,
                            "status": "cleaned"
                        },
                        "worktreeLabel": "task/del-wt · worktree 已清理"
                    }""",
                    ),
                    "subagent",
                )
                .toConvSubagent("del-wt", emptyList())
        assertEquals("write", fullSub.accessMode)
        assertEquals("task/del-wt · worktree 已清理", fullSub.worktreeLabel)
        assertNotNull(fullSub.worktree)
        assertEquals("def5678", fullSub.worktree!!.baseCommit)
        assertFalse(fullSub.worktree!!.isDirtyPreserved)

        val emptySub =
            HubWireJson.decode(
                    SubagentPageWire.serializer(),
                    ZetaHubProtocol.parseObject("""{"state":"running"}"""),
                    "subagent",
                )
                .toConvSubagent("plain", emptyList())
        assertEquals("", emptySub.accessMode)
        assertNull(emptySub.worktree)
        assertEquals("", emptySub.worktreeLabel)
    }

    @Test
    fun formatsDelegatedWorktreeTargetAndFallbackLabels() {
        assertEquals(
            "task/del-wt · /repo/.worktrees/del-wt",
            delegatedWorktreeTarget(" task/del-wt ", " /repo/.worktrees/del-wt "),
        )
        assertEquals("task/only", delegatedWorktreeTarget("task/only", "  "))
        assertEquals("/repo/wt", delegatedWorktreeTarget("", "/repo/wt"))
        assertEquals("", delegatedWorktreeTarget(" ", ""))

        assertEquals("del-wt", worktreeBaseName("/repo/.worktrees/del-wt/"))
        assertEquals("win-wt", worktreeBaseName("""C:\repo\win-wt\"""))
        assertEquals("", worktreeBaseName("   "))

        assertEquals(
            "预格式化摘要",
            formatAgentTreeWorktreeLabel(
                AgentTreeWorktree(branch = "ignored", dirty = true),
                preformatted = "预格式化摘要",
            ),
        )
        assertEquals(
            listOf(
                    "task/del-wt",
                    CoreStrings.agentTreeWorktreeChangedFiles(3),
                    CoreStrings.agentTreeWorktreeAheadCommits(2),
                    CoreStrings.agentTreeWorktreePreserved(),
                )
                .joinToString(" · "),
            formatAgentTreeWorktreeLabel(
                AgentTreeWorktree(
                    path = "/repo/.worktrees/del-wt",
                    branch = "task/del-wt",
                    dirty = true,
                    changedFiles = 3,
                    aheadCommits = 2,
                    status = AgentTreeWorktree.STATUS_PRESERVED,
                ),
            ),
        )
        assertEquals(
            listOf("demo-dir", CoreStrings.agentTreeWorktreeDirty()).joinToString(" · "),
            formatAgentTreeWorktreeLabel(
                AgentTreeWorktree(path = "/tmp/demo-dir", dirty = true),
            ),
        )
        assertEquals(
            listOf("task/done", CoreStrings.agentTreeWorktreeCleaned()).joinToString(" · "),
            formatAgentTreeWorktreeLabel(
                AgentTreeWorktree(
                    path = "/tmp/wt",
                    branch = "task/done",
                    dirty = true,
                    changedFiles = 2,
                    status = AgentTreeWorktree.STATUS_CLEANED,
                ),
            ),
        )
        assertEquals("", formatAgentTreeWorktreeLabel(null, ""))
    }
}
