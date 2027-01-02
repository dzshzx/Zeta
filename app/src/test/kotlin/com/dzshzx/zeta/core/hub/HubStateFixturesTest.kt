package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ActionConfirm
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ConfigOption
import com.dzshzx.zeta.core.conv.ConfigOptionChoice
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.harness.HarnessDefaults
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.StateWire
import java.io.File
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class HubStateFixturesTest {
    private val dir = File("../hub/mobile/testdata")

    private fun fixture(name: String): JsonObject =
        File(dir, name)
            .also { assertTrue("${it.absolutePath} 不在", it.isFile) }
            .readText()
            .let(ZetaHubProtocol::parseObject)

    private fun delta(name: String): HubDelta = ZetaHubProtocol.decodeDelta(fixture(name))

    @Test
    fun fullStateSessionsAndSide() {
        val raw = fixture("state_full.json")
        val patch = HubSessionDecoder.decodeSnapshot(raw)
        assertEquals(2, patch.sessions!!.size)

        val s1 = patch.sessions!![0]
        assertEquals("s1", s1.id)
        assertEquals("dev-1", s1.backend)
        assertEquals("修 Bug", s1.title)
        assertEquals("没有 cwd 时用 place", "proj", s1.cwd)
        assertEquals(1_700_000_000_000L, s1.updated)
        assertEquals(Harnesses.AGY, s1.harness)
        assertTrue(s1.pinned)
        assertTrue("没结束的会话算在跑", s1.live)
        assertFalse(s1.external)
        assertFalse(s1.archived)
        assertEquals(setOf(s1.pinKey), patch.pinnedKeys)
        assertEquals(
            mapOf("dev-1" to mapOf("s1" to SessionActivity(SessionStatus.Activity.Answering, 1))),
            patch.sessionActivities,
        )

        val s2 = patch.sessions!![1]
        assertEquals("s2", s2.id)
        assertEquals("dev-2", s2.backend)
        assertEquals("file", "/home/me/.gemini/antigravity/conversations/s2.pb", s2.file)
        assertEquals("cwd 优先于 place", "/home/me/notes", s2.cwd)
        assertEquals("preview", "[图片]", s2.preview)
        assertEquals("preview_code", "previewImage", s2.previewCode)
        assertEquals("session_link", NOTES_LINK, s2.sessionLink)

        assertEquals(emptyMap<String, String>(), patch.snippets)
        assertTrue(patch.problemUpdated)
        assertNull(patch.problem)
        assertTrue(patch.sideUpdated)
        assertEquals(false, patch.searching)
        assertEquals(SessionSearchProgress.Idle, patch.searchProgress)
        assertEquals(
            "side.background",
            mapOf("dev-2" to mapOf("s3" to SessionActivity(SessionStatus.Activity.Background, 2))),
            patch.backgroundActivities,
        )
        assertEquals(
            "side.drafts_forgotten",
            listOf("s-old"),
            HubWireJson.decode(StateWire.serializer(), raw, "state")
                .side
                ?.draftsForgotten
                .orEmpty(),
        )
        assertNull(patch.failedMessage)
    }

    @Test
    fun fullStateDevices() {
        val patch = HubDevicesDecoder.decodeSnapshot(fixture("state_full.json"))
        assertEquals(
            listOf(
                RemoteHost(
                    id = "dev-1",
                    customName = "工作站",
                    target = "me@box",
                    home = "/home/me",
                    defaultCwd = "/home/me/work",
                    hostKey = "AAAAC3NzaC1lZDI1NTE5AAAA",
                    hostname = "box-host",
                    connected = true,
                    key = "zeta",
                ),
                RemoteHost(
                    id = "dev-2",
                    customName = null,
                    target = "me@pc",
                    home = "/home/me",
                    defaultCwd = "/home/me",
                    hostKey = null,
                    hostname = "pc-host",
                    connected = true,
                    key = null,
                ),
            ),
            patch.remoteHosts,
        )
        assertEquals(
            mapOf("dev-1" to Harnesses.AGY, "dev-2" to Harnesses.AGY),
            patch.defaultHarnesses,
        )
        assertNull(
            "settings_ready=false 时不写入 coreSettingsByBackend",
            patch.coreSettingsByBackend["dev-1"],
        )
        val dev2Settings = checkNotNull(patch.coreSettingsByBackend["dev-2"])
        assertTrue(dev2Settings.autoTitle)
        assertTrue(dev2Settings.nextSuggestion)
        assertEquals(15, dev2Settings.idleMinutes)
        assertTrue(dev2Settings.thinkingTranslateEnabled)
        assertEquals("https://api.example.com/v1", dev2Settings.thinkingTranslateBaseUrl)
        assertEquals("gpt-4o-mini", dev2Settings.thinkingTranslateModel)
        assertEquals("none", dev2Settings.thinkingTranslateReasoningEffort)
        assertTrue(dev2Settings.thinkingTranslateHasKey)
        assertEquals(2L, dev2Settings.thinkingTranslateKeyRev)
        assertTrue(dev2Settings.thinkingTranslateReady)
        assertTrue(dev2Settings.fastguiEnabled)
        assertEquals("ep-primary", dev2Settings.fastguiActiveId)
        assertEquals(60, dev2Settings.fastguiMaxTurns)
        assertTrue(dev2Settings.fastguiReady)
        assertEquals(
            listOf(
                HubFastGuiEndpoint(
                    id = "ep-primary",
                    name = "主力视觉",
                    baseUrl = "https://vision.example.com/v1",
                    model = "vision-pro",
                    reasoningEffort = "low",
                    hasKey = true,
                    keyRev = 2L,
                    allowFailover = false,
                ),
                HubFastGuiEndpoint(
                    id = "ep-backup",
                    name = "本地备用",
                    baseUrl = "http://127.0.0.1:8000/v1",
                    model = "local-vision",
                    allowFailover = true,
                ),
            ),
            dev2Settings.fastguiEndpoints,
        )
        assertEquals("dev-1", patch.backend)
        assertEquals("dev-1", patch.listed)
    }

    @Test
    fun fullStateChat() {
        val patch = HubChatDecoder.decodeSnapshot(fixture("state_full.json"))
        assertTrue(patch.full)
        assertTrue(patch.hasForegroundConvId)
        assertEquals("c-7", patch.foregroundConvId)
        assertEquals(3, patch.conversations.size)

        val basic = checkNotNull(patch.conversation("c-1"))
        assertEquals("c-1", basic.convId)
        assertEquals("dev-1", basic.backend)
        assertTrue(basic.connected)
        assertFalse(basic.opening)
        assertNull(basic.problem)
        assertEquals(emptyList<Any>(), basic.itemChanges)
        val basicState = basic.state
        assertEquals("s1", basicState.session)
        assertEquals("修 Bug", basicState.title)
        assertEquals("/home/me/proj", basicState.cwd)
        assertEquals(Harnesses.AGY, basicState.harness)
        assertTrue(basicState.busy)
        assertTrue(basicState.process)
        assertTrue(basicState.canEnd)
        assertEquals("gemini-4-neon", basicState.reportedModel)
        assertNull("继承模型不写成显式选择", basicState.model)
        assertEquals("high", basicState.effort)
        assertEquals("high", basicState.appliedEffort)
        assertFalse(basicState.canSwitchHarness)
        assertFalse(basicState.canEditLaunch)
        assertEquals(listOf("low", "medium", "high"), basicState.effortLevels)
        assertEquals(fullUsageView, basicState.usage)
        assertEquals(ConvMode(shown = "default"), basicState.mode)
        assertEquals("默认", basicState.modeLabel)
        assertEquals(listOf("default" to "默认"), basicState.modes)
        assertNull(basicState.allowAll)
        val menu = basicState.composerModel
        assertTrue(menu.available && menu.canOpen)
        assertEquals("gemini-4-neon", menu.chosen)
        assertEquals("Gemini 4 Neon", menu.chosenName)
        assertEquals(listOf(ComposerModelChoice("gemini-4-neon", "Gemini 4 Neon")), menu.latest)
        assertEquals(emptyList<ComposerModelChoice>(), menu.older)
        assertEquals(listOf(ConvMessage(uuid = "q1", text = "接着检查测试")), basicState.queued)

        val chat = assertNotNullForegroundChat(patch)
        assertEquals("conv_id", "c-7", chat.convId)
        val state = chat.state
        assertTrue("can_end", state.canEnd)
        assertFalse("can_switch_harness", state.canSwitchHarness)
        assertTrue("composer.can_edit_launch", state.canEditLaunch)
        assertEquals("composer.applied_effort", "medium", state.appliedEffort)
        assertEquals("key", "k-7", state.key)
        assertTrue("loading_history", state.loadingHistory)
        assertEquals("chosen_model 优先于输入栏菜单", "gemini-3-pro", state.model)
        assertEquals(
            "conv_mode",
            ConvMode(user = "plan", process = "default", shown = "plan", native = "plan"),
            state.mode,
        )
        assertEquals("stop_reason", "end_turn", state.stopReason)
        assertEquals("next_suggestion", "继续补全单测", state.nextSuggestion)
        assertEquals(
            "config_options",
            listOf(
                ConfigOption(
                    id = "mode",
                    category = "mode",
                    name = "Mode",
                    currentValue = "plan",
                    options = listOf(ConfigOptionChoice(value = "plan", name = "Plan")),
                ),
            ),
            state.configOptions,
        )
        assertEquals("commands", listOf(SlashCommand("review", "审查改动", "[文件]")), state.commands)
        assertEquals("composer.usage", androidUsageView, state.usage)
        assertEquals("last_activity", 1_700_000_003_000L, state.lastActivity)
        assertEquals(
            "raw_queued 优先于输入栏的 queued",
            listOf(
                ConvMessage(
                    uuid = "q2",
                    text = "再跑一遍",
                    images = listOf(ConvImage("image/png", "cG5n", "/home/me/a.png")),
                    files = listOf("/home/me/a.png"),
                ),
            ),
            state.queued,
        )
        assertEquals("recalled", ConvMessage(uuid = "r1", text = "撤回的那条"), state.recalled)
        assertEquals("session_link", NOTES_LINK, state.sessionLink)
        assertEquals("composer.agent", "reviewer", state.agent)
        assertEquals("composer.extra_dirs", listOf("/home/me/lib"), state.extraDirs)
        assertTrue("composer.sandbox", state.sandbox)
        assertEquals("composer.allow_all", AllowAll(on = true, locked = true), state.allowAll)
        assertEquals(
            "composer.model.orchestrators",
            listOf(ComposerModelChoice("gemini-3-pro", "Gemini 3 Pro")),
            state.composerModel.orchestrators,
        )

        val background = checkNotNull(patch.conversation("c-8"))
        assertEquals("conversations[].conv_id", "c-8", background.convId)
        assertFalse("background without process/blocked has can_end=false", background.state.canEnd)
    }

    @Test
    fun emptyDeltaChangesNothing() {
        val delta = delta("state_delta_empty.json")
        assertEquals(3L, delta.seq)
        assertEquals(3L, delta.wire?.baseSeq)
        assertFalse(delta.full)
        val sessions = HubSessionDecoder.decodeDelta(delta)
        assertNull(sessions.sessions)
        assertFalse(sessions.problemUpdated)
        assertFalse(sessions.sideUpdated)
        assertNull(HubDevicesDecoder.decodeDelta(delta))
        val chat = HubChatDecoder.decodeDelta(delta)
        assertFalse(chat.hasForegroundConvId)
        assertTrue(chat.conversations.isEmpty())
        assertTrue(chat.removedConvIds.isEmpty())
    }

    @Test
    fun deltaPatchReplacesSessionsAndUpdatesConversations() {
        val delta = delta("state_delta_patch.json")
        assertEquals(8L, delta.seq)
        assertEquals(7L, delta.wire?.baseSeq)
        assertEquals("eyJzIjo4fQ", delta.cursor)
        assertEquals(listOf("c-9"), delta.wire?.removedConvIds)
        val patch = HubSessionDecoder.decodeDelta(delta)
        assertFalse(patch.full)
        val session = patch.sessions!!.single()
        assertEquals("s1", session.id)
        assertEquals("新标题", session.title)
        assertEquals(1_700_000_001_000L, session.updated)
        assertFalse(session.pinned)
        assertEquals(emptySet<String>(), patch.pinnedKeys)
        assertEquals("活动清成空串时没有状态", emptyMap<String, Any>(), patch.sessionActivities)
        assertFalse(patch.sideUpdated)
        assertNull("没带 devices/backend/listed 时设备补丁为空", HubDevicesDecoder.decodeDelta(delta))
        val chat = HubChatDecoder.decodeDelta(delta)
        assertFalse("没带 foreground_conv_id 时前台编号不变", chat.hasForegroundConvId)
        val background = chat.conversations.single()
        assertEquals("增量里的 conversations[].conv_id", "c-8", background.convId)
        assertFalse(background.state.busy)
        assertEquals(listOf("c-9"), chat.removedConvIds)
    }

    @Test
    fun fullDeltaIsAWholeEmptyState() {
        val delta = delta("state_delta_full.json")
        assertTrue(delta.full)
        assertEquals(5L, delta.seq)
        assertNotNull(delta.wire?.state)
        val sessions = HubSessionDecoder.decodeDelta(delta)
        assertTrue(sessions.full)
        assertEquals(emptyList<Any>(), sessions.sessions)
        val devices = HubDevicesDecoder.decodeDelta(delta)!!
        assertTrue(devices.full)
        assertEquals(emptyList<RemoteHost>(), devices.remoteHosts)
        assertEquals("backend 是空串时没有选中的设备", "", devices.backend)
        val chat = HubChatDecoder.decodeDelta(delta)
        assertTrue(chat.full)
        assertTrue("整份里 foreground_conv_id 为空串是没有前台聊天页", chat.hasForegroundConvId)
        assertEquals("", chat.foregroundConvId)
        assertNull(chat.foregroundChat())
        assertTrue(chat.conversations.isEmpty())
    }

    @Test
    fun composerTurnWireDecodesCacheDrop() {
        val raw =
            kotlinx.serialization.json.Json.parseToJsonElement(
                """
                {
                  "conversations": [
                    {
                      "conv_id": "c-drop",
                      "composer": {
                        "usage": {
                          "turn_count": 2,
                          "turns": [
                            {
                              "n": 2,
                              "turn_id": "t2",
                              "detail": "输入 82K · 输出 300",
                              "cache_drop": "缓存掉底 · 空闲 6 分 00 秒，超过服务端保活期"
                            }
                          ]
                        }
                      }
                    }
                  ]
                }
                """
                    .trimIndent(),
            ) as kotlinx.serialization.json.JsonObject
        val patch = HubChatDecoder.decodeSnapshot(raw)
        val turn = patch.conversation("c-drop")!!.state.usage.turns.single()
        assertEquals("缓存掉底 · 空闲 6 分 00 秒，超过服务端保活期", turn.cacheDrop)
    }

    @Test
    fun harnessConfigFixtures() {
        val defaults = HubConfigDecoder.decodeDeviceDefaults(fixture("harnesscfg_defaults.json"))
        assertEquals(7L, defaults.rev)
        assertEquals(
            HarnessDefaults(
                model = "gemini-4-neon",
                permissionMode = "default",
                efforts = emptyMap(),
                effort = "medium",
                compactWindow = 200_000L,
                toolPermission = "proceed-in-sandbox",
                autoCompactTokenLimit = 250_000L,
                autoCompactTokenLimitScope = "total",
                permissionFields = mapOf("sandbox_mode" to "read-only"),
                speed = "priority",
            ),
            defaults.defaults,
        )
        assertEquals(true, defaults.local?.autoTitle)
        assertEquals("/work", defaults.local?.cwd)
        assertEquals("high", defaults.effort.inlineValue)
        assertEquals(listOf("low", "medium", "high"), defaults.effort.inlineLevels)
        assertTrue(defaults.effort.inlineClearable)

        val models = HubConfigDecoder.decodeModelsReply(fixture("harnesscfg_models.json"))
        assertEquals(8L, models.rev)
        assertEquals(HubModelChoices.SOURCE_HARNESS, models.choices.source)
        assertEquals(
            listOf("gemini-3-pro", "gemini-pro-orchestrator-neon"),
            models.choices.models.map { it.value },
        )
        assertEquals(listOf("gemini-3-pro"), models.choices.orchestratorModels.map { it.value })
        assertEquals(listOf("default" to "标准", "priority" to "Fast"), models.choices.speeds)
        assertEquals(listOf("low", "high"), models.effort?.inlineLevels)
    }

    @Test
    fun actionConfirmReplyFixture() {
        val confirm = HubChatDecoder.decodeActionConfirm(fixture("action_confirm_reply.json"))
        assertEquals(
            ActionConfirm(
                title = "结束这个对话？",
                summary = "该对话仍在进行（正在回答、等待确认或有后台任务），结束将一并停止。对话记录会保留，之后可从历史对话中继续。",
                button = "结束",
            ),
            confirm,
        )
        assertNull(HubChatDecoder.decodeActionConfirm(fixture("ok_reply.json")))
    }

    @Test
    fun richTypedChatWirePayloadDecodesEndToEnd() {
        val raw =
            ZetaHubProtocol.parseObject(
                """
                {
                  "seq": 20,
                  "foreground_conv_id": "c-rich",
                  "conversations": [
                    {
                      "conv_id": "c-rich",
                      "backend": "dev-1",
                      "session": "s-rich",
                      "harness": "agy",
                      "connected": true,
                      "occupant": {
                        "status": "busy",
                        "hands_over": true,
                        "shared": true,
                        "shared_note_code": "sharedNote",
                        "app": "Antigravity"
                      },
                      "handoff": {
                        "title": "别处运行",
                        "summary": "桌面端已打开",
                        "button": "接管",
                        "enabled": true,
                        "place": "pc"
                      },
                      "tasks": [
                        {
                          "id": "tk-1",
                          "kind": "agent",
                          "description": "跑回归",
                          "state": "running",
                          "running": true,
                          "readable": true
                        }
                      ],
                      "artifacts": [
                        {
                          "name": "plan.md",
                          "path": "/work/plan.md",
                          "kind": "markdown",
                          "summary": "实施计划",
                          "userFacing": true
                        }
                      ],
                      "swarm": {
                        "title": "清理小队",
                        "members": [{"conversationId": "c-m1"}],
                        "workingCount": 1
                      },
                      "agent_tree": {
                        "mode": "tree",
                        "title": "执行树",
                        "totalNodes": 1,
                        "fallback": {
                          "watched": true,
                          "loaded": true,
                          "rev": 2,
                          "title": "执行树",
                          "nodes": [{"id": "n1", "label": "主控", "status": "running", "ongoing": true}]
                        }
                      },
                      "prompts": [
                        {
                          "kind": "permission",
                          "request_id": "req-1",
                          "tool_name": "Bash",
                          "input": {"command": "git status"},
                          "title": "查看状态",
                          "has_detail": true
                        }
                      ],
                      "items": [
                        {
                          "full": true,
                          "items": [
                            {"kind": "user", "id": "u1", "text": "检查代码"}
                          ]
                        },
                        {
                          "step_patch": {
                            "id": "w1",
                            "append": [
                              {"kind": "tool", "id": "t1", "name": "Read", "status": "success", "detail_ver": "v1"}
                            ]
                          }
                        }
                      ]
                    }
                  ]
                }
                """
                    .trimIndent(),
            )
        val patch = HubChatDecoder.decodeSnapshot(raw)
        val chat = assertNotNullForegroundChat(patch)
        assertEquals("busy", chat.state.occupant?.status)
        assertTrue(chat.state.occupant?.handsOver == true)
        assertEquals("Antigravity", chat.state.occupant?.app)
        assertEquals("别处运行", chat.state.handoff?.title)
        assertEquals("tk-1", chat.state.tasks.single().id)
        assertEquals("plan.md", chat.state.artifacts.single().name)
        assertEquals("清理小队", chat.state.swarm?.title)
        assertEquals("n1", chat.state.agentTree?.fallback?.nodes?.single()?.id)
        val perm = chat.state.prompts.single() as PermissionRequest
        assertEquals("req-1", perm.requestId)
        assertEquals("查看状态", perm.look.title)
        assertEquals(2, chat.itemChanges.size)
        val full = chat.itemChanges[0]
        assertTrue(full.full)
        assertEquals("检查代码", (full.items.single() as UserItem).text)
        val patchChange = chat.itemChanges[1]
        val appended = patchChange.stepPatch!!.append.single() as ToolStep
        assertEquals("v1", appended.look.detailVer)
    }

    private fun assertNotNullForegroundChat(patch: HubChatPatch): HubChatState {
        assertTrue(patch.hasForegroundConvId)
        return patch.foregroundChat() ?: throw AssertionError("样例的前台对话没解出来")
    }

    private companion object {
        const val NOTES_LINK =
            "Antigravity conversation s2 | cwd: /home/me/notes | host: pc-host | title: 整理笔记"

        val fullUsageView =
            UsageView(
                fraction = null,
                level = ContextLevel.Normal,
                context = "",
                contextKnown = false,
                contextEstimated = false,
                compactions = 0,
                model = "",
                appliedEffort = "high",
                showTotals = true,
                showCacheRead = true,
                showCacheWrite = true,
                cacheHitRate = "80.0%",
                input = "10",
                cacheRead = "80",
                cacheWrite = "10",
                output = "20",
                cost = "$0.0100",
                costPartial = false,
                earlier = false,
                turnCount = 1,
                turns =
                    listOf(
                        UsageTurnView(
                            n = 1,
                            duration = "3 秒",
                            cost = "$0.0100",
                            detail = "输入 10 · 缓存读 80（80.0%） · 缓存写 10 · 输出 20",
                        ),
                    ),
            )

        val androidUsageView =
            UsageView(
                fraction = 0.25f,
                level = ContextLevel.Warning,
                context = "50K / 200K · 25.0%",
                contextKnown = true,
                contextEstimated = true,
                compactions = 1,
                model = "Gemini 3 Pro",
                appliedEffort = "medium",
                showTotals = true,
                showCacheRead = true,
                showCacheWrite = true,
                cacheHitRate = "37.5%",
                input = "10",
                cacheRead = "30",
                cacheWrite = "40",
                output = "20",
                thoughtTokens = "500",
                totalThoughtTokens = 500L,
                cost = "≈$0.5000",
                costPartial = true,
                earlier = false,
                turnCount = 1,
                turns =
                    listOf(
                        UsageTurnView(
                            n = 1,
                            duration = "1 秒",
                            cost = "≈$0.5000",
                            detail = "输入 10 · 缓存读 30（37.5%） · 缓存写 40 · 输出 20",
                            thoughtTokens = 500L,
                        ),
                    ),
            )
    }
}
