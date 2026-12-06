package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.DraftFile
import com.dzshzx.zeta.core.DraftImage
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.MainHandler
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
import com.dzshzx.zeta.core.hub.wire.DraftFileWire
import com.dzshzx.zeta.core.hub.wire.DraftForgetParamsWire
import com.dzshzx.zeta.core.hub.wire.DraftImageReplyWire
import com.dzshzx.zeta.core.hub.wire.DraftImageWire
import com.dzshzx.zeta.core.hub.wire.DraftRecordWire
import com.dzshzx.zeta.core.hub.wire.DraftRekeyParamsWire
import com.dzshzx.zeta.core.hub.wire.DraftSaveImageWire
import com.dzshzx.zeta.core.hub.wire.DraftSaveParamsWire
import com.dzshzx.zeta.core.hub.wire.DraftsReplyWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PromptAddParamsWire
import com.dzshzx.zeta.core.hub.wire.PromptMoveParamsWire
import com.dzshzx.zeta.core.hub.wire.PromptUpdateParamsWire
import com.dzshzx.zeta.core.hub.wire.PromptsReplaceParamsWire
import com.dzshzx.zeta.core.hub.wire.PromptsReplyWire
import com.dzshzx.zeta.core.hub.wire.SavedPromptWire
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import java.io.File
import java.io.FileOutputStream
import java.io.InputStream
import java.util.UUID
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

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

/**
 * 将 Android 输入栏、草稿、侧栏草稿预览、常用指令与附件上传/路径校验桥接到 Go 共用中枢 `zeta-hub`：
 * - 草稿存盘、切对话保留、新对话共用、改号（rekey）、删会话清草稿与侧栏草稿预览由 `zeta-hub` 统一落盘与广播；
 * - 常用指令走 `prompts.*` RPC，直接由中枢持久化在 `files/hub/zeta.json`；
 * - 文件上传、取消移除与远端路径校验走 `composer.upload` / `composer.remove_upload` / `composer.check_paths`，不经
 *   Kotlin `LinuxShell`。
 */
