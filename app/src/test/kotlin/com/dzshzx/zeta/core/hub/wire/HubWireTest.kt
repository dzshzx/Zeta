package com.dzshzx.zeta.core.hub.wire

import com.dzshzx.zeta.core.DraftFile
import com.dzshzx.zeta.core.DraftImage
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Occupant
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.harness.AutoCompactChoice
import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.core.hub.ChatOmittedField
import com.dzshzx.zeta.core.hub.DeviceCheckResult
import com.dzshzx.zeta.core.hub.HubAccountsDecoder
import com.dzshzx.zeta.core.hub.HubBackgroundSendSpec
import com.dzshzx.zeta.core.hub.HubChatDecoder
import com.dzshzx.zeta.core.hub.HubComposerDecoder
import com.dzshzx.zeta.core.hub.HubConfigDecoder
import com.dzshzx.zeta.core.hub.HubConvParams
import com.dzshzx.zeta.core.hub.HubDevicesDecoder
import com.dzshzx.zeta.core.hub.HubFormatException
import com.dzshzx.zeta.core.hub.HubInitConfig
import com.dzshzx.zeta.core.hub.HubOrchestratorModel
import com.dzshzx.zeta.core.hub.HubPrefsPatch
import com.dzshzx.zeta.core.hub.HubSessionDecoder
import com.dzshzx.zeta.core.hub.HubUnattendedSpec
import com.dzshzx.zeta.core.hub.RemoteDirConfirmOutcome
import com.dzshzx.zeta.core.hub.RemoteDirPickerStatus
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import com.dzshzx.zeta.core.hub.ZetaHubProtocol
import com.dzshzx.zeta.core.hub.defaultEffortForModel
import com.dzshzx.zeta.core.parseCoreSettingsReply
import com.dzshzx.zeta.core.toOccupant
import com.dzshzx.zeta.phone.PhoneToolCatalog
import java.io.File
import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class HubWireTest {
    private val fixtureDir = File("../hub/mobile/testdata")

    @Test
    fun codexCompactChoicesComeFromDeviceDefaults() {
        val response =
            HubWireJson.parseObject(
                """{"defaults":{"compactWindow":800000,"compactWindowMin":272000,"autoCompactPercent":80,"autoCompactTokenLimit":640000,"autoCompactChoices":[{"percent":80,"tokens":640000},{"percent":85,"tokens":680000}]}}""",
            )
        val defaults = HubConfigDecoder.decodeDeviceDefaults(response).defaults
        assertEquals(272_000L, defaults.compactWindowMin)
        assertEquals(80, defaults.autoCompactPercent)
        assertEquals(
            listOf(AutoCompactChoice(80, 640_000L), AutoCompactChoice(85, 680_000L)),
            defaults.autoCompactChoices,
        )
    }

    @Serializable
    private data class OptionalSample(
        val flag: OptionalField<Boolean?> = OptionalField.Absent,
        val items: OptionalField<List<String>?> = OptionalField.Absent,
        val label: OptionalField<String?> = OptionalField.Absent,
    )

    @Serializable
    private data class HarnessesFixtureWire(
        val harnesses: List<HarnessInfoWire>? = null,
    )

    private fun readFixture(name: String): String =
        File(fixtureDir, name).also { assertTrue("${it.absolutePath} 不存在", it.isFile) }.readText()

    @Test
    fun optionalFieldDistinguishesAbsentNullEmptyAndValueOnDecodeAndEncode() {
        val absent = HubWireJson.decodeString(OptionalSample.serializer(), "{}", "sample")
        assertTrue(absent.flag.isAbsent)
        assertTrue(absent.items.isAbsent)
        assertTrue(absent.label.isAbsent)
        assertEquals("fallback", absent.label.orElse("fallback"))
        assertEquals(
            JsonObject(emptyMap()),
            HubWireJson.encodeObject(OptionalSample.serializer(), absent),
        )

        val explicitNull =
            HubWireJson.decodeString(
                OptionalSample.serializer(),
                """{"flag":null,"items":null,"label":null}""",
                "sample",
            )
        assertTrue(explicitNull.flag.isPresent)
        assertNull(explicitNull.flag.valueOrNull())
        assertTrue(explicitNull.items.isPresent)
        assertNull(explicitNull.items.valueOrNull())
        assertTrue(explicitNull.label.isPresent)
        assertNull(explicitNull.label.valueOrNull())
        val encodedNull = HubWireJson.encodeObject(OptionalSample.serializer(), explicitNull)
        assertEquals(JsonNull, encodedNull["flag"])
        assertEquals(JsonNull, encodedNull["items"])
        assertEquals(JsonNull, encodedNull["label"])

        val explicitEmpty =
            HubWireJson.decodeString(
                OptionalSample.serializer(),
                """{"flag":false,"items":[],"label":""}""",
                "sample",
            )
        assertEquals(OptionalField.Present(false), explicitEmpty.flag)
        assertEquals(OptionalField.Present(emptyList<String>()), explicitEmpty.items)
        assertEquals(OptionalField.Present(""), explicitEmpty.label)
        val encodedEmpty = HubWireJson.encodeObject(OptionalSample.serializer(), explicitEmpty)
        assertEquals(JsonPrimitive(false), encodedEmpty["flag"])
        assertEquals(JsonArray(emptyList()), encodedEmpty["items"])
        assertEquals(JsonPrimitive(""), encodedEmpty["label"])
    }

    @Test
    fun goldenFixturesDecodeCleanlyIntoTypedWireModels() {
        val fullState =
            HubWireJson.decodeString(
                StateWire.serializer(),
                readFixture("state_full.json"),
                "state_full",
            )
        assertEquals(7L, fullState.seq)
        assertEquals("c-7", fullState.foregroundConvId)
        assertEquals(2, fullState.devices?.size)
        assertEquals("dev-1", fullState.devices?.get(0)?.id)
        assertEquals("agy", fullState.devices?.get(0)?.settings?.defaultHarness)
        val dev2 = fullState.devices!![1]
        assertEquals("dev-2", dev2.id)
        assertTrue(dev2.settingsReady)
        assertEquals("none", dev2.settings.thinkingTranslateReasoningEffort)
        assertEquals("ep-primary", dev2.settings.fastguiActiveId)
        assertEquals(2, fullState.sessions?.size)
        assertEquals(3, fullState.conversations?.size)
        val basicChat = fullState.conversations!!.first { it.convId == "c-1" }
        assertFalse(basicChat.canSwitchHarness)
        assertTrue(basicChat.commands.isPresent)
        assertEquals("high", basicChat.composer.valueOrNull()?.appliedEffort)
        assertFalse(basicChat.composer.valueOrNull()?.canEditLaunch == true)
        assertEquals(1, basicChat.composer.valueOrNull()?.usage?.turnCount)
        assertEquals("$0.0100", basicChat.composer.valueOrNull()?.usage?.turns?.single()?.cost)
        assertTrue(basicChat.agentTree.isPresent)
        assertNull(basicChat.agentTree.valueOrNull())
        assertTrue(basicChat.rawQueued.isPresent)
        assertEquals("q1", basicChat.rawQueued.valueOrNull()?.single()?.uuid)
        assertEquals(listOf("s-old"), fullState.side?.draftsForgotten)

        val deltaPatch =
            HubWireJson.decodeString(
                StateDeltaWire.serializer(),
                readFixture("state_delta_patch.json"),
                "state_delta_patch",
            )
        assertEquals(8L, deltaPatch.seq)
        assertEquals(7L, deltaPatch.baseSeq)
        assertFalse(deltaPatch.full)
        assertEquals("eyJzIjo4fQ", deltaPatch.cursor)
        assertTrue(deltaPatch.devices.isAbsent)
        assertTrue(deltaPatch.sessions.isPresent)
        assertEquals("新标题", deltaPatch.sessions.valueOrNull()?.single()?.title)
        assertTrue(deltaPatch.foregroundConvId.isAbsent)
        assertEquals(listOf("c-9"), deltaPatch.removedConvIds)
        val deltaChat = deltaPatch.conversations.valueOrNull()!!.single()
        assertEquals("c-8", deltaChat.convId)
        assertFalse(deltaChat.canSwitchHarness)
        assertTrue(deltaChat.commands.isAbsent)
        assertTrue(deltaChat.composer.isAbsent)
        assertTrue(deltaChat.tasks.isAbsent)
        assertTrue(deltaChat.todos.isAbsent)
        assertTrue(deltaChat.artifacts.isAbsent)
        assertTrue(deltaChat.swarm.isAbsent)
        assertTrue(deltaChat.prompts.isAbsent)
        assertTrue(deltaChat.rawQueued.isAbsent)

        val decodedChatPatch =
            HubChatDecoder.decodeDelta(
                ZetaHubProtocol.decodeDelta(
                    HubWireJson.parseObject(readFixture("state_delta_patch.json")),
                ),
            )
        assertEquals(
            ChatOmittedField.entries.toSet(),
            decodedChatPatch.conversations.single().omittedFields,
        )

        val deltaEmpty =
            HubWireJson.decodeString(
                StateDeltaWire.serializer(),
                readFixture("state_delta_empty.json"),
                "state_delta_empty",
            )
        assertEquals(3L, deltaEmpty.seq)
        assertTrue(deltaEmpty.devices.isAbsent)
        assertTrue(deltaEmpty.sessions.isAbsent)
        assertTrue(deltaEmpty.conversations.isAbsent)

        val deltaFull =
            HubWireJson.decodeString(
                StateDeltaWire.serializer(),
                readFixture("state_delta_full.json"),
                "state_delta_full",
            )
        assertTrue(deltaFull.full)
        assertEquals(5L, deltaFull.state?.seq)
        assertEquals("", deltaFull.state?.foregroundConvId)
    }

    @Test
    fun prefsPatchUsesOptionalFieldTriStateForDark() {
        val untouched =
            HubConfigDecoder.encodePrefsPatch(HubPrefsPatch(autoLoadRemoteImages = true))
        assertFalse("darkSet=false 时必须省略 dark 键", "dark" in untouched)
        assertEquals(JsonPrimitive(true), untouched["auto_load_remote_images"])

        val clearToSystem =
            HubConfigDecoder.encodePrefsPatch(HubPrefsPatch(darkSet = true, dark = null))
        assertTrue("darkSet=true 且 dark=null 时必须显式写出 null", "dark" in clearToSystem)
        assertEquals(JsonNull, clearToSystem["dark"])

        val forceDark =
            HubConfigDecoder.encodePrefsPatch(HubPrefsPatch(darkSet = true, dark = true))
        assertEquals(JsonPrimitive(true), forceDark["dark"])

        val decodedPrefs =
            HubConfigDecoder.decodePrefs(
                HubWireJson.parseObject(
                    """{"dark":null,"auto_load_remote_images":true,"wrap_lines":false,"busy_send_mode":"after_turn"}""",
                ),
            )
        assertNull(decodedPrefs.dark)
        assertTrue(decodedPrefs.autoLoadRemoteImages)
        assertFalse(decodedPrefs.wrapLines)
        assertEquals(BusySendModes.AFTER_TURN, decodedPrefs.busySendMode)
    }

    @Test
    fun draftsDirPickerAndDeviceWireRoundTripAndValidateTypes() {
        val draftRecord =
            DraftRecord(
                key = "s-1",
                text = "hello",
                selectionStart = 1,
                selectionEnd = 5,
                images =
                    listOf(
                        DraftImage("img-1", "image/png", 123L),
                        DraftImage("img-2", "image/jpeg", 45L),
                    ),
                files = listOf(DraftFile("/home/me/a.kt", "a.kt")),
                at = 1_700_000_000_000L,
            )
        val saveParams =
            HubComposerDecoder.encodeSaveParams(
                key = "s-1",
                record = draftRecord,
                images = mapOf("img-1" to "AAA=", "img-2" to "BBB="),
                persistedImageIds = setOf("img-2"),
            )
        val encodedImages = saveParams["images"]!!.jsonArray
        assertEquals("AAA=", encodedImages[0].jsonObject["data"]?.jsonPrimitive?.content)
        assertFalse("已落盘图片应省略 data", "data" in encodedImages[1].jsonObject)

        val draftsReply =
            HubComposerDecoder.decodeDraftsReply(
                HubWireJson.parseObject(
                    """{"drafts":[{"key":"s-1","text":"hello","selection":[1,5],"images":[{"id":"img-1","type":"image/png","bytes":123}],"files":[{"entry":"/home/me/a.kt","label":"a.kt"}],"at":100}],"previews":{"s-1":"hello"}}""",
                ),
            )
        assertEquals(1, draftsReply.records.size)
        assertEquals("hello", draftsReply.previews["s-1"])
        assertEquals(
            listOf(
                PathKind.Folder,
                PathKind.File,
                PathKind.Missing,
                PathKind.Denied,
                PathKind.Unknown,
            ),
            HubComposerDecoder.decodePathKindStrings(
                listOf("folder", "file", "missing", "denied", null),
            ),
        )

        val dirSnap =
            HubDevicesDecoder.decodeDirPickerSnapshot(
                HubWireJson.parseObject(
                    """{"picker_id":"dp-1","state_seq":2,"path":"/home/me","parent":"/home","status":"ready","entries":[{"name":"work","target":"/mnt/work"}],"shortcuts":[{"kind":"home","path":"/home/me","label":"家"}],"can_confirm":true,"confirm_outcome":"accept","confirm_path":"/home/me"}""",
                ),
            )
        assertEquals("dp-1", dirSnap.pickerId)
        assertEquals(RemoteDirPickerStatus.Ready, dirSnap.status)
        assertEquals(RemoteDirShortcutKind.Home, dirSnap.shortcuts.single().kind)
        assertEquals(RemoteDirConfirmOutcome.Accept, dirSnap.confirmOutcome)

        val checkChanged =
            HubDevicesDecoder.decodeDeviceCheck(
                HubWireJson.parseObject(
                    """{"host_key_changed":true,"host_key":"ssh-ed25519 NEW"}""",
                ),
            )
        assertEquals(DeviceCheckResult.HostKeyChanged("ssh-ed25519 NEW"), checkChanged)

        val added =
            HubDevicesDecoder.decodeAddedHost(
                HubWireJson.parseObject(
                    """{"id":"r-1","target":"u@h","home":"/home/u","host_key":"hk","settings":{"default_harness":"codex"}}""",
                ),
            )!!
        assertEquals("r-1", added.host.id)
        assertEquals("codex", added.defaultHarness)

        val sessionPatch =
            HubSessionDecoder.decodeDelta(
                ZetaHubProtocol.decodeDelta(
                    HubWireJson.parseObject(
                        """{"seq":9,"base_seq":8,"full":false,"problem":"offline"}""",
                    ),
                ),
            )
        assertTrue(sessionPatch.problemUpdated)
        assertEquals("offline", sessionPatch.problem)

        assertThrows(HubFormatException::class.java) {
            HubWireJson.decodeString(
                StateDeltaWire.serializer(),
                """{"seq":"not-a-number"}""",
                "state.delta",
            )
        }
        assertThrows(HubFormatException::class.java) {
            HubWireJson.decodeString(
                StateDeltaWire.serializer(),
                """{"devices":"bad"}""",
                "state.delta",
            )
        }

        val coercedDefaults =
            HubConfigDecoder.decodeDeviceDefaults(
                    HubWireJson.parseObject(
                        """{"defaults":{"model":null,"compactWindow":null,"efforts":[null,{"model":"opus","level":"high"}]}}""",
                    ),
                )
                .defaults
        assertNull(coercedDefaults.model)
        assertNull(coercedDefaults.compactWindow)
        assertEquals(mapOf("opus" to "high"), coercedDefaults.efforts)
        assertThrows(HubFormatException::class.java) {
            HubConfigDecoder.decodeDeviceDefaults(
                HubWireJson.parseObject("""{"defaults":{"compactWindow":"not-a-number"}}"""),
            )
        }
    }

    @Test
    fun strictUnknownKeyGuardCoversStateAndRpcGoldenFixtures() {
        val stateWire =
            decodeStrict(
                StateWire.serializer(),
                "state_full.json",
                STATE_FULL_IGNORED_PATHS,
            )
        assertEquals(7L, stateWire.seq)
        assertEquals(2, stateWire.devices?.size)
        assertEquals(3, stateWire.conversations?.size)

        val deltaEmptyWire = decodeStrict(StateDeltaWire.serializer(), "state_delta_empty.json")
        assertEquals(3L, deltaEmptyWire.seq)

        val deltaPatchWire =
            decodeStrict(
                StateDeltaWire.serializer(),
                "state_delta_patch.json",
                STATE_DELTA_PATCH_IGNORED_PATHS,
            )
        assertEquals(8L, deltaPatchWire.seq)

        val deltaFullWire = decodeStrict(StateDeltaWire.serializer(), "state_delta_full.json")
        assertTrue(deltaFullWire.full)
        assertEquals(5L, deltaFullWire.seq)

        val modelsWire = decodeStrict(ModelChoicesWire.serializer(), "harnesscfg_models.json")
        val models =
            HubConfigDecoder.decodeModelsReply(parseFixture("harnesscfg_models.json")).choices
        assertEquals("high", modelsWire.orchestratorModels?.single()?.defaultEffort)
        assertEquals("high", models.orchestratorModels.single().defaultEffort)
        assertEquals(listOf("default" to "标准", "priority" to "Fast"), models.speeds)

        val defaultsWire =
            decodeStrict(
                DeviceDefaultsWire.serializer(),
                "harnesscfg_defaults.json",
                HARNESSCFG_DEFAULTS_IGNORED_PATHS,
            )
        val defaults =
            HubConfigDecoder.decodeDeviceDefaults(parseFixture("harnesscfg_defaults.json"))
        assertEquals("gemini-4-neon", defaultsWire.defaults?.model)
        assertEquals(
            listOf(200_000L, 300_000L, 400_000L, 500_000L, 600_000L, 800_000L, 1_000_000L),
            defaults.local?.compactWindows,
        )
        assertEquals(listOf(5, 10, 30, 60, 120, 0), defaults.local?.idleChoices)
        assertEquals(250_000L, defaults.defaults.autoCompactTokenLimit)
        assertNull(defaults.defaults.autoCompactPercent)
        assertTrue(defaults.defaults.autoCompactChoices.isEmpty())
        assertEquals("total", defaults.defaults.autoCompactTokenLimitScope)
        assertEquals("high", defaults.effort.inlineValue)
        assertEquals(7L, defaults.rev)
        val modelsReply = HubConfigDecoder.decodeModelsReply(parseFixture("harnesscfg_models.json"))
        assertEquals(listOf("low", "high"), modelsReply.effort?.inlineLevels)
        assertEquals(8L, modelsReply.rev)
        assertEquals("priority", defaults.defaults.speed)

        val accountsWire =
            decodeStrict(
                AccountsWire.serializer(),
                "accounts.json",
                ACCOUNTS_IGNORED_PATHS,
            )
        val accounts = HubAccountsDecoder.decode(parseFixture("accounts.json"))
        assertEquals("Max", accountsWire.quota?.plan)
        assertEquals("Max", accounts.quota?.plan)
        assertEquals("42%", accounts.quota?.headline?.percent)
        assertEquals("已用 42%", accounts.quota?.windows?.single()?.percent)
        assertEquals("额外用量（本月）", accounts.quota?.extra?.label)
        assertEquals("剩余 $13.00", accounts.quota?.extra?.amount)
        assertEquals("已用 $7.00 / $20.00", accounts.quota?.extra?.detail)

        val dirWire = decodeStrict(DirPickerSnapshotWire.serializer(), "dirpicker.json")
        val dir = HubDevicesDecoder.decodeDirPickerSnapshot(parseFixture("dirpicker.json"))
        assertEquals("dp-1", dirWire.pickerId)
        assertEquals("dp-1", dir.pickerId)
        assertEquals(RemoteDirConfirmOutcome.Accept, dir.confirmOutcome)

        val harnessesWire =
            decodeStrict(
                HarnessesFixtureWire.serializer(),
                "system_harnesses.json",
                SYSTEM_HARNESSES_IGNORED_PATHS,
            )
        val harnesses = HarnessDesc.listOf(parseFixture("system_harnesses.json"))
        assertEquals(1, harnessesWire.harnesses?.size)
        val agy = harnesses.single()
        assertEquals("agy", agy.name)
        assertEquals(true, harnessesWire.harnesses?.single()?.caps?.effortStandalone)
        assertTrue(agy.caps.autoCompactLimit)
        assertEquals(listOf("asks-for-review"), agy.artifactReviewPolicies.map { it.value })
        assertEquals("harnessAgyReviewAsk", agy.artifactReviewPolicies.single().labelCode)

        // 验证 7 项 AGY 原生能力字段从合并后的 state_full.json 零损解码
        val richChat =
            HubChatDecoder.decodeSnapshot(parseFixture("state_full.json")).foregroundChat()!!
        assertEquals("end_turn", richChat.state.stopReason)
        assertEquals("plan", richChat.state.mode.native)
        assertEquals("mode", richChat.state.configOptions.single().id)
        assertEquals("high", richChat.state.todos?.entries?.single()?.priority)
        assertEquals("500", richChat.state.usage.thoughtTokens)
        assertEquals(500L, richChat.state.usage.totalThoughtTokens)
        assertEquals(500L, richChat.state.usage.turns.single().thoughtTokens)
    }

    @Test
    fun orchestratorDefaultEffortFollowsHubModelDefinition() {
        val mediumDefault =
            HubOrchestratorModel(
                value = "gemini-3-flash",
                label = "Gemini 3 Flash",
                id = "gemini-3-flash",
                effortLevels = listOf("low", "medium", "high"),
                defaultEffort = "medium",
            )
        assertEquals("medium", defaultEffortForModel(mediumDefault, ""))
        assertEquals("medium", defaultEffortForModel(mediumDefault, "unsupported"))
        assertEquals("low", defaultEffortForModel(mediumDefault, "low"))

        val missingDefault = mediumDefault.copy(defaultEffort = "")
        assertEquals("high", defaultEffortForModel(missingDefault, ""))
        val noHighDefault =
            mediumDefault.copy(effortLevels = listOf("low", "medium"), defaultEffort = "")
        assertEquals("low", defaultEffortForModel(noHighDefault, ""))
    }

    @Test
    fun productionAndStrictContractJsonProtectOptionalFieldAndRequiredHarness() {
        assertFalse(HubWireJson.json.configuration.encodeDefaults)
        assertTrue(HubWireJson.json.configuration.ignoreUnknownKeys)
        assertTrue(HubWireJson.json.configuration.coerceInputValues)

        assertFalse(HubWireJson.strictContractJson.configuration.encodeDefaults)
        assertFalse(HubWireJson.strictContractJson.configuration.ignoreUnknownKeys)
        assertFalse(HubWireJson.strictContractJson.configuration.coerceInputValues)

        // 严格契约配置拒绝未知字段与向非空字段写入显式 null（禁止静默回落默认值）
        assertThrows(SerializationException::class.java) {
            HubWireJson.strictContractJson.decodeFromString(
                PrefsWire.serializer(),
                """{"dark":true,"unknown_field":1}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            HubWireJson.strictContractJson.decodeFromString(
                PrefsWire.serializer(),
                """{"auto_load_remote_images":null}""",
            )
        }

        // 生产 encodeDefaults = false 下，必填 harness 字段仍强制写出
        val setDefaults =
            HubWireJson.encodeObject(
                SetDefaultsParamsWire.serializer(),
                SetDefaultsParamsWire(backend = "r-1", harness = "agy"),
            )
        assertEquals(JsonPrimitive("agy"), setDefaults["harness"])

        val convOpenEmptyHarness =
            HubWireJson.encodeObject(
                ConvOpenParamsWire.serializer(),
                ConvOpenParamsWire(backend = "r-1", id = "abcd1234", harness = ""),
            )
        assertEquals(JsonPrimitive(""), convOpenEmptyHarness["harness"])

        val convNewEmptyHarness =
            HubWireJson.encodeObject(
                ConvNewParamsWire.serializer(),
                ConvNewParamsWire(backend = "r-1", harness = ""),
            )
        assertEquals(JsonPrimitive(""), convNewEmptyHarness["harness"])

        val bgSendEmptyHarness =
            HubWireJson.encodeObject(
                BgOpenAndSendParamsWire.serializer(),
                BgOpenAndSendParamsWire(backend = "r-1", harness = ""),
            )
        assertEquals(JsonPrimitive(""), bgSendEmptyHarness["harness"])

        // OptionalField.Absent 局部补丁不写出未改字段，防止误清对端已有值
        val partialDelta =
            HubWireJson.encodeObject(
                StateDeltaWire.serializer(),
                StateDeltaWire(
                    seq = 12L,
                    baseSeq = 11L,
                    problem = OptionalField.Present("reconnecting"),
                ),
            )
        assertEquals(JsonPrimitive("reconnecting"), partialDelta["problem"])
        for (omitted in
            listOf(
                "devices",
                "listed",
                "backend",
                "sessions",
                "foreground_conv_id",
                "conversations",
                "side",
            )) {
            assertFalse("OptionalField.Absent 字段 $omitted 不应写出", omitted in partialDelta)
        }

        val partialChat =
            HubWireJson.encodeObject(
                ChatWire.serializer(),
                ChatWire(
                    convId = "c-1",
                    commands = OptionalField.Present(emptyList()),
                ),
            )
        assertEquals(JsonArray(emptyList()), partialChat["commands"])
        for (omitted in
            listOf(
                "composer",
                "tasks",
                "todos",
                "artifacts",
                "swarm",
                "agent_tree",
                "workflows",
                "crew_records",
                "swarm_crew",
                "prompts",
                "raw_queued",
            )) {
            assertFalse("未修改的 OptionalField $omitted 不应写出", omitted in partialChat)
        }

        // 局部补丁反序列化后，未出现键保持 Absent，不覆盖既有值；显式 null / [] 区分于 Absent
        val decodedPartial =
            HubWireJson.strictContractJson.decodeFromString(
                StateDeltaWire.serializer(),
                """{"seq":13,"base_seq":12,"problem":null,"sessions":[]}""",
            )
        assertTrue(decodedPartial.devices.isAbsent)
        assertTrue(decodedPartial.conversations.isAbsent)
        assertTrue(decodedPartial.foregroundConvId.isAbsent)
        assertTrue(decodedPartial.problem.isPresent)
        assertNull(decodedPartial.problem.valueOrNull())
        assertEquals(OptionalField.Present(emptyList<SessionWire>()), decodedPartial.sessions)
    }

    @Test
    fun optionalFieldSerializerFailsClosedWhenSerializingAbsent() {
        val encodeDefaultsJson = kotlinx.serialization.json.Json { encodeDefaults = true }
        val err =
            assertThrows(SerializationException::class.java) {
                encodeDefaultsJson.encodeToString(OptionalSample.serializer(), OptionalSample())
            }
        assertTrue(
            "序列化 OptionalField.Absent 必须 fail-closed 报错（实际：${err.message}）",
            err.message.orEmpty().contains("OptionalField.Absent"),
        )
    }

    @Test
    fun hostKeyFetchAndProbeParamsWireFollowPinnedTofuContract() {
        val fetchParams =
            HubWireJson.encodeObject(
                FetchHostKeyParamsWire.serializer(),
                FetchHostKeyParamsWire(target = "me@example.com:2222"),
            )
        assertEquals(JsonPrimitive("me@example.com:2222"), fetchParams["target"])
        assertEquals(1, fetchParams.size)

        val hostKeyInfo =
            HubWireJson.strictContractJson.decodeFromString(
                HostKeyInfoWire.serializer(),
                """{"target":"me@example.com:2222","host_key":"hk-b64","fingerprint":"SHA256:abc","algorithm":"ssh-ed25519"}""",
            )
        assertEquals("me@example.com:2222", hostKeyInfo.target)
        assertEquals("hk-b64", hostKeyInfo.hostKey)
        assertEquals("SHA256:abc", hostKeyInfo.fingerprint)
        assertEquals("ssh-ed25519", hostKeyInfo.algorithm)

        val probeWithoutKey =
            HubWireJson.encodeObject(
                ProbeParamsWire.serializer(),
                ProbeParamsWire(target = "me@example.com", expected = "hk-b64"),
            )
        assertEquals(JsonPrimitive("me@example.com"), probeWithoutKey["target"])
        assertEquals(JsonPrimitive("hk-b64"), probeWithoutKey["expected"])
        assertFalse("key 为 null 时应省略", "key" in probeWithoutKey)

        val probeWithKey =
            HubWireJson.encodeObject(
                ProbeParamsWire.serializer(),
                ProbeParamsWire(target = "me@example.com", expected = "hk-b64", key = "k-1"),
            )
        assertEquals(JsonPrimitive("hk-b64"), probeWithKey["expected"])
        assertEquals(JsonPrimitive("k-1"), probeWithKey["key"])
    }

    @Test
    fun coreSettingsAndFastGuiEndpointWireDecodeStrictlyAndShareConversion() {
        val strictCore =
            HubWireJson.strictContractJson.decodeFromString(
                CoreSettingsWire.serializer(),
                """
                {
                  "default_harness": "agy",
                  "default_harness_set": true,
                  "auto_title": false,
                  "auto_title_set": true,
                  "next_suggestion": false,
                  "next_suggestion_set": true,
                  "default_cwd": "/workspace/app",
                  "idle_minutes": 30,
                  "idle_minutes_set": true,
                  "thinking_translate_enabled": true,
                  "thinking_translate_base_url": "https://translate.example.com/v1",
                  "thinking_translate_model": "mini",
                  "thinking_translate_reasoning_effort": "none",
                  "thinking_translate_has_key": true,
                  "thinking_translate_key_rev": 4,
                  "fastgui_enabled": true,
                  "fastgui_active_id": "ep-primary",
                  "fastgui_max_turns": 60,
                  "fastgui_endpoints": [
                    {
                      "id": "ep-primary",
                      "name": "Primary",
                      "base_url": "https://vision.example.com/v1",
                      "model": "vision-v1",
                      "reasoning_effort": "low",
                      "has_key": true,
                      "key_rev": 2
                    }
                  ]
                }
                """
                    .trimIndent(),
            )
        assertEquals("agy", strictCore.defaultHarness)
        assertTrue(strictCore.defaultHarnessSet)
        assertEquals("/workspace/app", strictCore.defaultCwd)
        assertTrue(strictCore.fastguiEnabled)
        assertEquals("none", strictCore.thinkingTranslateReasoningEffort)
        assertEquals("ep-primary", strictCore.fastguiActiveId)
        assertEquals(60, strictCore.fastguiMaxTurns)
        assertEquals(1, strictCore.fastguiEndpoints?.size)
        val epWire = strictCore.fastguiEndpoints!!.single()
        assertEquals("ep-primary", epWire.id)
        assertEquals("Primary", epWire.name)
        assertEquals("https://vision.example.com/v1", epWire.baseUrl)
        assertEquals("vision-v1", epWire.model)
        assertEquals("low", epWire.reasoningEffort)
        assertTrue(epWire.hasKey)
        assertEquals(2L, epWire.keyRev)

        // parseCoreSettingsReply shares CoreSettingsWire directly.
        val parsed =
            parseCoreSettingsReply(
                HubWireJson.parseObject(
                    """
                    {
                      "default_harness": "agy",
                      "default_harness_set": true,
                      "auto_title": true,
                      "idle_minutes": 15,
                      "next_suggestion": true,
                      "fastgui_enabled": true,
                      "fastgui_active_id": "ep-1",
                      "fastgui_max_turns": 45,
                      "fastgui_endpoints": [
                        {"id": "", "name": "Ignored", "base_url": "https://x", "model": "m"},
                        {"id": "ep-1", "name": "Main", "base_url": "https://a.example.com/v1", "model": "v1", "reasoning_effort": "low", "has_key": true, "key_rev": 3},
                        {"id": "ep-1", "name": "Dup", "base_url": "https://b.example.com/v1", "model": "v2"}
                      ]
                    }
                    """
                        .trimIndent(),
                ),
            )
        assertTrue(parsed.fastguiReady)
        assertEquals("ep-1", parsed.activeFastGuiEndpoint?.id)
        assertEquals(1, parsed.fastguiEndpoints.size)
        assertEquals("Main", parsed.fastguiEndpoints.single().name)
        assertEquals(45, parsed.fastguiMaxTurns)

        // DeviceWire nests CoreSettingsWire under settings and rejects legacy flat keys in strict
        // mode.
        val snap =
            HubDevicesDecoder.decodeSnapshot(
                HubWireJson.parseObject(
                    """
                    {
                      "seq": 10,
                      "backend": "dev-1",
                      "listed": "dev-1",
                      "devices": [
                        {
                          "id": "dev-1",
                          "name": "Host",
                          "target": "u@h",
                          "home": "/home/u",
                          "settings_ready": true,
                          "settings": {
                            "default_harness": "agy",
                            "thinking_translate_reasoning_effort": "low",
                            "fastgui_enabled": true,
                            "fastgui_active_id": "ep-2",
                            "fastgui_max_turns": 80,
                            "fastgui_endpoints": [
                              {"id": "ep-2", "name": "Backup", "base_url": "https://backup.example.com/v1", "model": "v2", "reasoning_effort": "none", "has_key": false, "key_rev": 0}
                            ]
                          }
                        }
                      ]
                    }
                    """
                        .trimIndent(),
                ),
            )
        val devSettings = snap.coreSettingsByBackend["dev-1"]!!
        assertEquals("low", devSettings.thinkingTranslateReasoningEffort)
        assertTrue(devSettings.fastguiReady)
        assertEquals("Backup", devSettings.activeFastGuiEndpoint?.name)
        assertEquals("none", devSettings.activeFastGuiEndpoint?.reasoningEffort)
        assertEquals(80, devSettings.fastguiMaxTurns)
        assertFalse(devSettings.copy(fastguiActiveId = "").fastguiReady)
        assertFalse(devSettings.copy(fastguiEnabled = false).fastguiReady)

        assertThrows(SerializationException::class.java) {
            HubWireJson.strictContractJson.decodeFromString(
                DeviceWire.serializer(),
                """{"id":"dev-1","fastgui_enabled":true}""",
            )
        }
    }

    @Test
    fun decodeBase64ValidatesAndWrapsInvalidInputInHubFormatException() {
        assertArrayEquals(ByteArray(0), HubWireJson.decodeBase64(null))
        assertArrayEquals(ByteArray(0), HubWireJson.decodeBase64(""))
        assertArrayEquals("png".toByteArray(), HubWireJson.decodeBase64("cG5n"))

        for (malformed in listOf("not!base64***", "a", "a===", "cG5n\n")) {
            val err =
                assertThrows("应拒绝畸形 base64：$malformed", HubFormatException::class.java) {
                    HubWireJson.decodeBase64(malformed)
                }
            assertTrue("异常消息应说明 base64 格式无效：${err.message}", err.message!!.contains("valid base64"))
        }
    }

    @Test
    fun strictContractCoversAllChatWireTypedHoles() {
        val chatJson =
            """
            {
              "conv_id": "c-s9",
              "backend": "dev-1",
              "session": "sess-9",
              "harness": "agy",
              "occupant": {
                "status": "busy",
                "waiting_for": "tool",
                "hands_over": true,
                "shared": true,
                "shared_note_code": "sharedAgy",
                "shared_note": "同步中",
                "app": "Antigravity",
                "harness": "agy",
                "device": "pc",
                "local": false
              },
              "handoff": {
                "title": "别处运行中",
                "summary": "桌面端正在处理此会话",
                "button": "接管",
                "enabled": true,
                "place": "pc"
              },
              "tasks": [
                {
                  "id": "task-1",
                  "type": "agent",
                  "kind": "workflow",
                  "description": "并行审查",
                  "command": "go test ./...",
                  "agent_type": "reviewer",
                  "tool_use_id": "tu-1",
                  "started_at": 1700000000000,
                  "ended_at": 1700000012000,
                  "state": "running",
                  "stopping": false,
                  "progress": "2/4",
                  "tool_uses": 7,
                  "summary": "已完成两项",
                  "error": "",
                  "workflow": {
                    "name": "review",
                    "tokens": 1200,
                    "phases": [
                      {
                        "key": "p1",
                        "agentIds": ["a1"],
                        "title": "扫描",
                        "total": 2,
                        "running": 1,
                        "done": 1,
                        "failed": 0,
                        "queued": ["a2"]
                      }
                    ]
                  },
                  "running": true,
                  "readable": true
                }
              ],
              "artifacts": [
                {
                  "name": "report.md",
                  "path": "/work/report.md",
                  "kind": "markdown",
                  "group": "docs",
                  "summary": "分析结论",
                  "userFacing": true,
                  "updatedAt": "2026-12-30T10:00:00Z",
                  "size": 2048,
                  "image": {"kind": "session", "file": "/s.jsonl", "ref": "1.0"}
                }
              ],
              "swarm": {
                "title": "清理计划",
                "members": [{"conversationId": "c-m1"}],
                "workingCount": 1,
                "alertCount": 0,
                "remoteUnsupported": false,
                "backend": "dev-1",
                "readError": ""
              },
              "agent_tree": {
                "mode": "tree",
                "boostKind": "",
                "title": "执行树",
                "hasNonSwarm": true,
                "totalNodes": 2,
                "activeCount": 1,
                "alertCount": 0,
                "activeLabel": "审查",
                "activeAction": "读取文件",
                "roots": [
                  {
                    "id": "r1",
                    "typeName": "explore",
                    "role": "reader",
                    "label": "探索者",
                    "harness": "agy",
                    "delegated": false,
                    "model": "gemini-3-flash",
                    "effort": "high",
                    "status": "running",
                    "killed": false,
                    "swarm": false,
                    "hasNonSwarmChild": true,
                    "activity": "grep",
                    "activityMsg": {"code": "activityReading", "args": {"n": 2}},
                    "activeCount": 1,
                    "startedAt": 1700000000000,
                    "endedAt": 0,
                    "statusText": "运行中",
                    "groupStatusText": "1 运行中",
                    "tone": "active",
                    "stageKind": "explore",
                    "pureSwarm": false,
                    "ongoing": true,
                    "waiting": false,
                    "hasWritableWorktree": true,
                    "dirtyWorktrees": 1
                  }
                ],
                "fallback": {
                  "watched": true,
                  "loaded": true,
                  "rev": 3,
                  "sessionId": "sess-9",
                  "mode": "tree",
                  "title": "执行树",
                  "totalNodes": 1,
                  "activeCount": 1,
                  "totalMessages": 1,
                  "filterChoices": [{"id": "all", "label": "全部"}],
                  "nodes": [
                    {
                      "id": "n1",
                      "parentId": "",
                      "depth": 0,
                      "label": "主控",
                      "access_mode": "write",
                      "worktree": {"path": "/wt", "branch": "feat/x", "dirty": true},
                      "workflow": {"name": "wf", "tokens": 50},
                      "failure": {"kind": "timeout", "text": "超时", "msg": {"code": "errTimeout"}},
                      "status": "running",
                      "ongoing": true
                    }
                  ],
                  "messages": [
                    {
                      "id": "m1",
                      "nodeId": "n1",
                      "fromId": "n1",
                      "fromLabel": "主控",
                      "toId": "n2",
                      "toLabel": "审查",
                      "kind": "handoff",
                      "title": "交接",
                      "preview": "请检查单测",
                      "timestamp": 1700000001000
                    }
                  ],
                  "alerts": [
                    {
                      "id": "al1",
                      "kind": "stalled",
                      "nodeId": "n1",
                      "label": "主控",
                      "detail": "等待响应",
                      "detailMsg": {"code": "alertWait"},
                      "since": 1700000002000,
                      "text": "停滞",
                      "severity": "warn"
                    }
                  ]
                }
              },
              "prompts": [
                {
                  "kind": "permission",
                  "request_id": "req-perm",
                  "tool_name": "Bash",
                  "input": {"command": "ls -la"},
                  "suggestions": [{"type": "addRules", "behavior": "allow"}],
                  "suggestion_lines": ["允许 ls"],
                  "suggestion_msgs": [{"code": "allowCmd", "args": {"cmd": "ls"}}],
                  "reason": "执行命令",
                  "agent_id": "a1",
                  "agent_label": "审查",
                  "agent_label_code": "agentReviewer",
                  "tool_use_id": "tu-2",
                  "is_plan": false,
                  "options": [
                    {"option_id": "allow-once", "name": "仅本次", "kind": "allow_once", "description": "允许一次"}
                  ],
                  "locations": [{"path": "/work/a.kt", "line": 12}],
                  "requested_perms": {"fileSystem": {"read": ["/work"]}},
                  "icon": "terminal",
                  "title": "运行命令",
                  "title_code": "toolRun",
                  "title_args": {"cmd": "ls"},
                  "phone_tool": "",
                  "path": "/work",
                  "act": "run",
                  "hint": "只读",
                  "outcome": "",
                  "has_detail": true,
                  "result_in_detail": false,
                  "detail_ver": "v1",
                  "swarm": false,
                  "live_output": true,
                  "exit_code": 0,
                  "file_activity": {"kind": "read", "start_line": 1, "end_line": 10, "total_lines": 50},
                  "gui_needs_user": false,
                  "delegated_task_id": "dt-1",
                  "delegated_harness": "codex",
                  "delegated_session": "ds-1",
                  "delegated_round": 2,
                  "delegated_title": "复核",
                  "delegated_access_mode": "read",
                  "delegated_worktree_path": "/wt-2",
                  "delegated_worktree_branch": "b-2",
                  "asks_input": false
                },
                {
                  "kind": "elicitation",
                  "request_id": "req-elicit",
                  "server": "mcp-demo",
                  "message": "填写参数",
                  "url": "https://example.com",
                  "fields": [
                    {
                      "key": "env",
                      "title": "环境",
                      "description": "目标环境",
                      "required": true,
                      "kind": "enum",
                      "choices": [{"value": "staging", "label": "预发"}],
                      "default": ["staging"],
                      "min": 1.0,
                      "max": 10.0,
                      "min_length": 1,
                      "max_length": 32,
                      "format": "uri"
                    }
                  ],
                  "requested_schema": {"type": "object"},
                  "asks_input": true
                },
                {
                  "kind": "ask_user_question",
                  "request_id": "req-q",
                  "questions": [
                    {
                      "answer_key": "q1",
                      "question": "选择方案？",
                      "header": "架构",
                      "options": [{"label": "A", "title": "方案 A", "detail": "简洁", "recommended": true}],
                      "multi_select": false,
                      "takes_notes": true
                    }
                  ]
                },
                {
                  "kind": "peer_hold",
                  "request_id": "req-peer",
                  "peer_from": "peer-a",
                  "peer_session": "ps-1",
                  "peer_harness": "codex",
                  "peer_cause": "unlisted",
                  "peer_preview": "已完成验证",
                  "peer_truncated": false,
                  "peer_can_deliver": true,
                  "peer_can_always": true,
                  "notice": "扣留消息",
                  "notice_code": "peerHold",
                  "notice_args": {"from": "peer-a"}
                }
              ],
              "items": [
                {
                  "full": true,
                  "items": [
                    {"kind": "user", "id": "u1", "text": "开始", "peer": "peer-a"},
                    {
                      "kind": "work",
                      "id": "w1",
                      "steps": [
                        {"kind": "thinking", "id": "th1", "text": "分析", "running": false, "seconds": 2, "live": true}
                      ]
                    }
                  ]
                },
                {
                  "step_patch": {
                    "id": "w1",
                    "updates": [
                      {
                        "index": 0,
                        "step": {
                          "kind": "thinking",
                          "id": "th1",
                          "text": "分析完成",
                          "running": false,
                          "seconds": 3
                        }
                      }
                    ],
                    "append": [
                      {
                        "kind": "tool",
                        "id": "t1",
                        "name": "Read",
                        "status": "success",
                        "has_detail": true,
                        "detail_ver": "d1",
                        "locations": [{"path": "/work/a.kt", "line": 7}]
                      }
                    ]
                  }
                }
              ]
            }
            """
                .trimIndent()
        val chatWire = STRICT_JSON.decodeFromString(ChatWire.serializer(), chatJson)
        assertEquals("busy", chatWire.occupant?.status?.valueOrNull())
        assertTrue(chatWire.occupant?.shared == true)
        assertEquals("别处运行中", chatWire.handoff?.title)
        assertEquals(1, chatWire.tasks.valueOrNull()?.size)
        assertEquals(true, chatWire.tasks.valueOrNull()?.single()?.readable)
        assertEquals("report.md", chatWire.artifacts.valueOrNull()?.single()?.name)
        assertEquals("清理计划", chatWire.swarm.valueOrNull()?.title)
        assertEquals("n1", chatWire.agentTree.valueOrNull()?.fallback?.nodes?.single()?.id)
        assertEquals(4, chatWire.prompts.valueOrNull()?.size)
        assertEquals(2, chatWire.items?.size)
        assertEquals("th1", chatWire.items?.get(1)?.stepPatch?.updates?.single()?.step?.id)
        assertEquals("t1", chatWire.items?.get(1)?.stepPatch?.append?.single()?.id)

        // OccupantWire.status 三态：缺失 -> UNKNOWN；显式 null -> 无占用
        val missingStatus =
            STRICT_JSON.decodeFromString(OccupantWire.serializer(), """{"hands_over":true}""")
        assertTrue(missingStatus.status.isAbsent)
        assertEquals(Occupant.UNKNOWN, missingStatus.toOccupant()?.status)
        val explicitNullStatus =
            STRICT_JSON.decodeFromString(OccupantWire.serializer(), """{"status":null}""")
        assertTrue(explicitNullStatus.status.isPresent)
        assertNull(explicitNullStatus.toOccupant())

        // BackgroundInfoWire.prompts + unattended
        val bgWire =
            STRICT_JSON.decodeFromString(
                BackgroundInfoWire.serializer(),
                """{"conv_id":"bg-1","backend":"dev-1","busy":true,"prompts":[{"kind":"permission","request_id":"p1","tool_name":"Bash"}],"unattended":{"run_id":"run-1","name":"巡检","source":"cron","only_on_change":true}}""",
            )
        assertEquals("p1", bgWire.prompts?.single()?.requestId)
        assertEquals("run-1", bgWire.unattended?.runId)

        // PhoneReplyParamsWire.response（成功、错误、空通知三类 MCP JSON-RPC 应答）
        val okReply =
            HubConvParams.phoneReplyParams(
                "dev-1",
                "req-1",
                buildJsonObject {
                    put("jsonrpc", "2.0")
                    put("id", 7)
                    put("result", buildJsonObject { put("ok", true) })
                },
            )
        val okDecoded =
            STRICT_JSON.decodeFromJsonElement(PhoneReplyParamsWire.serializer(), okReply)
        assertEquals("2.0", okDecoded.response.jsonrpc)
        assertEquals(JsonPrimitive(7), okDecoded.response.id)
        assertEquals(JsonPrimitive(true), okDecoded.response.result?.get("ok"))

        val errReply =
            HubConvParams.phoneReplyParams(
                "dev-1",
                "req-2",
                buildJsonObject {
                    put("jsonrpc", "2.0")
                    put("id", "s-2")
                    put(
                        "error",
                        buildJsonObject {
                            put("code", -32602)
                            put("message", "bad params")
                            put("data", "detail")
                        },
                    )
                },
            )
        val errDecoded =
            STRICT_JSON.decodeFromJsonElement(PhoneReplyParamsWire.serializer(), errReply)
        assertEquals(-32602, errDecoded.response.error?.code)
        assertEquals("bad params", errDecoded.response.error?.message)

        val emptyReply = HubConvParams.phoneReplyParams("dev-1", "req-3", JsonObject(emptyMap()))
        val emptyDecoded =
            STRICT_JSON.decodeFromJsonElement(PhoneReplyParamsWire.serializer(), emptyReply)
        assertNull(emptyDecoded.response.jsonrpc)
        assertNull(emptyDecoded.response.result)
        assertNull(emptyDecoded.response.error)

        // BgOpenAndSendParamsWire.rules：直接严格解码 Go 侧 helper/testdata/unattended-rules.json
        val rulesFile = File("../helper/testdata/unattended-rules.json")
        assertTrue("${rulesFile.absolutePath} 不存在", rulesFile.isFile)
        val rulesWire =
            STRICT_JSON.decodeFromString(PermissionRulesWire.serializer(), rulesFile.readText())
        assertTrue(rulesWire.deny.orEmpty().isNotEmpty())
        assertTrue(rulesWire.allow.orEmpty().isNotEmpty())
        val bgParams =
            HubConvParams.bgOpenAndSendParams(
                HubBackgroundSendSpec(
                    backend = "dev-1",
                    harness = "agy",
                    text = "巡检",
                    rules = HubWireJson.parseObject(rulesFile.readText()),
                    unattended = HubUnattendedSpec(runId = "r-1", name = "每日巡检", source = "cron"),
                ),
            )
        val bgParamsDecoded =
            STRICT_JSON.decodeFromJsonElement(BgOpenAndSendParamsWire.serializer(), bgParams)
        assertEquals(rulesWire, bgParamsDecoded.rules)
        assertEquals("r-1", bgParamsDecoded.unattended?.runId)

        // AnswerPromptParamsWire.reply：覆盖全部 7 种 PermissionReply
        val replies =
            listOf(
                PermissionReply.Allow to "allow",
                PermissionReply.AllowAlways to "allow_always",
                PermissionReply.Deny(feedback = "拒绝原因", optionId = "opt-deny") to "deny",
                PermissionReply.ApprovePlan(mode = "auto") to "approve_plan",
                PermissionReply.Answer(
                    answers = mapOf("q1" to "A"),
                    notes = mapOf("q1" to "备注"),
                ) to "answer",
                PermissionReply.SelectOption("opt-1") to "select_option",
                PermissionReply.Clarify(
                    answers = mapOf("q2" to "补充"),
                    notes = mapOf("q2" to "注"),
                ) to "clarify",
            )
        for ((reply, expectedKind) in replies) {
            val encoded = HubConvParams.answerParams("req-$expectedKind", reply)
            val decoded =
                STRICT_JSON.decodeFromJsonElement(AnswerPromptParamsWire.serializer(), encoded)
            assertEquals("req-$expectedKind", decoded.requestId)
            assertEquals(expectedKind, decoded.reply.kind)
        }

        // 其余相关强类型 wire（HandoffResultWire / TaskOutputReplyWire / ArtifactContentWire /
        // SwarmPageWire / SubagentPageWire）
        assertTrue(
            STRICT_JSON.decodeFromString(
                    HandoffResultWire.serializer(),
                    """{"handed":true,"status":"taken"}""",
                )
                .handed,
        )
        assertTrue(
            STRICT_JSON.decodeFromString(
                    TaskOutputReplyWire.serializer(),
                    """{"got":true,"text":"ok","total_bytes":2,"truncated":false}""",
                )
                .got,
        )
        assertEquals(
            "a.md",
            STRICT_JSON.decodeFromString(
                    ArtifactContentWire.serializer(),
                    """{"name":"a.md","path":"/a.md","content":"# Hi","size":4,"truncated":false}""",
                )
                .name,
        )
        val swarmPage =
            STRICT_JSON.decodeFromString(
                SwarmPageWire.serializer(),
                """{"watched":true,"loaded":true,"rev":2,"id":"sw-1","title":"协同","head":5,"channels":[{"name":"general","topic":"主频道"}],"messages":[{"seq":1,"agent":"coordinator","text":"开始","control":{"op":"create","channel":"general","members":["a"]},"tokens":[{"kind":"text","text":"开始"}]}]}""",
            )
        assertEquals("sw-1", swarmPage.id)
        val subagentPage =
            STRICT_JSON.decodeFromString(
                SubagentPageWire.serializer(),
                """{"meta":{"agent_id":"sub-1","agent_type":"explore","description":"搜索","finished":true},"outcome":"done","error_msg":{"code":"ok"},"items":[{"kind":"answer","id":"a1","text":"完成"}]}""",
            )
        assertEquals("sub-1", subagentPage.meta?.agentId)
    }

    @Test
    fun strictContractCoversAllProcessWireTypedHoles() {
        // 1. PhoneToolCatalog 全量工具定义严格解码为 PhoneToolDefinitionWire
        val strictTools =
            PhoneToolCatalog.definitions.map { def ->
                STRICT_JSON.decodeFromJsonElement(PhoneToolDefinitionWire.serializer(), def)
            }
        assertTrue("手机工具清单不应为空", strictTools.isNotEmpty())
        assertEquals(PhoneToolCatalog.wireDefinitions, strictTools)

        // 2. PhoneConfigSpec.tools
        val spec =
            PhoneConfigSpec(
                phone = true,
                tools = strictTools,
                instructions = "inst",
                device = "Pixel",
                deviceId = "dev-phone",
                keepAlive = true,
            )
        val specObj = HubWireJson.encodeObject(PhoneConfigSpec.serializer(), spec)
        val specDecoded = STRICT_JSON.decodeFromJsonElement(PhoneConfigSpec.serializer(), specObj)
        assertEquals(spec, specDecoded)

        // 3. PhoneSetConfigParamsWire.tools
        val setConfig =
            PhoneSetConfigParamsWire(
                enabled = true,
                tools = strictTools.take(2),
                instructions = "inst",
                device = "Pixel",
                deviceId = "dev-phone",
                keepAlive = true,
            )
        val setConfigObj =
            HubWireJson.encodeObject(PhoneSetConfigParamsWire.serializer(), setConfig)
        val setConfigDecoded =
            STRICT_JSON.decodeFromJsonElement(PhoneSetConfigParamsWire.serializer(), setConfigObj)
        assertEquals(setConfig, setConfigDecoded)

        // 4. PhoneSyncNotificationsParamsWire.items（含零值 @EncodeDefault(ALWAYS) 字段校验）
        val syncParams =
            PhoneSyncNotificationsParamsWire(
                backend = "dev-1",
                deviceId = "dev-phone",
                device = "Pixel",
                archiveId = "arch-1",
                items =
                    listOf(
                        PhoneNotificationItemWire(
                            seq = 0L,
                            dedupKey = "",
                            sbnKey = "0|com.example|1|null|100",
                            pkg = "com.example",
                            postTime = 0L,
                            title = "提醒",
                            body = "内容",
                            ongoing = false,
                            category = "msg",
                        ),
                    ),
            )
        val syncObj =
            HubWireJson.encodeObject(PhoneSyncNotificationsParamsWire.serializer(), syncParams)
        val firstItem = syncObj["items"]!!.jsonArray.single().jsonObject
        for (requiredZeroKey in
            listOf("seq", "dedup_key", "sbn_key", "pkg", "post_time", "ongoing")) {
            assertTrue("通知条目必须显式写出 $requiredZeroKey", requiredZeroKey in firstItem)
        }
        val syncDecoded =
            STRICT_JSON.decodeFromJsonElement(
                PhoneSyncNotificationsParamsWire.serializer(),
                syncObj,
            )
        assertEquals(syncParams, syncDecoded)

        // 5. InitParamsWire.phoneTools
        val initObj =
            ZetaHubProtocol.encodeInit(
                id = 1L,
                config =
                    HubInitConfig(
                        dir = "/data/zeta",
                        device = "Pixel",
                        deviceId = "dev-phone",
                        lang = "zh-Hans",
                        phoneConfig = spec.copy(tools = strictTools.take(2)),
                    ),
            )
        val initDecoded = STRICT_JSON.decodeFromJsonElement(InitRequestWire.serializer(), initObj)
        assertEquals(2, initDecoded.params.phoneTools.size)
        assertTrue(initDecoded.params.phone)

        // 6. CallRequestWire<T> 泛型强类型 params
        val callObj =
            ZetaHubProtocol.encodeCall(
                id = 42L,
                callMethod = "state.delta",
                serializer = StateDeltaParamsWire.serializer(),
                params = StateDeltaParamsWire(since = 7L, cursor = "cur-7"),
            )
        val callDecoded =
            STRICT_JSON.decodeFromJsonElement(
                CallRequestWire.serializer(StateDeltaParamsWire.serializer()),
                callObj,
            )
        assertEquals(42L, callDecoded.id)
        assertEquals("state.delta", callDecoded.call)
        assertEquals(StateDeltaParamsWire(since = 7L, cursor = "cur-7"), callDecoded.params)

        // 7. EventWire 含 prompts / unattended / payload（PhoneEventPayloadWire）
        val eventWire =
            STRICT_JSON.decodeFromString(
                EventWire.serializer(),
                """{"type":"phone.call","conv_id":"c-1","backend":"dev-1","prompts":[{"kind":"permission","request_id":"p-ev","tool_name":"Read"}],"unattended":{"run_id":"u-1","name":"定时","source":"schedule"},"payload":{"type":"phone.call","request_id":"pr-1","host_key":"hk-1","message":{"jsonrpc":"2.0","id":1,"method":"tools/call"}}}""",
            )
        assertEquals("p-ev", eventWire.prompts?.single()?.requestId)
        assertEquals("u-1", eventWire.unattended?.runId)
        assertEquals("pr-1", eventWire.payload?.requestId)
    }

    @Test
    fun strictContractRejectsUnknownKeysInTypedChatAndProcessWire() {
        val chatBadPayloads =
            listOf(
                "ChatWire.occupant" to
                    """{"conv_id":"c1","occupant":{"status":"idle","drift":1}}""",
                "ChatWire.handoff" to """{"conv_id":"c1","handoff":{"title":"t","drift":1}}""",
                "ChatWire.tasks" to """{"conv_id":"c1","tasks":[{"id":"t1","drift":1}]}""",
                "ChatWire.artifacts" to """{"conv_id":"c1","artifacts":[{"name":"a","drift":1}]}""",
                "ChatWire.swarm" to """{"conv_id":"c1","swarm":{"title":"s","drift":1}}""",
                "ChatWire.agent_tree.fallback" to
                    """{"conv_id":"c1","agent_tree":{"fallback":{"title":"f","drift":1}}}""",
                "ChatWire.prompts" to
                    """{"conv_id":"c1","prompts":[{"kind":"permission","request_id":"r1","drift":1}]}""",
                "ItemsChangeWire.items" to
                    """{"conv_id":"c1","items":[{"full":true,"items":[{"kind":"user","id":"u1","drift":1}]}]}""",
                "StepPatchUpdateWire.step" to
                    """{"conv_id":"c1","items":[{"step_patch":{"id":"w1","updates":[{"index":0,"step":{"kind":"tool","id":"t1","drift":1}}]}}]}""",
                "StepPatchWire.append" to
                    """{"conv_id":"c1","items":[{"step_patch":{"id":"w1","append":[{"kind":"thinking","id":"th1","drift":1}]}}]}""",
            )
        for ((label, payload) in chatBadPayloads) {
            assertThrows("$label 出现未知字段时严格模式必须失败", SerializationException::class.java) {
                STRICT_JSON.decodeFromString(ChatWire.serializer(), payload)
            }
        }

        assertThrows(SerializationException::class.java) {
            STRICT_JSON.decodeFromString(
                BackgroundInfoWire.serializer(),
                """{"conv_id":"bg1","prompts":[{"kind":"permission","request_id":"r1","drift":1}]}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            STRICT_JSON.decodeFromString(
                PhoneReplyParamsWire.serializer(),
                """{"backend":"d1","request_id":"r1","response":{"jsonrpc":"2.0","drift":1}}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            STRICT_JSON.decodeFromString(
                BgOpenAndSendParamsWire.serializer(),
                """{"backend":"d1","harness":"agy","rules":{"deny":[],"drift":1}}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            STRICT_JSON.decodeFromString(
                AnswerPromptParamsWire.serializer(),
                """{"request_id":"r1","reply":{"kind":"allow","drift":1}}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            STRICT_JSON.decodeFromString(
                PhoneConfigSpec.serializer(),
                """{"phone":true,"tools":[{"name":"screen","drift":1}]}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            STRICT_JSON.decodeFromString(
                PhoneSetConfigParamsWire.serializer(),
                """{"enabled":true,"tools":[{"name":"screen","inputSchema":{"type":"object","properties":{},"drift":1}}]}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            STRICT_JSON.decodeFromString(
                PhoneSyncNotificationsParamsWire.serializer(),
                """{"backend":"d1","device_id":"p1","device":"P","items":[{"seq":1,"drift":1}]}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            STRICT_JSON.decodeFromString(
                InitParamsWire.serializer(),
                """{"protocol":${ZetaHubProtocol.PROTOCOL_VERSION},"dir":"/d","device":"P","phone_tools":[{"name":"screen","annotations":{"readOnlyHint":true,"drift":1}}]}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            STRICT_JSON.decodeFromString(
                CallRequestWire.serializer(StateDeltaParamsWire.serializer()),
                """{"method":"call","id":1,"call":"state.delta","params":{"since":0,"drift":1}}""",
            )
        }
    }

    private fun parseFixture(name: String): JsonObject = HubWireJson.parseObject(readFixture(name))

    private fun <T> decodeStrict(
        serializer: KSerializer<T>,
        fixtureName: String,
        ignoredPaths: Set<String> = emptySet(),
    ): T {
        val raw = parseFixture(fixtureName)
        val hits = LinkedHashSet<String>()
        val filtered = stripIgnoredPaths(raw, ignoredPaths, "", hits)
        val unused = ignoredPaths - hits
        assertTrue("$fixtureName 中存在已失效的忽略路径例外：$unused", unused.isEmpty())
        return STRICT_JSON.decodeFromJsonElement(serializer, filtered)
    }

    private fun stripIgnoredPaths(
        element: JsonElement,
        ignoredPaths: Set<String>,
        prefix: String,
        hits: MutableSet<String>,
    ): JsonElement =
        when (element) {
            is JsonObject -> stripObject(element, ignoredPaths, prefix, hits)
            is JsonArray -> stripArray(element, ignoredPaths, prefix, hits)
            else -> element
        }

    private fun stripObject(
        obj: JsonObject,
        ignoredPaths: Set<String>,
        prefix: String,
        hits: MutableSet<String>,
    ): JsonObject {
        val out = LinkedHashMap<String, JsonElement>(obj.size)
        for ((key, value) in obj) {
            val path = if (prefix.isEmpty()) key else "$prefix.$key"
            if (path in ignoredPaths) {
                hits.add(path)
                continue
            }
            out[key] = stripIgnoredPaths(value, ignoredPaths, path, hits)
        }
        return JsonObject(out)
    }

    private fun stripArray(
        arr: JsonArray,
        ignoredPaths: Set<String>,
        prefix: String,
        hits: MutableSet<String>,
    ): JsonArray {
        val elemPrefix = "$prefix[]"
        return JsonArray(arr.map { stripIgnoredPaths(it, ignoredPaths, elemPrefix, hits) })
    }

    private companion object {
        val STRICT_JSON = HubWireJson.strictContractJson

        val STATE_FULL_IGNORED_PATHS = emptySet<String>()

        val STATE_DELTA_PATCH_IGNORED_PATHS = emptySet<String>()

        val HARNESSCFG_DEFAULTS_IGNORED_PATHS = emptySet<String>()

        val ACCOUNTS_IGNORED_PATHS =
            setOf(
                "draft",
            )

        val SYSTEM_HARNESSES_IGNORED_PATHS =
            setOf(
                "harnesses[].fallback_models",
                "harnesses[].model_efforts",
            )
    }
}
