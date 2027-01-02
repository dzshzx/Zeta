package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.SessionImage
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.ComposerPermission
import com.dzshzx.zeta.core.conv.ComposerSpeed
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.conv.SwarmKind
import com.dzshzx.zeta.core.conv.WorkflowMark
import com.dzshzx.zeta.core.conv.artifactContentOf
import com.dzshzx.zeta.core.conv.toArtifactInfo
import com.dzshzx.zeta.core.conv.toConvSubagent
import com.dzshzx.zeta.core.hub.wire.ArtifactInfoWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SubagentPageWire
import com.dzshzx.zeta.phone.MemorySharedPreferences
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class HubChatDecoderTest {
    private fun newConversation(): Conversation =
        Conversation(
            ConversationStore(DeviceSettingsStore(Settings(MemorySharedPreferences(), Any()))),
            "/workspace/zeta",
            null,
            "",
        )

    private fun delta(chat: String): HubDelta {
        val raw =
            ZetaHubProtocol.parseObject(
                """{"seq":5,"base_seq":4,"full":false,"foreground_conv_id":"r1/w1","conversations":[$chat]}""",
            )
        return ZetaHubProtocol.decodeDelta(raw)
    }

    private fun answer(id: String, text: String) = """{"kind":"answer","id":"$id","text":"$text"}"""

    private fun chat(vararg changes: String) =
        HubChatDecoder.decodeDelta(
                delta(
                    """{"conv_id":"r1/w1","backend":"r1","key":"c1","items":[${changes.joinToString(",")}]}""",
                ),
            )
            .conversations
            .single()

    @Test
    fun optionalFieldsMissingDecodeToDefaults() {
        val patch = HubChatDecoder.decodeDelta(delta("""{"conv_id":"r1/w1","backend":"r1"}"""))
        val chat = patch.conversations.single()
        assertTrue(patch.hasForegroundConvId)
        assertEquals("r1/w1", patch.foregroundConvId)
        assertEquals("r1/w1", chat.convId)
        assertTrue(chat.itemChanges.isEmpty())
        assertNull(chat.state.model)
        assertTrue(chat.state.prompts.isEmpty())
        assertEquals("", chat.state.sessionLink)
    }

    @Test
    fun sessionLink() {
        val link = "Codex session s1 | cwd: /w"
        val chat =
            HubChatDecoder.decodeDelta(delta("""{"conv_id":"r1/w1","session_link":"$link"}"""))
                .conversations
                .single()
        assertEquals(link, chat.state.sessionLink)
    }

    @Test
    fun composerPermissions() {
        val codex =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{"mode":"sandbox_mode=read-only","permissions":[""" +
                            """{"key":"sandbox_mode","name":"沙箱","value":"read-only","label":"只读",""" +
                            """"choices":[{"value":"read-only","name":"只读"},{"value":"danger-full-access","name":"完全访问"}]}]}}""",
                    ),
                )
                .conversations
                .single()
                .state
        assertEquals(
            listOf(
                ComposerPermission(
                    key = "sandbox_mode",
                    name = "沙箱",
                    value = "read-only",
                    label = "只读",
                    choices = listOf("read-only" to "只读", "danger-full-access" to "完全访问"),
                ),
            ),
            codex.permissions,
        )
    }

    @Test
    fun composerModesAndAllowAll() {
        val agy =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{"mode":"plan","mode_label":"计划模式",""" +
                            """"modes":[{"value":"default","name":"逐项确认"},{"value":"plan","name":"计划模式"}],""" +
                            """"allow_all":{"on":true,"locked":true}}}""",
                    ),
                )
                .conversations
                .single()
                .state
        assertEquals(listOf("default" to "逐项确认", "plan" to "计划模式"), agy.modes)
        assertEquals(AllowAll(on = true, locked = true), agy.allowAll)
        assertEquals("plan", agy.mode.shown)
        assertEquals("计划模式", agy.modeLabel)

        val agyUnset =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{"mode":"","mode_label":"默认模式","modes":[]}}""",
                    ),
                )
                .conversations
                .single()
                .state
        assertEquals("", agyUnset.mode.shown)
        assertEquals("默认模式", agyUnset.modeLabel)

        val plain =
            HubChatDecoder.decodeDelta(
                    delta("""{"conv_id":"r1/w1","composer":{"mode":"default","modes":[]}}"""),
                )
                .conversations
                .single()
                .state
        assertNull(plain.allowAll)
        assertTrue(plain.modes.isEmpty())
        assertEquals("", plain.modeLabel)

        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(
                delta("""{"conv_id":"r1/w1","composer":{"allow_all":true}}"""),
            )
        }
    }

    @Test
    fun composerModelEffortLevelsAndUsageLabel() {
        val state =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{""" +
                            """"model":{"available":true,"can_open":true,"chosen":"opus","chosen_name":"Opus 5.5",""" +
                            """"icon_key":"agy.helium","icon_symbol":"He",""" +
                            """"orchestrators":[{"value":"orch-a","name":"Neon"}],""" +
                            """"latest":[{"value":"opus","name":"Opus 5.5"}],""" +
                            """"older":[{"value":"claude-opus-4-6","name":"Opus 4.6"}]},""" +
                            """"applied_effort":"high","can_edit_launch":true,""" +
                            """"effort_levels":["low","medium","high"],""" +
                            """"speed":{"active":"priority","choices":[{"value":"default","name":"标准"},{"value":"priority","name":"Fast"}]},""" +
                            """"usage":{"model":"Opus 5.5","context":"50K / 200K · 25.0%","context_known":true,"fraction":0.25,"ttft":"1.2 秒","speed":"42 tok/s"}}}""",
                    ),
                )
                .conversations
                .single()
                .state
        assertEquals(
            ComposerModelMenu(
                available = true,
                canOpen = true,
                chosen = "opus",
                chosenName = "Opus 5.5",
                iconKey = "agy.helium",
                iconSymbol = "He",
                orchestrators = listOf(ComposerModelChoice("orch-a", "Neon")),
                latest = listOf(ComposerModelChoice("opus", "Opus 5.5")),
                older = listOf(ComposerModelChoice("claude-opus-4-6", "Opus 4.6")),
            ),
            state.composerModel,
        )
        assertNull(state.model)
        assertEquals("high", state.appliedEffort)
        assertTrue(state.canEditLaunch)
        assertEquals(listOf("low", "medium", "high"), state.effortLevels)
        assertEquals(
            ComposerSpeed(
                "priority",
                listOf("default" to "标准", "priority" to "Fast"),
            ),
            state.speed,
        )
        assertEquals("Fast", state.speed.fasterLabel)
        assertNull(state.speed.copy(active = "default").fasterLabel)
        assertEquals("Opus 5.5", state.usage.model)
        assertEquals("50K / 200K · 25.0%", state.usage.context)
        assertTrue(state.usage.contextKnown)
        assertEquals("1.2 秒", state.usage.ttft)
        assertEquals("42 tok/s", state.usage.speed)

        val closed =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{"model":{"available":true,"can_open":false,""" +
                            """"latest":[{"value":"opus","name":"Opus 5.5"}]}}}""",
                    ),
                )
                .conversations
                .single()
                .state
        assertFalse(closed.composerModel.canOpen)
        val missing =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{"model":{"available":true}}}""",
                    ),
                )
                .conversations
                .single()
                .state
        assertFalse(missing.composerModel.canOpen)

        val locked =
            HubChatDecoder.decodeDelta(
                    delta("""{"conv_id":"r1/w1","composer":{"effort_levels":[]}}"""),
                )
                .conversations
                .single()
                .state
        assertEquals(emptyList<String>(), locked.effortLevels)
        assertEquals(UsageView(), locked.usage)
        assertNull(locked.appliedEffort)

        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(
                delta("""{"conv_id":"r1/w1","composer":{"model":"bad"}}"""),
            )
        }
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(
                delta("""{"conv_id":"r1/w1","composer":{"effort_levels":"high"}}"""),
            )
        }
    }

    @Test
    fun malformedChatOrItemsAreErrorsNotEmpty() {
        assertThrows(HubFormatException::class.java) {
            val raw =
                ZetaHubProtocol.parseObject(
                    """{"seq":5,"base_seq":4,"full":false,"conversations":"坏了"}""",
                )
            HubChatDecoder.decodeDelta(ZetaHubProtocol.decodeDelta(raw))
        }
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(delta(""""坏了""""))
        }
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(delta("""{"conv_id":"r1/w1","items":{"full":true}}"""))
        }
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(
                delta(
                    """{"conv_id":"r1/w1","items":[{"full":true,"items":[${answer("a1", "x")},"坏了"]}]}""",
                ),
            )
        }
        assertThrows(HubFormatException::class.java) {
            HubChatDecoder.decodeDelta(delta("""{"conv_id":"r1/w1","items":[7]}"""))
        }
        assertThrows(HubFormatException::class.java) {
            val raw =
                ZetaHubProtocol.parseObject(
                    """{"seq":5,"base_seq":4,"full":false,"removed_conv_ids":[{}]}""",
                )
            HubChatDecoder.decodeDelta(ZetaHubProtocol.decodeDelta(raw))
        }
    }

    @Test
    fun mismatchedSpliceWaitsForFullItems() {
        val conv = newConversation()
        val full = chat("""{"full":true,"items":[${answer("a1", "一")},${answer("a2", "二")}]}""")
        assertTrue(conv.applyHubProjection(full))
        assertEquals(listOf("一", "二"), conv.items.filterIsInstance<AnswerItem>().map { it.text })

        val outOfRange = chat("""{"at":5,"remove":0,"items":[${answer("a9", "九")}]}""")
        assertFalse(conv.applyHubProjection(outOfRange))
        assertEquals(listOf("一", "二"), conv.items.filterIsInstance<AnswerItem>().map { it.text })

        val fitting = chat("""{"at":0,"remove":1,"items":[${answer("a1", "改")}]}""")
        assertFalse(conv.applyHubProjection(fitting))
        assertEquals(listOf("一", "二"), conv.items.filterIsInstance<AnswerItem>().map { it.text })

        val again =
            chat(
                """{"full":true,"items":[${answer("a1", "一")},${answer("a2", "二")},${answer("a3", "三")}]}""",
                """{"at":2,"remove":1,"items":[${answer("a3", "叁")}]}""",
            )
        assertTrue(conv.applyHubProjection(again))
        assertEquals(
            listOf("一", "二", "叁"),
            conv.items.filterIsInstance<AnswerItem>().map { it.text },
        )
    }

    @Test
    fun swarmStateNewFieldsDecodeAndDefaultSafely() {
        val full =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","swarm":{"title":"Sample Swarm","workingCount":2,"alertCount":1,""" +
                            """"remoteUnsupported":true,"backend":"remote-box","readError":"corrupt",""" +
                            """"members":[{"name":"alpha","model":"Gemini 4","role":"worker","status":"working","conversationId":"c-a"}]}}""",
                    ),
                )
                .conversations
                .single()
                .state
                .swarm!!
        assertEquals("Sample Swarm", full.title)
        assertEquals(2, full.workingCount)
        assertEquals(1, full.alertCount)
        assertTrue(full.remoteUnsupported)
        assertEquals("remote-box", full.backend)
        assertEquals("corrupt", full.readError)
        assertEquals(1, full.members.size)
        assertEquals("c-a", full.members[0].conversationId)

        val legacy =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","swarm":{"title":"Legacy","members":[{"name":"w1","status":"working"}]}}""",
                    ),
                )
                .conversations
                .single()
                .state
                .swarm!!
        assertEquals(0, legacy.workingCount)
        assertFalse(legacy.remoteUnsupported)
        assertEquals("", legacy.backend)
        assertEquals("", legacy.readError)
    }

    @Test
    fun swarmPageAndEarlierReplyDecode() {
        val pageJson =
            ZetaHubProtocol.parseObject(
                """{"watched":true,"loaded":true,"rev":3,"id":"sw-1","title":"Sample Swarm",""" +
                    """"subtitle":"1 工作中 · 1 出错 · 1 已终止 · 最新消息 21:53","backend":"local",""" +
                    """"head":12,"boardEpoch":2,"workingCount":1,"alertCount":1,"omitted":8,"total":12,""" +
                    """"readError":"io err","readNotice":"读取最新数据失败","stale":true,"lastPostTime":"21:53:00",""" +
                    """"memberFilter":"alpha",""" +
                    """"filterChoices":["coordinator","alpha"],""" +
                    """"lineup":{"coordinator":{"name":"coordinator","identity":"协调者","kind":"coordinator"},"assigned":"已交办 2 个成员","goal":"Dispatch commands",""" +
                    """"groups":[{"title":"Minimal","members":[{"name":"alpha","identity":"命令执行作者","kind":"build","id":"c-a","working":true,"activity":"运行 echo","task":"Run echo"}]},""" +
                    """{"title":"已结束 · 1","collapsed":true,"members":[{"name":"scout","kind":"research","id":"c-s"}]}]},""" +
                    """"channels":[{"name":"main"},{"name":"hub","topic":"中枢","createdBy":"coordinator","archived":false}],""" +
                    """"visibleChannels":[{"name":"hub","topic":"中枢","createdBy":"coordinator","archived":false}],""" +
                    """"alerts":[{"id":"a1","kind":"error","member":"beta","conversationId":"c-b","detail":"exit 1","since":100,"text":"beta 出错","severity":"error"}],""" +
                    """"messages":[{"seq":12,"agent":"coordinator","text":"@alpha see #1","time":"21:53:00","shortTime":"21:53","kind":"brief","channel":"main",""" +
                    """"mentions":["alpha"],"all":false,"channelMentions":[],"viaChannel":[],"seqRefs":[1],""" +
                    """"tokens":[{"kind":"mention","text":"@alpha"},{"kind":"plain","text":" see "},{"kind":"seq_ref","text":"#1","seq":1}]}]}""",
            )
        val page = HubChatDecoder.decodeSwarmPage(pageJson)
        assertTrue(page.watched)
        assertTrue(page.loaded)
        assertEquals(3, page.rev)
        assertEquals("Sample Swarm", page.title)
        assertEquals("1 工作中 · 1 出错 · 1 已终止 · 最新消息 21:53", page.subtitle)
        assertEquals(8, page.omitted)
        assertEquals(12, page.total)
        assertEquals("alpha", page.memberFilter)
        assertEquals(listOf("coordinator", "alpha"), page.filterChoices)
        val coordinator = page.lineup.coordinator!!
        assertEquals("协调者", coordinator.identity)
        assertEquals(SwarmKind.Coordinator, coordinator.kind)
        assertEquals("已交办 2 个成员", page.lineup.assigned)
        assertEquals("Dispatch commands", page.lineup.goal)
        val (minimal, ended) = page.lineup.groups
        val alpha = minimal.members.single()
        assertEquals("Run echo", alpha.task)
        assertEquals("c-a", alpha.id)
        assertEquals(SwarmKind.Build, alpha.kind)
        assertTrue(alpha.working)
        assertTrue(ended.collapsed)
        assertEquals(listOf("main", "hub"), page.channels.map { it.name })
        assertEquals(listOf("hub"), page.visibleChannels.map { it.name })
        assertEquals("beta 出错", page.alerts.single().text)
        assertEquals("error", page.alerts.single().severity)
        val msg = page.messages.single()
        assertEquals("21:53", msg.shortTime)
        assertEquals(listOf(1), msg.seqRefs)
        assertEquals(3, msg.tokens.size)
        assertEquals("mention", msg.tokens[0].kind)
        assertEquals("seq_ref", msg.tokens[2].kind)
        assertEquals(1, msg.tokens[2].seq)

        val earlierJson =
            ZetaHubProtocol.parseObject(
                """{"omitted":0,"total":12,""" +
                    """"boardEpoch":2,"stale":false,"located":true,"found":true,"locateSeq":1,"locateIndex":0,""" +
                    """"board":$pageJson}""",
            )
        val earlier = HubChatDecoder.decodeSwarmEarlier(earlierJson)
        assertTrue(earlier.located)
        assertTrue(earlier.found)
        assertEquals(1, earlier.locateSeq)
        assertEquals(0, earlier.locateIndex)
        assertEquals("Sample Swarm", earlier.board.title)
    }

    @Test
    fun artifactsCarryKindAndImagePosition() {
        val list =
            ZetaHubProtocol.parseObject(
                """{"items":[""" +
                    """{"name":"mockup.png","kind":"image","group":"image","size":368771,""" +
                    """"image":{"kind":"session","file":"/home/zeta/brain/s1/transcript.jsonl","ref":"agy-artifact:mockup.png"}},""" +
                    """{"name":"plan.md","kind":"markdown","group":"document","summary":"计划","size":120,"preview":"# 计划\n正文"},""" +
                    """{"name":"old.txt","size":3}]}""",
            )
        val items =
            (list["items"] as JsonArray).map {
                HubWireJson.decode(ArtifactInfoWire.serializer(), it as JsonObject, "artifact_info")
                    .toArtifactInfo()
            }
        assertEquals(ArtifactKind.IMAGE, items[0].kind)
        assertEquals(
            SessionImage("/home/zeta/brain/s1/transcript.jsonl", "agy-artifact:mockup.png"),
            items[0].image,
        )
        assertEquals(ArtifactKind.MARKDOWN, items[1].kind)
        assertNull(items[1].image)
        assertEquals("# 计划\n正文", items[1].preview)
        assertEquals("", items[0].preview)
        assertEquals(
            listOf(ArtifactGroup.IMAGE, ArtifactGroup.DOCUMENT),
            items.take(2).map { it.group },
        )
        assertEquals(ArtifactKind.TEXT, items[2].kind)
        assertEquals(ArtifactGroup.OTHER, items[2].group)

        val image =
            artifactContentOf(
                ZetaHubProtocol.parseObject(
                    """{"name":"mockup.png","kind":"image","content":"","size":368771}""",
                ),
            )
        assertEquals(ArtifactKind.IMAGE, image.kind)
        assertEquals("", image.content)
    }

    @Test
    fun swarmMemberSubagentPage() {
        val member =
            HubWireJson.decode(
                    SubagentPageWire.serializer(),
                    ZetaHubProtocol.parseObject(
                        """{"state":"waiting","swarm_status":"waiting","swarmStatusText":"等待","prompt":"写接口"}""",
                    ),
                    "subagent",
                )
                .toConvSubagent("m1", emptyList())
        assertEquals(SubagentState.Waiting, member.state)
        assertEquals("等待", member.swarmStatusText)
        assertEquals("写接口", member.prompt)
        val plain =
            HubWireJson.decode(
                    SubagentPageWire.serializer(),
                    ZetaHubProtocol.parseObject("""{"state":"running"}"""),
                    "subagent",
                )
                .toConvSubagent("t1", emptyList())
        assertEquals("", plain.swarmStatusText)
    }

    @Test
    fun omittedDeltaFieldsPreservePreviousAndExplicitEmptyClears() {
        val conv = newConversation()
        val snapObj =
            ZetaHubProtocol.parseObject(
                """{"seq":1,"foreground_conv_id":"r1/w1","conversations":[{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"busy":true,""" +
                    """"can_switch_harness":true,"chosen_model":"opus",""" +
                    """"commands":[{"name":"review","description":"审查改动","argumentHint":"[文件]"}],""" +
                    """"composer":{"mode":"plan","mode_label":"计划","modes":[{"value":"plan","name":"计划"}],""" +
                    """"effort":"high","applied_effort":"high","effort_levels":["low","high"],"agent":"reviewer","extra_dirs":["/lib"],"sandbox":true,""" +
                    """"can_edit_launch":true,"steering":true,"allow_all":{"on":true,"locked":false},""" +
                    """"model":{"available":true,"can_open":true,"chosen":"opus","chosen_name":"Opus"},""" +
                    """"usage":{"model":"Opus","context":"50K / 200K · 25.0%","context_known":true,"fraction":0.25,"level":"normal","show_totals":true,"input":"10","output":"20"}},""" +
                    """"tasks":[{"id":"t1","kind":"bash","description":"build","state":"running"}],""" +
                    """"todos":[{"key":"k1","content":"修增量","status":"in_progress"}],""" +
                    """"artifacts":[{"name":"plan.md","kind":"markdown","group":"document","size":10}],""" +
                    """"swarm":{"title":"Swarm","workingCount":1,"members":[{"name":"a","status":"working"}]},""" +
                    """"prompts":[{"request_id":"p1","kind":"permission","tool_name":"Bash"}],""" +
                    """"raw_queued":[{"uuid":"q1","text":"排队"}],""" +
                    """"items":[{"full":true,"items":[{"kind":"answer","id":"a1","text":"头","streaming":true}]}]}]}""",
            )
        assertTrue(
            conv.applyHubProjection(HubChatDecoder.decodeSnapshot(snapObj).foregroundChat()!!),
        )

        val slimDelta =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"busy":true,"can_switch_harness":true,"chosen_model":"opus",""" +
                            """"items":[{"full":false,"at":0,"remove":0,"items":[],"append":{"id":"a1","text":"尾"}}]}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(conv.applyHubProjection(slimDelta))
        val kept = conv.view.state
        assertEquals(listOf(SlashCommand("review", "审查改动", "[文件]")), kept.commands)
        assertEquals("opus", kept.model)
        assertEquals("high", kept.effort)
        assertEquals("high", kept.appliedEffort)
        assertEquals(listOf("low", "high"), kept.effortLevels)
        assertEquals("计划", kept.modeLabel)
        assertEquals(listOf("plan" to "计划"), kept.modes)
        assertEquals("plan", kept.mode.shown)
        assertEquals(AllowAll(on = true, locked = false), kept.allowAll)
        assertEquals("Opus", kept.composerModel.chosenName)
        assertEquals("Opus", kept.usage.model)
        assertEquals("50K / 200K · 25.0%", kept.usage.context)
        assertTrue(kept.usage.contextKnown)
        assertEquals("reviewer", kept.agent)
        assertEquals(listOf("/lib"), kept.extraDirs)
        assertTrue(kept.sandbox)
        assertTrue(kept.canEditLaunch)
        assertTrue(kept.canSwitchHarness)
        assertTrue(kept.steering)
        assertEquals(1, kept.tasks.size)
        assertEquals(1, kept.todos?.entries?.size)
        assertEquals(1, kept.artifacts.size)
        assertEquals("Swarm", kept.swarm?.title)
        assertEquals(1, kept.prompts.size)
        assertEquals(1, kept.queued.size)
        assertEquals("头尾", (conv.items.single() as AnswerItem).text)

        val clearDelta =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"busy":false,"can_switch_harness":false,""" +
                            """"commands":[],"tasks":[],"todos":[],"artifacts":[],"prompts":[],"raw_queued":[],""" +
                            """"swarm":null,"composer":null,"items":[]}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(conv.applyHubProjection(clearDelta))
        val cleared = conv.view.state
        assertTrue(cleared.commands.isEmpty())
        assertTrue(cleared.tasks.isEmpty())
        assertNull(cleared.todos)
        assertTrue(cleared.artifacts.isEmpty())
        assertNull(cleared.swarm)
        assertTrue(cleared.prompts.isEmpty())
        assertTrue(cleared.queued.isEmpty())
        assertEquals(UsageView(), cleared.usage)
        assertNull(cleared.appliedEffort)
        assertFalse(cleared.canEditLaunch)
        assertFalse(cleared.canSwitchHarness)
        assertNull(cleared.allowAll)
        assertEquals("", cleared.modeLabel)
    }

    @Test
    fun itemAppendAppliesAndDetectsMismatch() {
        val conv = newConversation()
        val init =
            chat(
                """{"full":true,"items":[""" +
                    """{"kind":"answer","id":"a1","text":"答","streaming":true},""" +
                    """{"kind":"thought","id":"t1","text":"想","streaming":true},""" +
                    """{"kind":"work","id":"w1","steps":[{"kind":"thinking","id":"th1","text":"思","running":true,"preview":"想法一"}]}]}""",
            )
        assertTrue(conv.applyHubProjection(init))
        fun thinking() = (conv.items[2] as WorkItem).steps.single() as ThinkingStep
        assertEquals("想法一", thinking().preview)

        val append =
            chat(
                """{"full":false,"at":0,"remove":0,"items":[],"append":{"id":"a1","text":"案"}}""",
                """{"full":false,"at":1,"remove":0,"items":[],"append":{"id":"t1","text":"法"}}""",
                """{"full":false,"at":2,"remove":0,"items":[],"append":{"id":"w1","step_id":"th1","text":"考","preview":"想法二"}}""",
            )
        assertTrue(conv.applyHubProjection(append))
        assertEquals("答案", (conv.items[0] as AnswerItem).text)
        assertEquals("想法", (conv.items[1] as ThoughtItem).text)
        assertEquals("思考", thinking().text)
        assertEquals("想法二", thinking().preview)
        assertTrue(
            conv.applyHubProjection(
                chat(
                    """{"full":false,"at":2,"remove":0,"items":[],"append":{"id":"w1","step_id":"th1","text":"\n"}}""",
                ),
            ),
        )
        assertEquals("没带摘要就是没有可显示的一行，不沿用旧的", "", thinking().preview)

        val bad =
            chat(
                """{"full":false,"at":0,"remove":0,"items":[],"append":{"id":"wrong","text":"x"}}""",
            )
        assertFalse(conv.applyHubProjection(bad))
        assertEquals("答案", (conv.items[0] as AnswerItem).text)
    }

    @Test
    fun deltaPreservesRawQueuedWhenComposerUpdatesAndAllowsBgModelModeChanges() {
        val conv = newConversation()
        val init =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"busy":true,""" +
                            """"chosen_model":"opus","conv_mode":{"user":"plan","process":"default"},""" +
                            """"raw_queued":[{"uuid":"q1","text":"第一行\n第二行","files":["/a/b.kt"]}],""" +
                            """"composer":{"mode":"plan","mode_label":"规划","queued":[{"uuid":"q1","preview":"第一行"}]}}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(conv.applyHubProjection(init))
        assertEquals("第一行\n第二行", conv.view.state.queued.single().text)
        assertEquals(listOf("/a/b.kt"), conv.view.state.queued.single().files)

        val composerOnlyDelta =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"busy":true,""" +
                            """"chosen_model":"opus","conv_mode":{"user":"plan","process":"default"},""" +
                            """"composer":{"mode":"plan","mode_label":"规划","effort":"high","queued":[{"uuid":"q1","preview":"第一行"}]}}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(ChatOmittedField.RawQueued in composerOnlyDelta.omittedFields)
        assertTrue(conv.applyHubProjection(composerOnlyDelta))
        assertEquals("第一行\n第二行", conv.view.state.queued.single().text)
        assertEquals(listOf("/a/b.kt"), conv.view.state.queued.single().files)

        val bgConv = newConversation()
        val bgInit =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w2","backend":"r1","key":"c2","connected":true,"busy":true,""" +
                            """"chosen_model":"opus","conv_mode":{"user":"plan","process":"default"}}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(bgConv.applyHubProjection(bgInit))
        assertEquals("opus", bgConv.view.state.model)
        assertEquals("plan", bgConv.view.state.mode.shown)

        val bgUpdated =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w2","backend":"r1","key":"c2","connected":true,"busy":true,""" +
                            """"conv_mode":{"user":"default","process":"default"}}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(bgConv.applyHubProjection(bgUpdated))
        assertNull(bgConv.view.state.model)
        assertEquals("default", bgConv.view.state.mode.shown)
    }

    @Test
    fun workflowsAndCrewDecodeAndSurviveOmission() {
        val conv = newConversation()
        fun push(extra: String) =
            conv.applyHubProjection(
                HubChatDecoder.decodeDelta(
                        delta(
                            """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true$extra}""",
                        ),
                    )
                    .conversations
                    .single(),
            )
        assertTrue(
            push(
                ""","workflows":[{"id":"w1","title":"清理","name":"cleanup","mark":"running","startedAt":5,""" +
                    """"ended":3,"failed":1,"total":6,"summary":"2 个运行中","failures":"1 个失败","record":"进行中","current":1,""" +
                    """"phases":[{"title":"修改","mark":"done","ended":2,"failed":0,"total":2,"progress":"2/2"},""" +
                    """{"title":"审查","mark":"running","ended":1,"failed":1,"total":4,"progress":"1/4"},{"title":"返修","mark":"将来才有的","progress":"未开始"}]}],""" +
                    """"crew_records":{"k":{"workflows":["w1"],"swarm":true,"hidden":["add"]}},""" +
                    """"swarm_crew":{"title":"队伍","live":true,"record":"进行中","members":[{"name":"a","kind":"review","working":true,"activity":"读取"}]}""",
            ),
        )
        val run = conv.workflows.single()
        assertTrue(run.running)
        assertEquals("审查", run.currentPhase?.title)
        assertEquals(1, run.currentPhase?.failed)
        assertEquals(WorkflowMark.Pending, run.phases.last().mark)
        assertEquals(SwarmKind.Review, conv.swarmCrew?.members?.single()?.kind)
        assertEquals(listOf("w1"), conv.crewRecords["k"]?.workflows)
        assertEquals(listOf("add"), conv.crewRecords["k"]?.hidden)

        push(""","busy":true""")
        assertEquals("没带就沿用", run, conv.workflows.single())
        assertEquals("队伍", conv.swarmCrew?.title)
        assertEquals(true, conv.crewRecords["k"]?.swarm)

        push(""","workflows":[],"swarm_crew":null,"crew_records":null""")
        assertTrue(conv.workflows.isEmpty())
        assertNull(conv.swarmCrew)
        assertTrue(conv.crewRecords.isEmpty())
    }

    @Test
    fun workflowPageDecodes() {
        val page =
            HubChatDecoder.decodeWorkflowPage(
                ZetaHubProtocol.parseObject(
                    """{"id":"w1","title":"清理","mark":"running","ended":1,"total":2,"tokens":"共 41K Token","loaded":true,"phases":[],"current":-1,""" +
                        """"groups":[{"title":"审查","mark":"running","progress":"1/2","expanded":true,"agents":[""" +
                        """{"id":"a1","label":"文档","mark":"failed","detail":"请求过长","meta":"Haiku","status":"失败"},{"label":"手册","mark":"pending","status":"排队中"}]}]}""",
                ),
            )
        assertTrue(page.loaded)
        assertEquals("共 41K Token", page.run.tokens)
        assertNull("没有正在做的阶段", page.run.currentPhase)
        val agents = page.groups.single().agents
        assertEquals(listOf("a1", ""), agents.map { it.id })
        assertEquals(WorkflowMark.Failed, agents.first().mark)
    }

    @Test
    fun lightReopenKeepsBackgroundTasksListed() {
        val conv = newConversation()
        fun apply(chat: String) =
            assertTrue(
                conv.applyHubProjection(
                    HubChatDecoder.decodeDelta(delta(chat)).conversations.single(),
                ),
            )
        apply(
            """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"active_tasks":1,"background":{"active":true,"running":1,"extra":["t1"]},"tasks":[{"id":"t1","status":"running"}]}""",
        )
        assertEquals(listOf("t1"), conv.background.extra)
        assertEquals(1, conv.backgroundTasks)
        assertTrue(conv.active)

        apply("""{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":false}""")
        assertEquals(listOf("t1"), conv.background.extra)
        assertEquals(1, conv.backgroundTasks)
        assertTrue(conv.background.active)
        assertTrue(conv.active)

        apply(
            """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"background":{"active":false}}""",
        )
        assertEquals(emptyList<String>(), conv.background.extra)
        assertEquals(0, conv.backgroundTasks)
        assertFalse(conv.background.active)
        assertFalse(conv.active)
    }

    @Test
    fun agentTreeStatePageMessageAndOmittedPreservationDecode() {
        val conv = newConversation()
        val fullChat =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","backend":"r1","key":"c1","title":"新对话","untitled":true,"connected":true,"active_tasks":3,"task_output_rev":3,"subagent_rev":5,"swarm_board_rev":7,"agent_tree_board_rev":11,"workflow_rev":13,"background":{"active":true,"running":3,"rest":3,"total":5,"hasEntries":true,"agentsOnly":false,"tone":"warning","activity":"初版实现 · 运行测试"},""" +
                            """"agent_tree":{"mode":"boost","boostKind":"coding","title":"深度编码","hasNonSwarm":true,""" +
                            """"totalNodes":4,"activeCount":2,"alertCount":1,"activeLabel":"初版实现","activeAction":"运行测试",""" +
                            """"roots":[{"id":"n-root","typeName":"DeepCoder","role":"DeepCoder","status":"running","ongoing":true,"activity":"运行测试","activeCount":2,"startedAt":1767225600000,"statusText":"运行中","tone":"running","stageKind":"coordinator"},{"id":"n-done","status":"running","killed":true,"endedAt":1767225601000,"statusText":"已终止","groupStatusText":"已终止","tone":"disabled"}],""" +
                            """"entry":{"title":"深度编码","primaryRootTitle":"DeepCoder","running":true,""" +
                            """"activeDetail":"初版实现 · 运行测试","idleDetail":"DeepCoder",""" +
                            """"entrySummary":"共 4 个节点 · 初版实现 · 运行测试","entryEndText":"1 条告警","entryEndTone":"warning"},""" +
                            """"fallback":{"mode":"boost","boostKind":"coding","title":"深度编码","subtitle":"正在读取执行树…","totalNodes":4,"filterChoices":[{"id":"n-root","label":"协调调度"}],"nodes":[{"id":"n-root","displayTitle":"DeepCoder"}]}}}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(conv.applyHubProjection(fullChat))
        assertEquals(3, conv.backgroundTasks)
        assertEquals(3L, conv.view.state.taskOutputRev)
        assertEquals(5L, conv.view.state.subagentRev)
        assertEquals(7L, conv.view.state.swarmBoardRev)
        assertEquals(11L, conv.view.state.agentTreeBoardRev)
        assertEquals(13L, conv.view.state.workflowRev)
        assertTrue("占位标题带 untitled", conv.untitled)
        assertEquals(
            BackgroundStatus(
                active = true,
                running = 3,
                rest = 3,
                total = 5,
                hasEntries = true,
                agentsOnly = false,
                tone = "warning",
                activity = "初版实现 · 运行测试",
            ),
            conv.background,
        )
        val tree = conv.agentTree!!
        assertEquals("boost", tree.mode)
        assertEquals("coding", tree.boostKind)
        assertTrue(tree.hasNonSwarm)
        assertEquals(4, tree.totalNodes)
        assertEquals(2, tree.activeCount)
        assertEquals(1, tree.alertCount)
        assertEquals("n-root", tree.roots.first().id)
        assertEquals("running", tree.roots.first().tone)
        assertTrue(tree.roots.first().ongoing)
        assertEquals(0L, tree.roots.first().endedAt)
        assertEquals(1767225601000L, tree.roots.last().endedAt)
        assertEquals("已终止", tree.roots.last().statusText)
        assertEquals("disabled", tree.roots.last().tone)
        assertEquals("已终止", tree.roots.last().groupStatusText)
        assertEquals(true, tree.entry?.running)
        assertEquals("运行测试", tree.roots.first().activity)
        assertEquals(2, tree.roots.first().activeCount)
        assertEquals(1767225600000L, tree.roots.first().startedAt)
        assertEquals("正在读取执行树…", tree.fallback?.subtitle)
        assertEquals("协调调度", tree.fallback?.filterChoices?.single()?.label)

        val slim =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"active_tasks":3,"task_output_rev":4,"subagent_rev":6,"swarm_board_rev":8,"agent_tree_board_rev":12,"workflow_rev":14}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(ChatOmittedField.AgentTree in slim.omittedFields)
        assertTrue(conv.applyHubProjection(slim))
        assertEquals("深度编码", conv.agentTree?.title)
        assertEquals(4L, conv.view.state.taskOutputRev)
        assertEquals(6L, conv.view.state.subagentRev)
        assertEquals(8L, conv.view.state.swarmBoardRev)
        assertEquals(12L, conv.view.state.agentTreeBoardRev)
        assertEquals(14L, conv.view.state.workflowRev)

        val cleared =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"agent_tree":null}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(conv.applyHubProjection(cleared))
        assertNull(conv.agentTree)

        val pageObj =
            ZetaHubProtocol.parseObject(
                """{"watched":true,"loaded":true,"rev":2,"sessionId":"s1","mode":"boost","boostKind":"coding","title":"深度编码",""" +
                    """"subtitle":"1 运行中 · 1 已完成","totalNodes":2,"activeCount":1,"totalMessages":1,"setback":true,""" +
                    """"filterChoices":[{"id":"n1","label":"协调调度"},{"id":"n2","label":"初版实现"}],""" +
                    """"nodes":[{"id":"n1","depth":1,"typeName":"DeepCoder","role":"协调者","displayTitle":"协调者","detailText":"调度中","metaLine":"Gemini 3 Pro · 5 步 · 12 秒","model":"gemini-3-pro","modelName":"Gemini 3 Pro",""" +
                    """"status":"waiting","displayStatusText":"等待中","groupStatusText":"等待中","ongoing":true,"waiting":true,"branchActive":true,"stageKind":"coordinator","stageLabel":"协调调度","steps":5,"durationMs":12000}],""" +
                    """"pipelines":[{"kind":"coding","title":"深度编码","coordinator":{"id":"n1","displayTitle":"协调者","status":"running","statusText":"运行中","displayStatusText":"运行中"},""" +
                    """"rounds":[{"index":1,"label":"第 1 轮","stages":[{"id":"n2","parentId":"n1","depth":2,"displayTitle":"初版实现","status":"completed","statusText":"已完成","displayStatusText":"已完成","stageKind":"l0","stageLabel":"初版实现"}]}]}],""" +
                    """"messages":[{"id":"m1","nodeId":"n1","fromId":"n2","fromLabel":"初版实现","toId":"n1","toLabel":"协调者","kind":"report","kindText":"汇报","preview":"摘要","truncated":true,"shortTime":"21:35"}],""" +
                    """"alerts":[{"id":"a1","kind":"error","nodeId":"n2","label":"初版实现","detail":"exit 1","text":"出错","severity":"error"}]}""",
            )
        val page = HubChatDecoder.decodeAgentTreePage(pageObj)
        assertTrue(page.watched && page.loaded)
        assertEquals("boost", page.mode)
        assertEquals(listOf("协调调度", "初版实现"), page.filterChoices.map { it.label })
        assertEquals("协调者", page.nodes.single().displayTitle)
        assertTrue(page.setback)
        val node = page.nodes.single()
        assertTrue(node.branchActive && node.ongoing && node.waiting)
        assertEquals("等待中", node.groupStatusText)
        assertEquals("调度中", node.detailText)
        assertEquals("Gemini 3 Pro · 5 步 · 12 秒", page.nodes.single().metaLine)
        assertEquals(1, page.pipelines.size)
        assertEquals("第 1 轮", page.pipelines.single().rounds.single().label)
        assertEquals("初版实现", page.pipelines.single().rounds.single().stages.single().stageLabel)
        assertTrue(page.messages.single().truncated)
        assertEquals("error", page.alerts.single().severity)

        val contentObj =
            ZetaHubProtocol.parseObject(
                """{"id":"m1","nodeId":"n1","fromLabel":"初版实现","toLabel":"协调者","title":"阶段报告","content":"完整正文","truncated":false,"time":"21:35:00"}""",
            )
        val content = HubChatDecoder.decodeAgentTreeMessageContent(contentObj)
        assertEquals("m1", content.id)
        assertEquals("完整正文", content.content)
        assertFalse(content.truncated)

        val killedSubagent =
            HubWireJson.decode(
                    SubagentPageWire.serializer(),
                    ZetaHubProtocol.parseObject(
                        """{"state":"killed","meta":{"agent_id":"n-dead","failed":true}}""",
                    ),
                    "subagent",
                )
                .toConvSubagent("n-dead", emptyList())
        assertEquals(SubagentState.Killed, killedSubagent.state)
        assertTrue(killedSubagent.meta!!.failed)
    }

    @Test
    fun convSubagentStateAndErrorMapping() {
        val missingState =
            HubWireJson.decode(
                    SubagentPageWire.serializer(),
                    ZetaHubProtocol.parseObject("""{}"""),
                    "subagent",
                )
                .toConvSubagent("s1", emptyList())
        assertEquals(SubagentState.Loading, missingState.state)
        assertEquals("", missingState.error)

        val nullState =
            HubWireJson.decode(
                    SubagentPageWire.serializer(),
                    ZetaHubProtocol.parseObject("""{"state":null}"""),
                    "subagent",
                )
                .toConvSubagent("s2", emptyList())
        assertEquals(SubagentState.Loading, nullState.state)

        val emptyState =
            HubWireJson.decode(
                    SubagentPageWire.serializer(),
                    ZetaHubProtocol.parseObject("""{"state":""}"""),
                    "subagent",
                )
                .toConvSubagent("s3", emptyList())
        assertEquals(SubagentState.Loading, emptyState.state)

        val unknownState =
            HubWireJson.decode(
                    SubagentPageWire.serializer(),
                    ZetaHubProtocol.parseObject("""{"state":"paused","error":"执行超时"}"""),
                    "subagent",
                )
                .toConvSubagent("s4", emptyList())
        assertEquals(SubagentState.Unfinished, unknownState.state)
        assertEquals("执行超时", unknownState.error)
    }

    @Test
    fun turnActivityClearsWhenOfflineOrIdle() {
        val conv = newConversation()
        val snapObj =
            ZetaHubProtocol.parseObject(
                """{"seq":1,"foreground_conv_id":"r1/w1","conversations":[{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"busy":true,""" +
                    """"turn_activity":{"kind":"tool","prominent":true,"text":"正在执行第 1 步 · go test","queue_note":"等待当前命令完成后发送","started_at":12000,"work_row":0,"target":"work"},""" +
                    """"items":[{"full":true,"items":[]}]}]}""",
            )
        assertTrue(
            conv.applyHubProjection(HubChatDecoder.decodeSnapshot(snapObj).foregroundChat()!!),
        )
        assertEquals("tool", conv.turnActivity?.kind)
        assertTrue(conv.turnActivity?.prominent == true)

        val offlineDelta =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":false,"busy":true,""" +
                            """"turn_activity":{"kind":"tool","prominent":true,"text":"正在执行第 1 步 · go test","work_row":0,"target":"work"}}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(conv.applyHubProjection(offlineDelta))
        assertTrue(conv.offline)
        assertEquals(null, conv.turnActivity)

        val idleDelta =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","backend":"r1","key":"c1","connected":true,"busy":false}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(conv.applyHubProjection(idleDelta))
        assertFalse(conv.offline)
        assertEquals(null, conv.turnActivity)
    }

    @Test
    fun queuedMessagesDecodeWaitModeAndCanCancel() {
        val raw =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","raw_queued":[""" +
                            """{"uuid":"q1","text":"A","wait_mode":"after_step","can_cancel":false},""" +
                            """{"uuid":"q2","text":"B","wait_mode":"after_turn","can_cancel":true},""" +
                            """{"uuid":"q3","text":"C","wait_mode":"after_step","can_cancel":null},""" +
                            """{"uuid":"q4","text":"D"}]}""",
                    ),
                )
                .conversations
                .single()
                .state
                .queued
        assertEquals(4, raw.size)
        assertEquals("after_step", raw[0].waitMode)
        assertFalse(raw[0].canCancel)
        assertEquals("after_turn", raw[1].waitMode)
        assertTrue(raw[1].canCancel)
        assertEquals("after_step", raw[2].waitMode)
        assertTrue(raw[2].canCancel)
        assertEquals("", raw[3].waitMode)
        assertTrue(raw[3].canCancel)

        val preview =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","composer":{"queued":[""" +
                            """{"uuid":"p1","preview":"一","wait_mode":"after_step","can_cancel":false},""" +
                            """{"uuid":"p2","preview":"二","wait_mode":"after_turn","can_cancel":true},""" +
                            """{"uuid":"p3","preview":"三","can_cancel":null},""" +
                            """{"uuid":"p4","preview":"四"}]}}""",
                    ),
                )
                .conversations
                .single()
                .state
                .queued
        assertEquals(4, preview.size)
        assertEquals("after_step", preview[0].waitMode)
        assertFalse(preview[0].canCancel)
        assertEquals("after_turn", preview[1].waitMode)
        assertTrue(preview[1].canCancel)
        assertEquals("", preview[2].waitMode)
        assertTrue(preview[2].canCancel)
        assertEquals("", preview[3].waitMode)
        assertTrue(preview[3].canCancel)
    }

    @Test
    fun nextSuggestionDecodesClearsOnEmptyDeltaAndResetsOnHubClose() {
        val conv = newConversation()
        val withSuggestion =
            HubChatDecoder.decodeDelta(
                    delta(
                        """{"conv_id":"r1/w1","connected":true,"next_suggestion":"补齐单元测试"}""",
                    ),
                )
                .conversations
                .single()
        assertTrue(conv.applyHubProjection(withSuggestion, seq = 1L))
        assertEquals("补齐单元测试", conv.nextSuggestion)

        // 显式清空为空串必须覆盖旧建议
        val cleared =
            HubChatDecoder.decodeDelta(
                    delta("""{"conv_id":"r1/w1","connected":true,"next_suggestion":""}"""),
                )
                .conversations
                .single()
        assertTrue(conv.applyHubProjection(cleared, seq = 2L))
        assertEquals("", conv.nextSuggestion)

        // 再次推来后断连关闭会话，必须同步清空
        assertTrue(conv.applyHubProjection(withSuggestion, seq = 3L))
        assertEquals("补齐单元测试", conv.nextSuggestion)
        conv.applyHubClosed()
        assertEquals("", conv.nextSuggestion)
    }

    @Test
    fun deviceAndHarnessLocalDecodeNextSuggestionSetting() {
        val patch =
            HubDevicesDecoder.decodeSnapshot(
                ZetaHubProtocol.parseObject(
                    """{"seq":1,"devices":[{"id":"h1","name":"h1","target":"u@h","home":"/home/u","settings":{"default_harness":"agy","auto_title":true,"next_suggestion":false,"idle_minutes":10},"settings_ready":true}]}""",
                ),
            )
        val cs = patch.coreSettingsByBackend.getValue("h1")
        assertTrue(cs.autoTitle)
        assertFalse(cs.nextSuggestion)

        val local =
            HubConfigDecoder.decodeLocal(
                ZetaHubProtocol.parseObject(
                    """{"autoTitle":true,"nextSuggestion":false,"cwd":"/w"}""",
                ),
            )
        assertTrue(local.autoTitle)
        assertFalse(local.nextSuggestion)
    }
}
