package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.DraftFile
import com.dzshzx.zeta.core.DraftImage
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.DraftFileWire
import com.dzshzx.zeta.core.hub.wire.DraftImageWire
import com.dzshzx.zeta.core.hub.wire.DraftRecordWire
import com.dzshzx.zeta.core.hub.wire.DraftSaveParamsWire
import com.dzshzx.zeta.core.hub.wire.DraftsReplyWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.ui.Fixtures
import java.util.concurrent.ConcurrentHashMap
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/** 内存草稿服务端：挂在 [InMemoryHubTransport] 上，让聊天页草稿单元测试穿过真实 `HubComposerOps` 与 `@Serializable` 编解码路径。 */
internal class InMemoryDraftServer {
    val records = ConcurrentHashMap<String, DraftRecord>()
    val images = ConcurrentHashMap<String, String>()

    fun install(transport: InMemoryHubTransport): InMemoryDraftServer = apply {
        transport
            .onCall("drafts.list") { replyJson() }
            .onCall("drafts.save") { params ->
                handleSave(params)
                replyJson()
            }
            .onCall("drafts.rekey") { params ->
                handleRekey(params.str("from").orEmpty(), params.str("to").orEmpty())
                replyJson()
            }
            .onCall("drafts.forget") { params ->
                params["keys"]?.jsonArray.orEmpty().forEach {
                    records.remove(it.jsonPrimitive.content)
                }
                replyJson()
            }
            .onCall("drafts.image") { params ->
                val data = images[params.str("id").orEmpty()].orEmpty()
                buildJsonObject { put("data", data) }
            }
    }

    private fun handleSave(params: JsonObject) {
        val wire = HubWireJson.decode(DraftSaveParamsWire.serializer(), params, "drafts.save")
        wire.images.forEach { img ->
            val data = img.data
            if (!data.isNullOrEmpty()) images[img.id] = data
        }
        val sel = wire.selection
        val record =
            DraftRecord(
                key = wire.key,
                text = wire.text,
                selectionStart = sel.getOrNull(0) ?: wire.text.length,
                selectionEnd = sel.getOrNull(1) ?: wire.text.length,
                images = wire.images.map { DraftImage(it.id, it.type, it.bytes) },
                files = wire.files.map { DraftFile(it.entry, it.label ?: it.entry) },
                at = wire.at ?: System.currentTimeMillis(),
            )
        if (record.isEmpty) records.remove(wire.key) else records[wire.key] = record
    }

    private fun handleRekey(from: String, to: String) {
        val existing = records.remove(from) ?: return
        records[to] = existing.copy(key = to)
    }

    private fun replyJson(): JsonObject {
        val drafts =
            records.values.map { rec ->
                DraftRecordWire(
                    key = rec.key,
                    text = rec.text,
                    selection = listOf(rec.selectionStart, rec.selectionEnd),
                    images = rec.images.map { DraftImageWire(it.id, it.mediaType, it.bytes) },
                    files = rec.files.map { DraftFileWire(it.entry, it.label) },
                    at = rec.at,
                )
            }
        val previews =
            records.entries.associate { (k, rec) ->
                k to rec.text.lineSequence().firstOrNull().orEmpty()
            }
        return HubWireJson.encodeObject(
            DraftsReplyWire.serializer(),
            DraftsReplyWire(drafts = drafts, previews = previews),
        )
    }
}

/** 构造一条完整前台对话 `ChatWire` JSON，并经 [InMemoryHubTransport.pushConversationsDelta] 推送。 */
internal fun InMemoryHubTransport.pushChat(
    convId: String,
    full: Boolean = true,
    backend: String = Backends.LOCAL,
    harness: String = Harnesses.CLAUDE,
    cwd: String = Fixtures.env.defaultCwd,
    extra: JsonObjectBuilder.() -> Unit = {},
) {
    val chat = buildJsonObject {
        put("conv_id", convId)
        put("backend", backend)
        put("harness", harness)
        put("cwd", cwd)
        put("key", convId)
        put("connected", true)
        extra()
    }
    pushConversationsDelta(listOf(chat), foregroundConvId = convId, full = full)
}

/** 把原始条目数组 JSON 包装成 `ChatWire.items` 的整份替换变更列表。 */
internal fun fullItemsChange(itemsJson: String): JsonArray = buildJsonArray {
    add(
        buildJsonObject {
            put("full", true)
            put("items", Json.parseToJsonElement(itemsJson).jsonArray)
        },
    )
}

/** 每轮一条提问、一段几行的回答。 */
internal fun chatTurns(prefix: String, range: IntRange): List<ChatItem> = range.flatMap { t ->
    listOf(
        UserItem("$prefix-u$t", "第 $t 轮的提问", uuid = "u$t"),
        AnswerItem("$prefix-a$t", "第 $t 轮的回答。\n\n- 第一点\n- 第二点\n- 第三点", streaming = false),
    )
}
