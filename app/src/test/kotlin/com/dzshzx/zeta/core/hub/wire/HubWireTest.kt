package com.dzshzx.zeta.core.hub.wire

import com.dzshzx.zeta.core.DraftFile
import com.dzshzx.zeta.core.DraftImage
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.hub.ChatOmittedField
import com.dzshzx.zeta.core.hub.DeviceCheckResult
import com.dzshzx.zeta.core.hub.HubChatDecoder
import com.dzshzx.zeta.core.hub.HubComposerDecoder
import com.dzshzx.zeta.core.hub.HubConfigDecoder
import com.dzshzx.zeta.core.hub.HubConvParams
import com.dzshzx.zeta.core.hub.HubDevicesDecoder
import com.dzshzx.zeta.core.hub.HubFormatException
import com.dzshzx.zeta.core.hub.HubInitConfig
import com.dzshzx.zeta.core.hub.HubPrefsPatch
import com.dzshzx.zeta.core.hub.HubSessionDecoder
import com.dzshzx.zeta.core.hub.RemoteDirConfirmOutcome
import com.dzshzx.zeta.core.hub.RemoteDirPickerStatus
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import com.dzshzx.zeta.core.hub.ZetaHubProtocol
import java.io.File
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 纯 JVM 验证 `core/hub/wire/` 的 `@Serializable` 协议层：
 * - [OptionalField] 三态语义（键缺失 `Absent`、显式 `null`、显式 `[]`/值）的编解码；
 * - 对齐 `hub/mobile/testdata/state_*.json` 全部黄金样本的强类型解码；
 * - 单一来源的 [LocalEnvSpec] 与 [SharedFolderSpec] 编码一致性（`init` 与 `local.*` 零漂移）；
 * - `dirpicker.*`、`probe.via`、`drafts.*`、`prefs.set` 与坏格式报错（[HubFormatException]）。
 */
class HubWireTest {
    private val fixtureDir = File("../hub/mobile/testdata")

