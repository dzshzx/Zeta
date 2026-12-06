package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.DraftFile
import com.dzshzx.zeta.core.DraftImage
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.Uploads
import com.dzshzx.zeta.core.hub.wire.DraftFileWire
import com.dzshzx.zeta.core.hub.wire.DraftImageWire
import com.dzshzx.zeta.core.hub.wire.DraftRecordWire
import com.dzshzx.zeta.core.hub.wire.DraftSaveImageWire
import com.dzshzx.zeta.core.hub.wire.DraftSaveParamsWire
import com.dzshzx.zeta.core.hub.wire.DraftsReplyWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PromptsReplaceParamsWire
import com.dzshzx.zeta.core.hub.wire.PromptsReplyWire
import com.dzshzx.zeta.core.hub.wire.SavedPromptWire
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import java.io.InputStream
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** 输入栏、草稿、常用指令与附件/路径校验的 Go 共用中枢（`zeta-hub`）桥接抽象，便于生产接真进程、单测替换。 */
interface ComposerHubBridge {
    val observedPrompts: List<SavedPrompt>

    fun syncDrafts()

    fun saveDraft(key: String, record: DraftRecord?, images: Map<String, String>)

    fun rekeyDraft(from: String, to: String)

    fun forgetDrafts(keys: Collection<String>)

    fun readDraftImage(id: String): ByteArray?

    fun flushDrafts(timeoutMs: Long = 10_000L)

    fun loadPrompts(): List<SavedPrompt>

    fun addPrompt(name: String, text: String, dedupe: Boolean = false): Result<List<SavedPrompt>>

    fun updatePrompt(id: String, name: String, text: String): Result<List<SavedPrompt>>

    fun removePrompt(id: String): List<SavedPrompt>

    fun movePrompt(id: String, delta: Int): List<SavedPrompt>

    /** 整份替换常用指令（`prompts.replace`）；取不到中枢或调用出错时是失败。 */
    fun replacePrompts(list: List<SavedPrompt>): Result<List<SavedPrompt>>

    fun uploadFile(
        backend: String,
        name: String,
        limit: Long,
        open: () -> InputStream?,
    ): Uploads.Copied

    fun uploadBytes(backend: String, name: String, bytes: ByteArray): String?

    fun removeUpload(backend: String, path: String)

    fun checkPaths(backend: String, paths: List<String>): List<PathKind>

    fun close()
}

/** `drafts.list` / `drafts.save` / `drafts.rekey` / `drafts.forget` 的解码结果。 */
internal data class HubDraftsReply(
    val records: List<DraftRecord>,
    val previews: Map<String, String>,
)

/** `zeta-hub` 输入栏与草稿协议编解码器（经 `core/hub/wire` `@Serializable` DTO 实现）。 */
internal object HubComposerDecoder {
    fun decodeDraftsReply(obj: JsonObject): HubDraftsReply {
        val wire = HubWireJson.decode(DraftsReplyWire.serializer(), obj, "drafts")
        val records = wire.drafts.orEmpty().mapNotNull(::toDraftRecord)
        val previews = LinkedHashMap<String, String>()
        wire.previews.orEmpty().forEach { (k, v) -> if (v.isNotEmpty()) previews[k] = v }
        return HubDraftsReply(records, previews)
    }

    internal fun decodeSessionDraftPreviews(sessions: List<SessionWire>): Map<String, String> {
        val out = LinkedHashMap<String, String>(sessions.size)
        for (session in sessions) {
            val id = session.id.takeIf { it.isNotEmpty() } ?: continue
            out[id] = session.draft
        }
        return out
    }

    fun decodeSessionDraftPreviews(sessions: JsonArray): Map<String, String> {
        val list = sessions.map { HubWireJson.decode(SessionWire.serializer(), it, "sessions[]") }
        return decodeSessionDraftPreviews(list)
    }

