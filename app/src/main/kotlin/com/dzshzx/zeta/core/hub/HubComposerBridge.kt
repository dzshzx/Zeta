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
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.objectList
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.optArray
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.optObject
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.stringList
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.str
import java.io.File
import java.io.FileOutputStream
import java.io.InputStream
import java.util.Base64
import java.util.UUID
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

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
    private val clientProvider: () -> ZetaHubClient,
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
        object : ZetaHubClient.ChildObserver {
            override fun onStarted(pid: Long) {
                if (!closed.get() && !initialSynced.get()) syncDrafts()
            }
        }

    private val binding = HubClientBinding(closed, clientProvider, childObserver, ::onDelta)

    /** 将监听挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: ZetaHubClient) = binding.bind(client)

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
        val params = buildJsonObject {
            put("from", from)
            put("to", to)
        }
        mutateDrafts("drafts.rekey", listOf(from, to)) { params }
    }

    override fun forgetDrafts(keys: Collection<String>) {
        val clean = keys.filter { it.isNotEmpty() }.distinct()
        if (clean.isEmpty()) return
        val params = buildJsonObject {
            putJsonArray("keys") { clean.forEach { add(JsonPrimitive(it)) } }
        }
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
            val raw = client.call("drafts.image", params).jsonObject
            val encoded = raw.str("data").orEmpty()
            if (encoded.isEmpty()) null else Base64.getDecoder().decode(encoded)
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
        val params = buildJsonObject {
            put("name", name)
            put("text", text)
            if (dedupe) put("dedupe", true)
        }
        return runCatching {
            val list =
                HubComposerDecoder.decodePrompts(client.call("prompts.add", params).jsonObject)
            updateObservedPrompts(list)
            list
        }
    }

    override fun updatePrompt(id: String, name: String, text: String): Result<List<SavedPrompt>> {
        val client = binding.obtain() ?: return Result.failure(HubException("zeta-hub unavailable"))
        val params = buildJsonObject {
            put("id", id)
            put("name", name)
            put("text", text)
        }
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
        val params = buildJsonObject {
            put("id", id)
            put("delta", delta)
        }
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
            val params = buildJsonObject {
                put("backend", backend)
                put("local", file.path)
                put("name", Uploads.cleanName(name))
                put("limit", limit)
            }
            val raw = client.call("composer.upload", params, UPLOAD_TIMEOUT_MS).jsonObject
            if (raw.flag("too_large")) Uploads.Copied(null, tooLarge = true)
            else Uploads.Copied(raw.str("path")?.takeIf { it.isNotEmpty() })
        } catch (err: Throwable) {
            DiagLog.warn(DiagTopic.App, "zeta-hub 上传附件失败：${err.message}")
            Uploads.Copied(null)
        } finally {
            runCatching { file.parentFile?.deleteRecursively() }
        }
    }

    override fun uploadBytes(backend: String, name: String, bytes: ByteArray): String? {
        val client = binding.obtain() ?: return null
        val params = buildJsonObject {
            put("backend", backend)
            put("name", Uploads.cleanName(name))
            put("data", Base64.getEncoder().encodeToString(bytes))
        }
        return runCatching {
            val raw = client.call("composer.upload", params, UPLOAD_TIMEOUT_MS).jsonObject
            raw.str("path")?.takeIf { it.isNotEmpty() }
        }
            .onFailure { err -> DiagLog.warn(DiagTopic.App, "zeta-hub 上传字节附件失败：${err.message}") }
            .getOrNull()
    }

    override fun removeUpload(backend: String, path: String) {
        if (path.isEmpty() || closed.get()) return
        val client = binding.obtain() ?: return
        val params = buildJsonObject {
            put("backend", backend)
            put("path", path)
        }
        runCatching { client.call("composer.remove_upload", params) }
    }

    override fun checkPaths(backend: String, paths: List<String>): List<PathKind> {
        if (paths.isEmpty()) return emptyList()
        val client = binding.obtain() ?: return List(paths.size) { PathKind.Unknown }
        val params = buildJsonObject {
            put("backend", backend)
            putJsonArray("paths") { paths.forEach { add(JsonPrimitive(it)) } }
        }
        return runCatching {
            val raw = client.call("composer.check_paths", params).jsonObject
            val kinds = HubComposerDecoder.decodePathKinds(raw.optArray("kinds"))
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
        val source = if (delta.full && delta.state != null) delta.state else delta.raw
        applySessionPreviewsFromObject(source)
        applyForgottenDraftsFromObject(source)
        // 开头没读成草稿簿（中枢忙、刚起来时出错）：中枢有了变化就再读一次
        if (!initialSynced.get()) syncDrafts()
    }

    private fun applySessionPreviewsFromObject(obj: JsonObject) {
        val previews =
            runCatching {
                obj.optArray("sessions")?.let(HubComposerDecoder::decodeSessionDraftPreviews)
            }
                .getOrElse { err ->
                    DiagLog.warn(DiagTopic.App, "zeta-hub 推来的会话列表格式不对，草稿预览没更新：${err.message}")
                    null
                } ?: return
        main.post {
            if (!closed.get()) drafts.applyHubSessionPreviews(previews)
        }
    }

    private fun applyForgottenDraftsFromObject(obj: JsonObject) {
        val forgotten = runCatching {
            HubComposerDecoder.decodeForgottenDrafts(obj)
        }
            .getOrElse { emptyList() }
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
    private fun submitDraftTask(onFailed: () -> Unit = {}, block: (ZetaHubClient) -> Unit) {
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

/** `zeta-hub` 输入栏与草稿协议编解码器。 */
internal object HubComposerDecoder {
    fun decodeDraftsReply(obj: JsonObject): HubDraftsReply {
        val records = obj.objectList("drafts").mapNotNull(::decodeDraftRecord)
        val previews = LinkedHashMap<String, String>()
        val rawPreviews = obj.optObject("previews")
        if (rawPreviews != null) {
            for ((k, v) in rawPreviews) {
                val text = (v as? JsonPrimitive)?.takeIf { it.isString }?.content
                if (!text.isNullOrEmpty()) previews[k] = text
            }
        }
        return HubDraftsReply(records, previews)
    }

