package com.dzshzx.zeta.core

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Stable
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.ui.text.TextRange
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubComposerOps
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch

/**
 * 一个对话的输入栏里还没发出的东西：文字（连同光标）、图片附件、附带的 Linux 路径（复制好的、还在复制的、引用的）。 输入栏直接拿它当状态，由 [ComposerDrafts]
 * 按对话保管：切到别的对话再回来、界面重建时都还在。在主线程上改。
 */
@Stable
class ComposerDraft constructor(text: String = "", selection: TextRange = TextRange(text.length)) {
    val input = TextFieldState(text, selection)
    internal val questionDrafts = QuestionDrafts()
    val attachments = mutableStateListOf<Attachment>()
    val uploads = mutableStateListOf<FileUpload>()

    /** 输入框文字、图片与文件附件均为空（尚未被用户编辑）。 */
    fun isEmpty(): Boolean = input.text.isEmpty() && attachments.isEmpty() && uploads.isEmpty()

    /**
     * 发送时随消息内联的图：图片附件（截屏、放回的旧图），和复制好了的图片文件的缩小图（[FileUpload.inline]，带上 original 指明是哪个文件的）。先后由核心排。
     */
    fun outgoingImages(): List<Attachment> =
        attachments +
            uploads.mapNotNull { upload ->
                upload.path?.let { path -> upload.inline?.withOriginal(path) }
            }

    /** 发送时的附件说明：复制好了的和引用的路径。 */
    fun outgoingFiles(): List<String> = uploads.mapNotNull { it.path }

    /**
     * 放回一条消息的图（撤回、编辑）：图片文件的缩小图（带 original 的）挂回 [uploads] 里那个文件的 [FileUpload.inline]，
     * 一张图不显示两份；返回剩下的单独的图。消息的附件说明要先放进 [uploads]。
     */
    fun putBackImages(images: List<Attachment>): List<Attachment> = images.filter { image ->
        val upload = image.original?.let { path -> uploads.firstOrNull { it.path == path } }
        upload?.inline = image
        upload == null
    }

    /** 要存下来的那部分；没东西可存时为 null。还在复制、复制失败的文件不存。 */
    fun record(key: String, at: Long): DraftRecord? {
        val selection = input.selection
        return DraftRecord(
                key = key,
                text = input.text.toString(),
                selectionStart = selection.start,
                selectionEnd = selection.end,
                images =
                    attachments.map { DraftImage(it.id, it.mediaType, it.base64.length * 3L / 4) },
                files =
                    uploads.mapNotNull { upload ->
                        upload.path?.let { DraftFile(it, upload.name) }
                    },
                at = at,
            )
            .takeUnless { it.isEmpty }
    }
}

/**
 * 各对话没发出的输入（[ComposerDraft]），按会话号保管；持久化、裁上限、图片文件与侧栏预览统一交由 Go 共用中枢（`zeta-hub`）维护， Zeta 重开后经中枢
 * `drafts.list` 恢复。界面停手一会儿、离开对话、发出消息时调 [save]。在主线程上用。
 *
 * - 还没开始的新对话（没有会话号、也没有内容）共用一份草稿，存在 [NEW] 下：切走再点「新对话」，没发出的字还在。
 *   这一份跟着最近显示它的那个新对话走；那个对话拿到会话号时（发出第一条消息后）改记到会话号下，下一个新对话从空的开始。
 * - 已经有内容、还没有会话号的对话（分支、刚发出第一条的）的草稿只放在内存里（[unsaved]），拿到会话号后改记过去再存盘。
 * - 删除会话时由中枢确认删除后清草稿并经状态回推同步清掉本机内存状态（[forgetLocally]）。
 */
class ComposerDrafts {

    /** 内存里的草稿，按会话号；存盘的都在这里。 */
    private val live = HashMap<String, ComposerDraft>()

    /** 内存里各会话草稿所属设备，供冷启动回填时校验已上传文件。 */
    private val liveBackends = HashMap<String, String>()

    /** 已经开始、还没有会话号的对话的草稿，按对话的 key：重开 Zeta 后找不回这个对话，不存盘。 */
    private val unsaved = HashMap<String, ComposerDraft>()

    /** 还没开始的新对话那一份，和正显示着它的那个对话。 */
    private var fresh: ComposerDraft? = null
    private var freshOwner: Conversation? = null

    /** 中枢已保存的草稿快照（已由中枢按上限裁好），按 key。 */
    private val records = LinkedHashMap<String, DraftRecord>()

    /** 最近一次写入还没得到中枢成功回包的草稿 key，用于保存失败后重发，同时避免无改动离开时误发重复保存。 */
    private val unsyncedKeys = HashSet<String>()

