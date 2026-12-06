package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.Uploads
import com.dzshzx.zeta.core.cleanName
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.wire.ComposerCheckPathsParamsWire
import com.dzshzx.zeta.core.hub.wire.ComposerCheckPathsReplyWire
import com.dzshzx.zeta.core.hub.wire.ComposerRemoveUploadParamsWire
import com.dzshzx.zeta.core.hub.wire.ComposerUploadParamsWire
import com.dzshzx.zeta.core.hub.wire.ComposerUploadReplyWire
import com.dzshzx.zeta.core.hub.wire.DraftForgetParamsWire
import com.dzshzx.zeta.core.hub.wire.DraftImageReplyWire
import com.dzshzx.zeta.core.hub.wire.DraftRekeyParamsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PromptAddParamsWire
import com.dzshzx.zeta.core.hub.wire.PromptMoveParamsWire
import com.dzshzx.zeta.core.hub.wire.PromptUpdateParamsWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import java.io.File
import java.io.FileOutputStream
import java.io.InputStream
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

/** 合并进统一 [HubBridge] 的输入栏、草稿、常用指令与附件校验操作子模块：复用 [HubBridgeRuntime] 共享工作池上的轻量串行桶，不再独占独立线程。 */
internal class HubComposerOps(
    private val drafts: ComposerDrafts,
    private val tempUploadDir: File,
    private val runtime: HubBridgeRuntime,
) : ComposerHubBridge {
    private val draftsLane = runtime.newLane()
    private val draftsSynced = AtomicBoolean(false)
    private val syncQueued = AtomicBoolean(false)

    /** 仅在 [draftsLane] 单串行桶读写：各草稿在中枢已成功落盘的图片 ID，用于 `drafts.save` 省略已有图片 base64。 */
    private val persistedImagesByKey = HashMap<String, Set<String>>()

    private var promptsState by mutableStateOf<List<SavedPrompt>>(emptyList())

    override val observedPrompts: List<SavedPrompt>
        get() = promptsState

    fun onStarted() {
        if (!runtime.closed.get() && !draftsSynced.get()) syncDrafts()
    }

    fun onDelta(delta: HubDelta) {
        if (runtime.closed.get()) return
        decodeDeltaWire(delta)?.let(::applyDeltaWire)
        if (!draftsSynced.get()) syncDrafts()
    }

    override fun syncDrafts() {
        if (!syncQueued.compareAndSet(false, true)) return
        submitDraftTask { client ->
            try {
                val raw = client.call("drafts.list").jsonObject
                val reply = HubComposerDecoder.decodeDraftsReply(raw)
                updatePersistedImages(reply.records)
                draftsSynced.set(true)
                runtime.main.post {
                    if (!runtime.closed.get()) drafts.applyHubDrafts(reply.records, reply.previews)
                }
            } finally {
                syncQueued.set(false)
            }
        }
    }

    override fun saveDraft(key: String, record: DraftRecord?, images: Map<String, String>) =
        mutateDrafts("drafts.save", listOf(key)) {
            HubComposerDecoder.encodeSaveParams(key, record, images, persistedImageIds())
        }

    override fun rekeyDraft(from: String, to: String) {
        if (from.isEmpty() || to.isEmpty() || from == to) return
        val params =
            HubWireJson.encodeObject(
                DraftRekeyParamsWire.serializer(),
                DraftRekeyParamsWire(from, to),
            )
        mutateDrafts("drafts.rekey", listOf(from, to)) { params }
    }

    override fun forgetDrafts(keys: Collection<String>) {
        val clean = keys.filter { it.isNotEmpty() }.distinct()
        if (clean.isEmpty()) return
        val params =
            HubWireJson.encodeObject(
                DraftForgetParamsWire.serializer(),
                DraftForgetParamsWire(clean),
            )
        mutateDrafts("drafts.forget", clean) { params }
    }

    private fun mutateDrafts(method: String, keys: List<String>, buildParams: () -> JsonObject) {
        val failed: () -> Unit = {
            runtime.main.post { if (!runtime.closed.get()) drafts.applyHubWriteFailed(keys) }
        }
        submitDraftTask(onFailed = failed) { client ->
            val raw = client.call(method, buildParams()).jsonObject
            val reply = HubComposerDecoder.decodeDraftsReply(raw)
            updatePersistedImages(reply.records)
            runtime.main.post {
                if (!runtime.closed.get()) drafts.applyHubReply(reply.records, reply.previews, keys)
            }
        }
    }

    override fun readDraftImage(id: String): ByteArray? {
        if (id.isEmpty() || runtime.closed.get()) return null
        val client = runtime.obtainClient() ?: return null
        val params = buildJsonObject { put("id", id) }
        return runCatching {
            val reply =
                HubWireJson.decode(
                    DraftImageReplyWire.serializer(),
                    client.call("drafts.image", params).jsonObject,
                    "drafts.image",
                )
            if (reply.data.isEmpty()) null else HubWireJson.decodeBase64(reply.data)
        }
            .getOrNull()
    }

    override fun flushDrafts(timeoutMs: Long) {
        runtime.flush(timeoutMs)
        val client = runtime.binding.running ?: return
        runCatching { client.call("composer.flush", timeoutMs = timeoutMs) }
    }

    override fun loadPrompts(): List<SavedPrompt> {
        val client = runtime.obtainClient() ?: return promptsState
        val loaded = runCatching {
            HubComposerDecoder.decodePrompts(client.call("prompts").jsonObject)
        }
            .getOrElse { err ->
                DiagLog.warn(DiagTopic.App, "读取 zeta-hub 常用指令失败：${err.message}")
                return promptsState
            }
        updateObservedPrompts(loaded)
        return loaded
    }

    override fun addPrompt(
        name: String,
        text: String,
        dedupe: Boolean,
    ): Result<List<SavedPrompt>> {
        val client =
            runtime.obtainClient() ?: return Result.failure(HubException("zeta-hub unavailable"))
        val params =
            HubWireJson.encodeObject(
                PromptAddParamsWire.serializer(),
                PromptAddParamsWire(name, text, dedupe),
            )
        return runCatching {
            val list =
                HubComposerDecoder.decodePrompts(client.call("prompts.add", params).jsonObject)
            updateObservedPrompts(list)
            list
        }
    }

    override fun updatePrompt(id: String, name: String, text: String): Result<List<SavedPrompt>> {
        val client =
            runtime.obtainClient() ?: return Result.failure(HubException("zeta-hub unavailable"))
        val params =
            HubWireJson.encodeObject(
                PromptUpdateParamsWire.serializer(),
                PromptUpdateParamsWire(id, name, text),
            )
        return runCatching {
            val list =
                HubComposerDecoder.decodePrompts(client.call("prompts.update", params).jsonObject)
            updateObservedPrompts(list)
            list
        }
    }

    override fun removePrompt(id: String): List<SavedPrompt> {
        val client = runtime.obtainClient() ?: return promptsState
        val params = buildJsonObject { put("id", id) }
        return runCatching {
            val list =
                HubComposerDecoder.decodePrompts(client.call("prompts.remove", params).jsonObject)
            updateObservedPrompts(list)
            list
        }
            .getOrElse { promptsState }
    }

    override fun movePrompt(id: String, delta: Int): List<SavedPrompt> {
        val client = runtime.obtainClient() ?: return promptsState
        val params =
            HubWireJson.encodeObject(
                PromptMoveParamsWire.serializer(),
                PromptMoveParamsWire(id, delta),
            )
        return runCatching {
            val list =
                HubComposerDecoder.decodePrompts(client.call("prompts.move", params).jsonObject)
            updateObservedPrompts(list)
            list
        }
            .getOrElse { promptsState }
    }

    override fun replacePrompts(list: List<SavedPrompt>): Result<List<SavedPrompt>> {
        val client =
            runtime.obtainClient() ?: return Result.failure(HubException("zeta-hub unavailable"))
        val params = HubComposerDecoder.encodeReplacePromptsParams(list)
        return runCatching {
            val updated =
                HubComposerDecoder.decodePrompts(client.call("prompts.replace", params).jsonObject)
            updateObservedPrompts(updated)
            updated
        }
    }

    override fun uploadFile(
        backend: String,
        name: String,
        limit: Long,
        open: () -> InputStream?,
    ): Uploads.Copied {
        val client = runtime.obtainClient() ?: return Uploads.Copied(null)
        val staged = stageStreamToTempFile(name, limit, open)
        if (staged.tooLarge) return Uploads.Copied(null, tooLarge = true)
        val file = staged.file ?: return Uploads.Copied(null)
        return try {
            val params =
                HubWireJson.encodeObject(
                    ComposerUploadParamsWire.serializer(),
                    ComposerUploadParamsWire(
                        backend = backend,
                        local = file.path,
                        name = Uploads.cleanName(name),
                        limit = limit,
                    ),
                )
            val reply =
                HubWireJson.decode(
                    ComposerUploadReplyWire.serializer(),
                    client.call("composer.upload", params, UPLOAD_TIMEOUT_MS).jsonObject,
                    "composer.upload",
                )
            if (reply.tooLarge) Uploads.Copied(null, tooLarge = true)
            else Uploads.Copied(reply.path.ifEmpty { null })
        } catch (err: Throwable) {
            DiagLog.warn(DiagTopic.App, "zeta-hub 上传附件失败：${err.message}")
            Uploads.Copied(null)
        } finally {
            runCatching { file.parentFile?.deleteRecursively() }
        }
    }

    override fun uploadBytes(backend: String, name: String, bytes: ByteArray): String? {
        val client = runtime.obtainClient() ?: return null
        val params =
            HubWireJson.encodeObject(
                ComposerUploadParamsWire.serializer(),
                ComposerUploadParamsWire(
                    backend = backend,
                    name = Uploads.cleanName(name),
                    data = HubWireJson.encodeBase64(bytes),
                ),
            )
        return runCatching {
            val reply =
                HubWireJson.decode(
                    ComposerUploadReplyWire.serializer(),
                    client.call("composer.upload", params, UPLOAD_TIMEOUT_MS).jsonObject,
                    "composer.upload",
                )
            reply.path.ifEmpty { null }
        }
            .onFailure { err -> DiagLog.warn(DiagTopic.App, "zeta-hub 上传字节附件失败：${err.message}") }
            .getOrNull()
    }

    override fun removeUpload(backend: String, path: String) {
        if (path.isEmpty() || runtime.closed.get()) return
        val client = runtime.obtainClient() ?: return
        val params =
            HubWireJson.encodeObject(
                ComposerRemoveUploadParamsWire.serializer(),
                ComposerRemoveUploadParamsWire(backend, path),
            )
        runCatching { client.call("composer.remove_upload", params) }
    }

    override fun checkPaths(backend: String, paths: List<String>): List<PathKind> {
        if (paths.isEmpty()) return emptyList()
        val client = runtime.obtainClient() ?: return List(paths.size) { PathKind.Unknown }
        val params =
            HubWireJson.encodeObject(
                ComposerCheckPathsParamsWire.serializer(),
                ComposerCheckPathsParamsWire(backend, paths),
            )
        return runCatching {
            val reply =
                HubWireJson.decode(
                    ComposerCheckPathsReplyWire.serializer(),
                    client.call("composer.check_paths", params).jsonObject,
                    "composer.check_paths",
                )
            val kinds = HubComposerDecoder.decodePathKindStrings(reply.kinds)
            check(kinds.size == paths.size) {
                "composer.check_paths answered ${kinds.size} kinds for ${paths.size} paths"
            }
            kinds
        }
            .getOrElse { err ->
                DiagLog.warn(
                    DiagTopic.App,
                    "zeta-hub 校验路径失败：${err.message ?: err.javaClass.simpleName}",
                )
                List(paths.size) { PathKind.Unknown }
            }
    }

    override fun close() = runtime.close()

    private fun decodeDeltaWire(delta: HubDelta): StateDeltaWire? = runCatching {
        delta.wire ?: HubWireJson.decode(StateDeltaWire.serializer(), delta.raw, "state.delta")
    }
        .onFailure { err ->
            DiagLog.warn(DiagTopic.App, "zeta-hub 推来的会话列表格式不对，草稿预览没更新：${err.message}")
        }
        .getOrNull()

    private fun applyDeltaWire(wire: StateDeltaWire) {
        val state = if (wire.full) wire.state else null
        val sessions = state?.sessions ?: wire.sessions.valueOrNull()
        if (sessions != null) {
            val previews = HubComposerDecoder.decodeSessionDraftPreviews(sessions)
            runtime.main.post {
                if (!runtime.closed.get()) drafts.applyHubSessionPreviews(previews)
            }
        }
        val side = state?.side ?: wire.side.valueOrNull()
        applyForgottenDrafts(side?.draftsForgotten.orEmpty())
    }

    private fun applyForgottenDrafts(forgotten: List<String>) {
        if (forgotten.isEmpty()) return
        runtime.executeTracked(draftsLane) {
            if (!runtime.closed.get()) forgetPersistedImages(forgotten)
        }
        runtime.main.post {
            if (!runtime.closed.get()) drafts.forgetLocally(forgotten)
        }
    }

    private fun persistedImageIds(): Set<String> {
        if (persistedImagesByKey.isEmpty()) return emptySet()
        val ids = HashSet<String>()
        for (set in persistedImagesByKey.values) ids.addAll(set)
        return ids
    }

    private fun updatePersistedImages(records: List<DraftRecord>) {
        persistedImagesByKey.clear()
        for (record in records) {
            val ids = record.images.mapNotNullTo(HashSet()) { it.id.takeIf(String::isNotEmpty) }
            if (ids.isNotEmpty()) persistedImagesByKey[record.key] = ids
        }
    }

    private fun forgetPersistedImages(keys: Collection<String>) {
        for (key in keys) persistedImagesByKey.remove(key)
    }

    private fun updateObservedPrompts(list: List<SavedPrompt>) {
        runtime.main.post {
            if (!runtime.closed.get()) promptsState = list
        }
    }

    private fun submitDraftTask(onFailed: () -> Unit = {}, block: (HubTransport) -> Unit) {
        if (runtime.closed.get()) return
        runtime.executeTracked(draftsLane) {
            if (runtime.closed.get()) return@executeTracked
            val client = runtime.obtainClient()
            if (client == null) {
                onFailed()
                return@executeTracked
            }
            runCatching { block(client) }
                .onFailure { err ->
                    DiagLog.warn(DiagTopic.App, "zeta-hub 草稿操作失败：${err.message}")
                    onFailed()
                }
        }
    }

    private class StagedFile(val file: File?, val tooLarge: Boolean = false)

    private fun stageStreamToTempFile(
        name: String,
        limit: Long,
        open: () -> InputStream?,
    ): StagedFile {
        val stream = open() ?: return StagedFile(null)
        val dir = File(tempUploadDir, UUID.randomUUID().toString().take(8))
        val target = File(dir, Uploads.cleanName(name))
        return runCatching {
            dir.mkdirs()
            val over = stream.use { input ->
                FileOutputStream(target).use { output -> copyUpToLimit(input, output, limit) }
            }
            if (over) {
                dir.deleteRecursively()
                StagedFile(null, tooLarge = true)
            } else {
                StagedFile(target)
            }
        }
            .getOrElse {
                runCatching { dir.deleteRecursively() }
                StagedFile(null)
            }
    }

    private fun copyUpToLimit(
        input: InputStream,
        output: FileOutputStream,
        limit: Long,
    ): Boolean {
        val buffer = ByteArray(64 * 1024)
        var total = 0L
        while (true) {
            val n = input.read(buffer)
            if (n < 0) return false
            total += n
            if (total > limit) return true
            output.write(buffer, 0, n)
        }
    }

    companion object {
        private const val UPLOAD_TIMEOUT_MS = 120_000L
    }
}