    fun decodeSessionDraftPreviews(sessions: JsonArray): Map<String, String> {
        val out = LinkedHashMap<String, String>()
        for (element in sessions) {
            val obj = element as? JsonObject ?: continue
            val id = obj.str("id")?.takeIf { it.isNotEmpty() } ?: continue
            val preview = obj.str("draft").orEmpty()
            out[id] = preview
        }
        return out
    }

    fun decodeForgottenDrafts(obj: JsonObject): List<String> =
        obj.optObject("side")?.stringList("drafts_forgotten").orEmpty()

    fun encodeSaveParams(
        key: String,
        record: DraftRecord?,
        images: Map<String, String>,
        persistedImageIds: Set<String> = emptySet(),
    ): JsonObject = buildJsonObject {
        put("key", key)
        if (record == null) {
            put("text", "")
            putJsonArray("selection") {
                add(0)
                add(0)
            }
            putJsonArray("images") {}
            putJsonArray("files") {}
            return@buildJsonObject
        }
        put("text", record.text)
        putJsonArray("selection") {
            add(record.selectionStart)
            add(record.selectionEnd)
        }
        putJsonArray("images") {
            for (img in record.images) addJsonObject {
                put("id", img.id)
                put("type", img.mediaType)
                put("bytes", img.bytes)
                if (img.id !in persistedImageIds) {
                    images[img.id]?.takeIf { it.isNotEmpty() }?.let { put("data", it) }
                }
            }
        }
        putJsonArray("files") {
            for (file in record.files) addJsonObject {
                put("entry", file.entry)
                put("label", file.label)
            }
        }
        put("at", record.at)
    }

    fun decodePrompts(obj: JsonObject): List<SavedPrompt> =
        obj.objectList("list").mapNotNull { item ->
            val text = item.str("text")?.takeIf { it.isNotBlank() } ?: return@mapNotNull null
            val id = item.str("id")?.takeIf { it.isNotEmpty() } ?: "p${text.hashCode()}"
            SavedPrompt(id = id, name = item.str("name").orEmpty(), text = text)
        }

    fun encodeReplacePromptsParams(list: List<SavedPrompt>): JsonObject = buildJsonObject {
        putJsonArray("list") {
            for (p in list) addJsonObject {
                put("id", p.id)
                put("name", p.name)
                put("text", p.text)
            }
        }
    }

    fun decodePathKinds(array: JsonArray?): List<PathKind> =
        array.orEmpty().map { element ->
            val raw = (element as? JsonPrimitive)?.takeIf { it !is JsonNull }?.content
            when (raw) {
                "folder" -> PathKind.Folder
                "file" -> PathKind.File
                "missing" -> PathKind.Missing
                "denied" -> PathKind.Denied
                else -> PathKind.Unknown
            }
        }

    private fun decodeDraftRecord(obj: JsonObject): DraftRecord? {
        val key = obj.str("key")?.takeIf { it.isNotEmpty() } ?: return null
        val text = obj.str("text").orEmpty()
        val sel =
            (obj["selection"] as? JsonArray).orEmpty().mapNotNull {
                (it as? JsonPrimitive)?.content?.toIntOrNull()
            }
        val images = decodeDraftImages(obj["images"] as? JsonArray)
        val files = decodeDraftFiles(obj["files"] as? JsonArray)
        return DraftRecord(
                key = key,
                text = text,
                selectionStart = (sel.getOrNull(0) ?: text.length).coerceIn(0, text.length),
                selectionEnd = (sel.getOrNull(1) ?: text.length).coerceIn(0, text.length),
                images = images,
                files = files,
                at = obj.long("at") ?: 0L,
            )
            .takeUnless { it.isEmpty }
    }

    private fun decodeDraftImages(array: JsonArray?): List<DraftImage> =
        array.orEmpty().mapNotNull { element ->
            val item = element as? JsonObject ?: return@mapNotNull null
            val id = item.str("id")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
            DraftImage(
                id = id,
                mediaType = item.str("type") ?: "image/jpeg",
                bytes = item.long("bytes") ?: 0L,
            )
        }

    private fun decodeDraftFiles(array: JsonArray?): List<DraftFile> =
        array.orEmpty().mapNotNull { element ->
            val item = element as? JsonObject ?: return@mapNotNull null
            val entry =
                item.str("entry")?.takeIf { it.startsWith("/") || AttachedPaths.isReference(it) }
                    ?: return@mapNotNull null
            DraftFile(entry = entry, label = item.str("label") ?: AttachedPaths.label(entry))
        }
}