    /**
     * 这台设备向中枢写过（存过、删过、改记过）的草稿 key。写入排在冷启动 `drafts.list` 之后，`drafts.list` 回来时这些 key
     * 的记录已经旧了（比如发出了消息、清空了输入框），不回填进输入栏。
     */
    private val writtenKeys = HashSet<String>()

    /** 侧栏显示的一行，按会话号（可观察）。 */
    private val previews = mutableStateMapOf<String, String>()

    /** 输入栏的后台活（读图片、把文件复制进 Linux、恢复存下来的草稿）在这里跑：切到别的对话时接着做完， 结果落进原来那份草稿，不会停在「复制中」。 */
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    /** 草稿图片恢复读取排成一队，避免并发拉取争抢。 */
    private val disk = Dispatchers.IO.limitedParallelism(1)

    /** Go 共用中枢桥接；草稿持久化、图片读取与远端文件校验统一走 `zeta-hub`。 */
    @Volatile private var hubBridge: HubBridge? = null

    internal val bridge: HubBridge?
        get() = hubBridge

    /** 挂载 Go 共用中枢草稿桥接，并在主线程同步初始草稿簿。 */
    fun attachHubBridge(bridge: HubBridge) {
        hubBridge = bridge
        bridge.composer.syncDrafts()
    }

    /** 卸载 Go 共用中枢草稿桥接。 */
    fun detachHubBridge() {
        hubBridge = null
    }

    private fun replaceRecords(list: List<DraftRecord>) {
        records.clear()
        for (record in list) records[record.key] = record
    }

    /** 用 `zeta-hub` 下发的全量草稿与侧栏预览刷新本地内存索引，并回填冷启动首帧已分配且未编辑的空草稿（主线程调用）。 */
    internal fun applyHubDrafts(list: List<DraftRecord>, hubPreviews: Map<String, String>) {
        replaceRecords(list)
        applyHubPreviews(hubPreviews)
        val currentFresh = fresh
        if (
            currentFresh != null &&
                currentFresh.isEmpty() &&
                freshOwner?.notStarted != false &&
                NEW !in writtenKeys
        ) {
            records[NEW]?.let { hydrate(currentFresh, it, freshOwner?.backend ?: Backends.LOCAL) }
        }
        for ((id, draft) in live) {
            if (!draft.isEmpty() || id in writtenKeys) continue
            val record = records[id] ?: continue
            hydrate(draft, record, liveBackends[id] ?: Backends.LOCAL)
        }
    }

    /**
     * 用 `zeta-hub` 写操作（`drafts.save` / `rekey` / `forget`）返回的权威草稿簿与预览刷新内存状态（主线程调用）。[confirmed]
     * 是这次写入涉及的 key：只清它们的未同步标记，别的 key 的写入可能还在途。
     */
    internal fun applyHubReply(
        list: List<DraftRecord>,
        hubPreviews: Map<String, String>,
        confirmed: Collection<String>,
    ) {
        replaceRecords(list)
        unsyncedKeys -= confirmed.toSet()
        applyHubPreviews(hubPreviews)
    }

    /** 中枢写操作没成（取不到中枢或调用出错）：[keys] 记回未同步，下次存时重发（主线程调用）。 */
    internal fun applyHubWriteFailed(keys: Collection<String>) {
        unsyncedKeys += keys
    }

    /** 用 `zeta-hub` 返回的草稿预览表全量刷新侧栏预览（主线程调用）。 */
    internal fun applyHubPreviews(hubPreviews: Map<String, String>) {
        (previews.keys - hubPreviews.keys).forEach(previews::remove)
        for ((key, line) in hubPreviews) {
            if (previews[key] != line) previews[key] = line
        }
    }

    /** 将 `zeta-hub` `state.sessions` 推来的草稿预览增量合并到侧栏预览（主线程调用）。 */
    internal fun applyHubSessionPreviews(sessionPreviews: Map<String, String>) {
        for ((id, line) in sessionPreviews) {
            if (line.isEmpty()) previews.remove(id)
            else if (previews[id] != line) previews[id] = line
        }
    }