    @Serializable
    private data class OptionalSample(
        val flag: OptionalField<Boolean?> = OptionalField.Absent,
        val items: OptionalField<List<String>?> = OptionalField.Absent,
        val label: OptionalField<String?> = OptionalField.Absent,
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
        assertEquals(3L, fullState.seq)
        assertEquals("c-1", fullState.foregroundConvId)
        assertEquals("dev-1", fullState.devices?.single()?.id)
        assertEquals(false, fullState.devices?.single()?.needsDebian)
        assertEquals("s1", fullState.sessions?.single()?.id)
        val fullChat = fullState.conversations!!.single()
        assertTrue(fullChat.commands.isPresent)
        assertTrue(fullChat.rawUsage.isPresent)
        assertNull(fullChat.rawUsage.valueOrNull())
        assertTrue(fullChat.rawQueued.isPresent)
        assertEquals("q1", fullChat.rawQueued.valueOrNull()?.single()?.uuid)

        val androidState =
            HubWireJson.decodeString(
                StateWire.serializer(),
                readFixture("state_android.json"),
                "state_android",
            )
        assertEquals(7L, androidState.seq)
        assertEquals("我的手机", androidState.localName)
        assertEquals(2, androidState.devices?.size)
        assertEquals(listOf(true, true), androidState.devices?.map { it.needsDebian })
        assertEquals(2, androidState.conversations?.size)
        assertEquals(listOf("s-old"), androidState.side?.draftsForgotten)

        val deltaAndroid =
            HubWireJson.decodeString(
                StateDeltaWire.serializer(),
                readFixture("state_delta_android.json"),
                "state_delta_android",
            )
        assertEquals(8L, deltaAndroid.seq)
        assertEquals(7L, deltaAndroid.baseSeq)
        assertFalse(deltaAndroid.full)
        assertEquals("eyJzIjo4fQ", deltaAndroid.cursor)
        assertTrue(deltaAndroid.localName.isPresent)
        assertEquals("新手机名", deltaAndroid.localName.valueOrNull())
        assertTrue(deltaAndroid.devices.isAbsent)
        assertTrue(deltaAndroid.sessions.isAbsent)
        assertTrue(deltaAndroid.foregroundConvId.isAbsent)
        assertEquals(listOf("c-9"), deltaAndroid.removedConvIds)
        val deltaChat = deltaAndroid.conversations.valueOrNull()!!.single()
        assertEquals("c-8", deltaChat.convId)
        assertTrue(deltaChat.commands.isAbsent)
        assertTrue(deltaChat.composer.isAbsent)
        assertTrue(deltaChat.rawUsage.isAbsent)
        assertTrue(deltaChat.tasks.isAbsent)
        assertTrue(deltaChat.todos.isAbsent)
        assertTrue(deltaChat.artifacts.isAbsent)
        assertTrue(deltaChat.swarm.isAbsent)
        assertTrue(deltaChat.prompts.isAbsent)
        assertTrue(deltaChat.rawQueued.isAbsent)

        val decodedChatPatch =
            HubChatDecoder.decodeDelta(
                ZetaHubProtocol.decodeDelta(
                    HubWireJson.parseObject(readFixture("state_delta_android.json")),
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

        val deltaPatch =
            HubWireJson.decodeString(
                StateDeltaWire.serializer(),
                readFixture("state_delta_patch.json"),
                "state_delta_patch",
            )
        assertEquals(4L, deltaPatch.seq)
        assertTrue(deltaPatch.sessions.isPresent)
        assertEquals("新标题", deltaPatch.sessions.valueOrNull()?.single()?.title)
        assertTrue(deltaPatch.devices.isAbsent)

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
    fun localEnvAndSharedFoldersShareSingleWireEncodingAcrossInitAndRpc() {
        val env =
            LocalEnvSpec(
                rootfs = "/data/local/zeta/rootfs",
                user = "zeta",
                uid = 1000,
                gid = 1000,
                home = "/home/zeta",
                defaultCwd = "/workspace",
                linuxName = "zeta-dev",
                androidUser = 0,
                displayName = "Xiaomi 17",
            )
        val folders = listOf(SharedFolderSpec(name = "Downloads", source = "/sdcard/Download"))

        val initReq =
            ZetaHubProtocol.encodeInit(
                id = 1L,
                config =
                    HubInitConfig(
                        dir = "/files/hub",
                        device = "Xiaomi 17",
                        localEnv = env,
                        sharedFolders = folders,
                        away = true,
                    ),
            )
        // 验证 stdio 请求中 method/id 顺序稳定（与协议及测试脚本约定一致）
        assertEquals(listOf("method", "id", "params"), initReq.keys.toList())
        val initParams = initReq["params"]!!.jsonObject
        val initLocalEnv = initParams["local_env"]!!.jsonObject
        val rpcLocalEnv = HubConvParams.localEnvParams(env)
        assertEquals("init 与 local.set_env 编码必须完全一致", initLocalEnv, rpcLocalEnv)
        assertFalse("默认值 android_user=0 应省略", "android_user" in rpcLocalEnv)
        assertFalse("空 busybox 应省略", "busybox" in rpcLocalEnv)
        assertEquals("zeta-dev", rpcLocalEnv["linux_name"]?.jsonPrimitive?.content)

        val initFolders = initParams["shared_folders"]!!.jsonArray
        val rpcFolders = HubConvParams.sharedFoldersParams(folders)["folders"]!!.jsonArray
        assertEquals("init 与 local.set_shared_folders 条目编码必须完全一致", initFolders, rpcFolders)
    }

    @Test
    fun prefsPatchUsesOptionalFieldTriStateForDark() {
        val untouched = HubConfigDecoder.encodePrefsPatch(HubPrefsPatch(autoUpdateCheck = false))
        assertFalse("darkSet=false 时必须省略 dark 键", "dark" in untouched)
        assertEquals(JsonPrimitive(false), untouched["auto_update_check"])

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
                    """{"dark":null,"auto_load_remote_images":true,"auto_update_check":false,"update_checked_at":42,"update_notified":3,"session_sort":"manual"}""",
                ),
            )
        assertNull(decodedPrefs.dark)
        assertTrue(decodedPrefs.autoLoadRemoteImages)
        assertFalse(decodedPrefs.autoUpdateCheck)
        assertEquals(42L, decodedPrefs.updateCheckedAt)
        assertEquals(3, decodedPrefs.updateNotified)
        assertEquals(SessionSort.Manual, decodedPrefs.sessionSort)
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
                    """{"id":"r-1","target":"u@h","home":"/home/u","via":"direct","host_key":"hk","default_harness":"codex","needs_debian":false}""",
                ),
            )!!
        assertEquals(RemoteHost.Via.Direct, added.host.via)
        assertEquals("codex", added.defaultHarness)
        assertFalse(added.needsDebian)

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
    }
}