    fun decodeForgottenDrafts(obj: JsonObject): List<String> =
        HubWireJson.decode(StateWire.serializer(), obj, "state").side?.draftsForgotten.orEmpty()

    fun encodeSaveParams(
        key: String,
        record: DraftRecord?,
        images: Map<String, String>,
        persistedImageIds: Set<String> = emptySet(),
    ): JsonObject {
        val wire =
            if (record == null) {
                DraftSaveParamsWire(
                    key = key,
                    text = "",
                    selection = listOf(0, 0),
                    images = emptyList(),
                    files = emptyList(),
                )
            } else {
                DraftSaveParamsWire(
                    key = key,
                    text = record.text,
                    selection = listOf(record.selectionStart, record.selectionEnd),
                    images =
                        record.images.map { img ->
                            val data =
                                if (img.id !in persistedImageIds) {
                                    images[img.id]?.takeIf { it.isNotEmpty() }
                                } else null
                            DraftSaveImageWire(
                                id = img.id,
                                type = img.mediaType,
                                bytes = img.bytes,
                                data = data,
                            )
                        },
                    files = record.files.map { DraftFileWire(it.entry, it.label) },
                    at = record.at,
                )
            }
        return HubWireJson.encodeObject(DraftSaveParamsWire.serializer(), wire)
    }

    fun decodePrompts(obj: JsonObject): List<SavedPrompt> {
        val wire = HubWireJson.decode(PromptsReplyWire.serializer(), obj, "prompts")
        return wire.list.orEmpty().mapNotNull { item ->
            val text = item.text.takeIf { it.isNotBlank() } ?: return@mapNotNull null
            val id = item.id.ifEmpty { "p${text.hashCode()}" }
            SavedPrompt(id = id, name = item.name, text = text)
        }
    }

    fun encodeReplacePromptsParams(list: List<SavedPrompt>): JsonObject =
        HubWireJson.encodeObject(
            PromptsReplaceParamsWire.serializer(),
            PromptsReplaceParamsWire(list.map { SavedPromptWire(it.id, it.name, it.text) }),
        )

    fun decodePathKindStrings(list: List<String?>?): List<PathKind> =
        list.orEmpty().map(::toPathKind)

    fun decodePathKinds(array: JsonArray?): List<PathKind> =
        array.orEmpty().map { element ->
            val raw = (element as? JsonPrimitive)?.takeIf { it !is JsonNull }?.content
            toPathKind(raw)
        }

    private fun toPathKind(raw: String?): PathKind =
        when (raw) {
            "folder" -> PathKind.Folder
            "file" -> PathKind.File
            "missing" -> PathKind.Missing
            "denied" -> PathKind.Denied
            else -> PathKind.Unknown
        }

    private fun toDraftRecord(wire: DraftRecordWire): DraftRecord? {
        val key = wire.key.takeIf { it.isNotEmpty() } ?: return null
        val text = wire.text
        val sel = wire.selection.orEmpty()
        return DraftRecord(
                key = key,
                text = text,
                selectionStart = (sel.getOrNull(0) ?: text.length).coerceIn(0, text.length),
                selectionEnd = (sel.getOrNull(1) ?: text.length).coerceIn(0, text.length),
                images = toDraftImages(wire.images),
                files = toDraftFiles(wire.files),
                at = wire.at,
            )
            .takeUnless { it.isEmpty }
    }

    private fun toDraftImages(list: List<DraftImageWire>?): List<DraftImage> =
        list.orEmpty().mapNotNull { item ->
            val id = item.id.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
            DraftImage(id = id, mediaType = item.type ?: "image/jpeg", bytes = item.bytes)
        }

    private fun toDraftFiles(list: List<DraftFileWire>?): List<DraftFile> =
        list.orEmpty().mapNotNull { item ->
            val entry =
                item.entry.takeIf { it.startsWith("/") || AttachedPaths.isReference(it) }
                    ?: return@mapNotNull null
            DraftFile(entry = entry, label = item.label ?: AttachedPaths.label(entry))
        }
}