    /**
     * 对话 [conversation] 的输入栏用的那份。还没开始的新对话拿共用的那份（见类说明）；
     * 新对话换到了别的主机上时，复制进上一台主机、引用那台主机上路径的附件去掉（文字、图片照留）。
     */
    fun of(conversation: Conversation): ComposerDraft {
        fresh?.let { if (freshOwner === conversation) return it }
        if (conversation.notStarted) {
            val draft =
                fresh
                    ?: (records[NEW]?.let { restore(it, conversation.backend) } ?: ComposerDraft())
                        .also { fresh = it }
            if (freshOwner != null && freshOwner?.backend != conversation.backend)
                draft.uploads.clear()
            freshOwner = conversation
            return draft
        }
        val id =
            conversation.sessionId ?: return unsaved.getOrPut(conversation.key) { ComposerDraft() }
        liveBackends[id] = conversation.backend
        return live.getOrPut(id) {
            records[id]?.let { restore(it, conversation.backend) } ?: ComposerDraft()
        }
    }

    /** 侧栏用：会话 [sessionId] 有没发出的草稿时，草稿开头的一行（可观察）。 */
    fun preview(sessionId: String): String? = previews[sessionId]

    /**
     * 把 [draft] 现在的样子交给中枢存盘（空了就删掉存着的那份）。已经不归谁（会话删了）的不存。 新对话那一份在它的对话开始后（发出了第一条）归那个对话，下一个新对话从空的开始。
     * [cleared] 是发出了消息、输入框清空了：这台设备还没读到中枢里那份时也发一次删除，存着的那份不再回来。
     */
    fun save(draft: ComposerDraft, cleared: Boolean = false) {
        if (draft === fresh) {
            val owner = freshOwner
            if (owner == null || owner.notStarted) return store(NEW, draft, force = cleared)
            fresh = null
            freshOwner = null
            drop(NEW)
            val id = owner.sessionId
            if (id == null) {
                // 刚发出第一条、会话号还没来：先放在内存里，存着的新对话那份已经去掉
                unsaved[owner.key] = draft
                unsyncedKeys += NEW
                writtenKeys += NEW
                hubBridge?.composer?.saveDraft(NEW, null, emptyMap())
                return
            }
            live[id] = draft
            liveBackends[id] = owner.backend
            writtenKeys += NEW
            hubBridge?.composer?.rekeyDraft(NEW, id)
            return store(id, draft, force = true)
        }
        val key = live.entries.firstOrNull { it.value === draft }?.key ?: return
        store(key, draft, force = cleared)
    }

    /** 对话的会话号变了（新对话拿到会话号、/clear 换了新会话）：草稿跟着改记。 */
    fun rekey(conversation: Conversation, from: String, to: String) {
        if (from == to) return
        val wasFresh = fresh != null && freshOwner === conversation
        val draft =
            if (wasFresh) {
                fresh.also {
                    fresh = null
                    freshOwner = null
                    drop(NEW)
                }
            } else {
                live.remove(from)?.also { drop(from) } ?: unsaved.remove(from)
            } ?: return
        liveBackends.remove(from)
        live[to] = draft
        liveBackends[to] = conversation.backend
        writtenKeys += if (wasFresh) NEW else from
        hubBridge?.composer?.rekeyDraft(if (wasFresh) NEW else from, to)
        store(to, draft, force = true)
    }

    /** 中枢确认删除会话并清理草稿后回推：同步清掉本机内存里的草稿索引、侧栏预览与 live 映射，不重复发 RPC。 */
    internal fun forgetLocally(sessionIds: Collection<String>) {
        for (id in sessionIds) {
            live.remove(id)
            liveBackends.remove(id)
            drop(id)
        }
    }

    /** 显式清掉指定会话的草稿并通知中枢。 */
    fun forget(sessionIds: Collection<String>) {
        forgetLocally(sessionIds)
        if (sessionIds.isNotEmpty()) hubBridge?.composer?.forgetDrafts(sessionIds)
    }

    private fun drop(key: String): Boolean {
        previews.remove(key)
        unsyncedKeys.remove(key)
        return records.remove(key) != null
    }

    /** 存 [key] 下的那份；[force] 是改记了地方，存着的那份已经去掉，没东西可存也要发一次。 */
    private fun store(key: String, draft: ComposerDraft, force: Boolean = false) {
        val record = draft.record(key, System.currentTimeMillis())
        if (record == null) {
            val retry = key in unsyncedKeys
            if (!drop(key) && !force && !retry) return
            unsyncedKeys += key
            writtenKeys += key
            hubBridge?.composer?.saveDraft(key, null, emptyMap())
            return
        }
        if (!force && key !in unsyncedKeys && record.sameContent(records[key])) return
        records[key] = record
        unsyncedKeys += key
        writtenKeys += key
        val images = draft.attachments.associate { it.id to it.base64 }
        hubBridge?.composer?.saveDraft(key, record, images)
    }

