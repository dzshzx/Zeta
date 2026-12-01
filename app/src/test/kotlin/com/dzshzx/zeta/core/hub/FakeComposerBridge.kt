package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.Uploads
import com.dzshzx.zeta.i18n.Strings
import java.io.InputStream
import java.util.Base64
import java.util.UUID

/** 测试专用的轻量内存草稿库，可跨多个 [ComposerDrafts] 实例共享以模拟中枢持久化与冷启动恢复。 */
internal class FakeDraftStore(
    initialRecords: List<DraftRecord> = emptyList(),
    initialImages: Map<String, ByteArray> = emptyMap(),
) {
    val records = LinkedHashMap<String, DraftRecord>()
    val images = HashMap<String, ByteArray>()

    init {
        for (record in initialRecords) records[record.key] = record
        images.putAll(initialImages)
    }

    fun stored(): List<DraftRecord> = records.values.toList()

    fun previews(): Map<String, String> = buildMap {
        for ((key, record) in records) {
            if (key == ComposerDrafts.NEW) continue
            val line = previewOf(record)
            if (line.isNotEmpty()) put(key, line)
        }
    }

    fun save(key: String, record: DraftRecord?, newImages: Map<String, String>) {
        if (record == null || record.isEmpty) {
            records.remove(key)
        } else {
            records[key] = record
            for (img in record.images) {
                val base64 = newImages[img.id] ?: continue
                if (img.id !in images) images[img.id] = Base64.getDecoder().decode(base64)
            }
        }
        pruneImages()
    }

    fun rekey(from: String, to: String) {
        if (from.isEmpty() || to.isEmpty() || from == to) return
        val existing = records.remove(from) ?: return
        records[to] = existing.copy(key = to)
    }

    fun forget(keys: Collection<String>) {
        for (key in keys) records.remove(key)
        pruneImages()
    }

    private fun pruneImages() {
        val wanted = records.values.flatMapTo(HashSet()) { it.images.map { img -> img.id } }
        images.keys.retainAll(wanted)
    }

    companion object {
        private val Spaces = Regex("\\s+")

        /** 简版草稿预览，口径对齐 `client/drafts.Preview`。 */
        fun previewOf(record: DraftRecord): String {
            val line =
                record.text
                    .lineSequence()
                    .map { it.trim() }
                    .firstOrNull { it.isNotEmpty() }
                    ?.replace(Spaces, " ")
            return when {
                line != null -> line.take(60)
                record.images.isNotEmpty() -> "${record.images.size} 张图片"
                record.files.size > 1 -> "${record.files.first().label} 等 ${record.files.size} 个文件"
                else -> record.files.firstOrNull()?.label.orEmpty()
            }
        }
    }
}

/** 轻量内存 [ComposerHubBridge]，同步回推 [ComposerDrafts] 与常用指令状态，供不拉起真实 `zeta-hub` 的单测与截图测试使用。 */
internal class FakeComposerBridge(
    private val drafts: ComposerDrafts,
    val store: FakeDraftStore = FakeDraftStore(),
    initialPrompts: List<SavedPrompt> = emptyList(),
    private val checkPathsHandler: (String, List<String>) -> List<PathKind> = { _, paths ->
        List(paths.size) { PathKind.Unknown }
    },
) : ComposerHubBridge {
    private var promptsState by mutableStateOf(initialPrompts)

    override val observedPrompts: List<SavedPrompt>
        get() = promptsState

    override fun syncDrafts() {
        drafts.applyHubDrafts(store.stored(), store.previews())
    }

    /** 设为 true 时草稿写操作先排队，由测试用 [completeNextWrite] / [failNextWrite] 按顺序决定回包（模拟在途的中枢调用）。 */
    var deferWrites = false

    private class PendingWrite(
        val keys: List<String>,
        val change: () -> Unit,
        val apply: () -> Unit,
    )

    private val pendingWrites = ArrayDeque<PendingWrite>()

    val pendingWriteCount: Int
        get() = pendingWrites.size

    private fun write(keys: List<String>, change: () -> Unit) {
        val op =
            PendingWrite(keys, change) {
                change()
                drafts.applyHubReply(store.stored(), store.previews(), keys)
            }
        if (deferWrites) pendingWrites.addLast(op) else op.apply()
    }

    /** 中枢写成了排在最前的那个写操作并回包。 */
    fun completeNextWrite() = pendingWrites.removeFirst().apply()

    /** 排在最前的那个写操作这边当作没写成；[applied] 为 true 时中枢其实已经写了（调用超时之类）。 */
    fun failNextWrite(applied: Boolean = false) {
        val op = pendingWrites.removeFirst()
        if (applied) op.change()
        drafts.applyHubWriteFailed(op.keys)
    }

    /** 依次写成全部排着的写操作。 */
    fun completeAllWrites() {
        while (pendingWrites.isNotEmpty()) completeNextWrite()
    }

    override fun saveDraft(key: String, record: DraftRecord?, images: Map<String, String>) =
        write(listOf(key)) { store.save(key, record, images) }

    override fun rekeyDraft(from: String, to: String) =
        write(listOf(from, to)) { store.rekey(from, to) }

    override fun forgetDrafts(keys: Collection<String>) =
        write(keys.toList()) { store.forget(keys) }

    override fun readDraftImage(id: String): ByteArray? = store.images[id]

    override fun flushDrafts(timeoutMs: Long) = Unit

    override fun loadPrompts(): List<SavedPrompt> = promptsState

    override fun addPrompt(name: String, text: String, dedupe: Boolean): Result<List<SavedPrompt>> =
        runCatching {
            if (dedupe && SavedPrompts.findSame(promptsState, text) != null) {
                error(Strings.corePromptEmpty())
            }
            promptsState = SavedPrompts.add(promptsState, UUID.randomUUID().toString(), name, text)
            promptsState
        }

    override fun updatePrompt(id: String, name: String, text: String): Result<List<SavedPrompt>> =
        runCatching {
            promptsState = SavedPrompts.update(promptsState, id, name, text)
            promptsState
        }

    override fun removePrompt(id: String): List<SavedPrompt> {
        promptsState = SavedPrompts.remove(promptsState, id)
        return promptsState
    }

    override fun movePrompt(id: String, delta: Int): List<SavedPrompt> {
        promptsState = SavedPrompts.move(promptsState, id, delta)
        return promptsState
    }

    /** 设为 true 时 [replacePrompts] 像中枢调用出错那样返回失败、清单不变。 */
    var failReplace = false

    override fun replacePrompts(list: List<SavedPrompt>): Result<List<SavedPrompt>> {
        if (failReplace) return Result.failure(HubException("prompts.replace failed"))
        promptsState = list
        return Result.success(promptsState)
    }

    override fun uploadFile(
        backend: String,
        name: String,
        limit: Long,
        open: () -> InputStream?,
    ): Uploads.Copied = Uploads.Copied(null)

    override fun uploadBytes(backend: String, name: String, bytes: ByteArray): String? = null

    override fun removeUpload(backend: String, path: String) = Unit

    override fun checkPaths(backend: String, paths: List<String>): List<PathKind> =
        checkPathsHandler(backend, paths)

    override fun close() = Unit
}