class HubComposerBridge(
    private val drafts: ComposerDrafts,
    private val tempUploadDir: File,
    private val clientProvider: () -> HubTransport,
) : ComposerHubBridge {
    private val main = MainHandler()
    private val rpcExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-composer").apply { isDaemon = true }
    }

    /** 草稿簿已从中枢读到过一次。没读成时，子进程起来、中枢有变化时再读（[syncDrafts]）。 */
    private val initialSynced = AtomicBoolean(false)

    /** 已经排了一次读草稿簿还没跑完，不重复排。 */
    private val syncQueued = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)

    /** 仅在 [rpcExecutor] 单线程读写：各草稿在中枢已成功落盘的图片 ID，用于 `drafts.save` 省略已有图片的 base64。 */
    private val persistedImagesByKey = HashMap<String, Set<String>>()

    private var promptsState by mutableStateOf<List<SavedPrompt>>(emptyList())

    override val observedPrompts: List<SavedPrompt>
        get() = promptsState

    private val childObserver =
        object : HubTransport.LifecycleObserver {
            override fun onStarted(pid: Long) {
                if (!closed.get() && !initialSynced.get()) syncDrafts()
            }
        }

    private val binding = HubClientBinding(closed, clientProvider, childObserver, ::onDelta)

    /** 将监听挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: HubTransport) = binding.bind(client)

    /** 等待已排队的草稿 RPC 任务执行完毕（供测试确定性等待）。 */
    fun flush(timeoutMs: Long = 10_000L) {
        if (closed.get()) return
        runCatching { rpcExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
    }

    override fun syncDrafts() {
        if (!syncQueued.compareAndSet(false, true)) return
        submitDraftTask { client ->
            try {
                val raw = client.call("drafts.list").jsonObject
                val reply = HubComposerDecoder.decodeDraftsReply(raw)
                updatePersistedImages(reply.records)
                initialSynced.set(true)
                main.post {
                    if (!closed.get()) drafts.applyHubDrafts(reply.records, reply.previews)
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

    /** 草稿写操作：成了用回包刷新草稿簿并清 [keys] 的未同步标记；取不到中枢或调用出错时把 [keys] 记回未同步。 */
    private fun mutateDrafts(method: String, keys: List<String>, buildParams: () -> JsonObject) {
        val failed: () -> Unit = {
            main.post { if (!closed.get()) drafts.applyHubWriteFailed(keys) }
        }
        submitDraftTask(onFailed = failed) { client ->
            val raw = client.call(method, buildParams()).jsonObject
            val reply = HubComposerDecoder.decodeDraftsReply(raw)
            updatePersistedImages(reply.records)
            main.post {
                if (!closed.get()) drafts.applyHubReply(reply.records, reply.previews, keys)
            }
        }
    }

    override fun readDraftImage(id: String): ByteArray? {
        if (id.isEmpty() || closed.get()) return null
        val client = binding.obtain() ?: return null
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
        flush(timeoutMs)
        val client = binding.running ?: return
        runCatching { client.call("composer.flush", timeoutMs = timeoutMs) }
    }

    override fun loadPrompts(): List<SavedPrompt> {
        val client = binding.obtain() ?: return promptsState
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
        val client = binding.obtain() ?: return Result.failure(HubException("zeta-hub unavailable"))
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
        val client = binding.obtain() ?: return Result.failure(HubException("zeta-hub unavailable"))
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
        val client = binding.obtain() ?: return promptsState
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
        val client = binding.obtain() ?: return promptsState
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
        val client = binding.obtain() ?: return Result.failure(HubException("zeta-hub unavailable"))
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
        val client = binding.obtain() ?: return Uploads.Copied(null)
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
        val client = binding.obtain() ?: return null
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
        if (path.isEmpty() || closed.get()) return
        val client = binding.obtain() ?: return
        val params =
            HubWireJson.encodeObject(
                ComposerRemoveUploadParamsWire.serializer(),
                ComposerRemoveUploadParamsWire(backend, path),
            )
        runCatching { client.call("composer.remove_upload", params) }
    }

    override fun checkPaths(backend: String, paths: List<String>): List<PathKind> {
        if (paths.isEmpty()) return emptyList()
        val client = binding.obtain() ?: return List(paths.size) { PathKind.Unknown }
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

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        binding.unbind()
        rpcExecutor.shutdownNow()
    }

    private fun onDelta(delta: HubDelta) {
        if (closed.get()) return
        decodeDeltaWire(delta)?.let(::applyDeltaWire)
        // 开头没读成草稿簿（中枢忙、刚起来时出错）：中枢有了变化就再读一次
        if (!initialSynced.get()) syncDrafts()
    }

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
            main.post { if (!closed.get()) drafts.applyHubSessionPreviews(previews) }
        }
        val side = state?.side ?: wire.side.valueOrNull()
        applyForgottenDrafts(side?.draftsForgotten.orEmpty())
    }

    private fun applyForgottenDrafts(forgotten: List<String>) {
        if (forgotten.isEmpty()) return
        runCatching {
            rpcExecutor.execute {
                if (!closed.get()) forgetPersistedImages(forgotten)
            }
        }
        main.post {
            if (!closed.get()) drafts.forgetLocally(forgotten)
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
        main.post {
            if (!closed.get()) promptsState = list
        }
    }

    /** 在草稿 RPC 线程上执行 [block]；取不到客户端或 [block] 抛错时调 [onFailed]（桥已关闭时不调）。 */
    private fun submitDraftTask(onFailed: () -> Unit = {}, block: (HubTransport) -> Unit) {
        if (closed.get()) return
        runCatching {
            rpcExecutor.execute {
                if (closed.get()) return@execute
                val client = binding.obtain()
                if (client == null) {
                    onFailed()
                    return@execute
                }
                runCatching { block(client) }
                    .onFailure { err ->
                        DiagLog.warn(DiagTopic.App, "zeta-hub 草稿操作失败：${err.message}")
                        onFailed()
                    }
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