    /** 存盘的草稿重新做成输入栏用的那份。文字和路径马上就有；图片经中枢读取、复制进 Linux 的文件经中枢核对还在不在，之后再补上或去掉。 */
    private fun restore(record: DraftRecord, backend: String): ComposerDraft {
        val draft =
            ComposerDraft(record.text, TextRange(record.selectionStart, record.selectionEnd))
        restoreAttachments(draft, record, backend)
        return draft
    }

    /** 原地回填冷启动首帧已分配且尚未编辑的空草稿（文字、光标、路径附件与异步图片/缺失文件核对）。 */
    private fun hydrate(draft: ComposerDraft, record: DraftRecord, backend: String) {
        draft.input.edit {
            replace(0, length, record.text)
            selection =
                TextRange(
                    record.selectionStart.coerceIn(0, length),
                    record.selectionEnd.coerceIn(0, length),
                )
        }
        restoreAttachments(draft, record, backend)
    }

    private fun restoreAttachments(draft: ComposerDraft, record: DraftRecord, backend: String) {
        for (file in record.files) draft.uploads +=
            FileUpload(
                    UUID.randomUUID().toString(),
                    file.label,
                    rawName = AttachedPaths.label(file.entry),
                )
                .also { it.path = file.entry }
        val copied = record.files.map { it.entry }.filterNot(AttachedPaths::isReference)
        if (record.images.isEmpty() && copied.isEmpty()) return
        val composer = hubBridge?.composer ?: return
        scope.launch {
            val (images, missing) =
                coroutineScope {
                    val imagesDeferred =
                        async(disk) {
                            record.images.mapNotNull { image ->
                                val clean = imageName(image.id) ?: return@mapNotNull null
                                val bytes = composer.readDraftImage(clean)
                                bytes?.let { Attachments.restore(image.id, image.mediaType, it) }
                            }
                        }
                    val missingDeferred =
                        async(Dispatchers.IO) {
                            findMissingUploadedFiles(composer, backend, copied)
                        }
                    imagesDeferred.await() to missingDeferred.await()
                }
            draft.attachments.addAll(
                0,
                images.filter { image -> draft.attachments.none { it.id == image.id } },
            )
            if (missing.isNotEmpty()) draft.uploads.removeAll { it.path in missing }
            // 读不出来的图片、已经不在的文件，存着的那份也去掉；读取完成前存过一次的，把图片补回去
            save(draft)
        }
    }

    private fun findMissingUploadedFiles(
        composer: HubComposerOps,
        backend: String,
        copied: List<String>,
    ): Set<String> {
        if (copied.isEmpty()) return emptySet()
        val kinds = composer.checkPaths(backend, copied.map(AttachedPaths::path))
        // 查不成（进不了环境、连不上）时当作都还在
        return copied.zip(kinds).filter { it.second == PathKind.Missing }.map { it.first }.toSet()
    }

    companion object {
        /** 还没开始的新对话那一份草稿存在这个 key 下。 */
        const val NEW = "new"

        private val ImageName = Regex("[A-Za-z0-9-]{1,64}")

        /** 合法的图片文件名 ID。 */
        private fun imageName(id: String): String? = id.takeIf { ImageName.matches(it) }
    }
}

/** 中枢保管的一份草稿记录。 */
data class DraftRecord(
    /** 会话号；还没开始的新对话是 [ComposerDrafts.NEW]。 */
    val key: String,
    val text: String,
    val selectionStart: Int,
    val selectionEnd: Int,
    val images: List<DraftImage>,
    val files: List<DraftFile>,
    /** 最后存的时间（毫秒）：超出上限时中枢按它裁掉最久没动的。 */
    val at: Long,
) {
    val isEmpty: Boolean
        get() = text.isBlank() && images.isEmpty() && files.isEmpty()

    /** 忽略时间戳与图片字节估算差异，比较草稿实质内容是否相同。 */
    internal fun sameContent(other: DraftRecord?): Boolean =
        other != null &&
            text == other.text &&
            selectionStart == other.selectionStart &&
            selectionEnd == other.selectionEnd &&
            images.size == other.images.size &&
            images.indices.all { i ->
                images[i].id == other.images[i].id &&
                    images[i].mediaType == other.images[i].mediaType
            } &&
            files == other.files
}

/** 草稿里的一张图片：内容由中枢单独保存为文件，这里只记编号、类型与大约字节数。 */
data class DraftImage(val id: String, val mediaType: String, val bytes: Long)

/** 草稿里附带的一个 Linux 路径：[entry] 是附件说明（见 [AttachedPaths]），[label] 是附件小标签上的名字。 */
data class DraftFile(val entry: String, val label: String)
