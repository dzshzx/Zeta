package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.ComposerDraft
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.FileLimits
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.Intake
import com.dzshzx.zeta.core.IntakeParser
import com.dzshzx.zeta.core.PickedFile
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.QueuedMessage
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.core.dropIntake
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubComposerOps
import com.dzshzx.zeta.core.intakeTarget
import com.dzshzx.zeta.core.placeIntake
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogContentPadding
import com.dzshzx.zeta.ui.components.miuix.DialogOutsideMargin
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.SyncDialogSystemBarsAppearance
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.swallowAll as swallowOverlayTouches
import com.dzshzx.zeta.ui.components.rememberRetained
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter
import java.util.Base64
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.window.WindowDialog

/**
 * 输入栏这一头：把送进来的东西（[Intake]）、附件菜单里选的媒体和文件、撤回的排队消息放进这个对话的草稿 [draft]。
 * 文字接在草稿后面；截屏做成图片附件，放不下的当文件；选的、分享来的文件原样复制进对话所在的主机，图片另带一张缩小的内联图。 太大的文件不收，没收的和原因攒在 [problems] 里，由
 * [IntakeProblemsDialog] 告诉用户。
 */
@Stable
class IntakeSink(
    private val deviceSettings: DeviceSettingsStore,
    private val platform: PlatformCoordinator,
    private val bridge: HubBridge?,
    private val scope: CoroutineScope,
    private val draft: ComposerDraft,
    private val maxImages: Int,
    private val backend: String,
) {
    var problems by mutableStateOf<List<String>>(emptyList())
        private set

    var rejectedLarge by mutableStateOf(false)
        private set

    fun dismissProblems() {
        problems = emptyList()
        rejectedLarge = false
    }

    private fun report(reason: String, tooLarge: Boolean = false) {
        problems = problems + reason
        if (tooLarge) rejectedLarge = true
    }

    /** 放进来一份 [Intake]（已经定了是这个对话）。在主线程上调用。 */
    fun accept(intake: Intake) {
        intake.text?.takeIf { it.isNotBlank() }?.let(::addText)
        for (image in intake.images) {
            if (draft.attachments.size < maxImages) {
                draft.attachments.add(image)
            } else {
                addBytes(screenshotName(), Base64.getDecoder().decode(image.base64))
            }
        }
        if (intake.uris.isNotEmpty()) addFiles(intake.uris.map(platform::sharedFile))
    }

    /**
     * 撤回的排队消息（点了它，或按了停止）放回输入栏：文字接在已有草稿前面，附件和路径补上没有的；图片文件的缩小图配回文件上 （[ComposerDraft.putBackImages]）。
     */
    fun putBack(message: QueuedMessage) {
        val typed = draft.input.text.toString()
        draft.input.setTextAndPlaceCursorAtEnd(
            listOf(message.text, typed).filter { it.isNotBlank() }.joinToString("\n"),
        )
        message.files.forEach(draft.uploads::addPath)
        draft.attachments.addAll(
            draft
                .putBackImages(message.attachments)
                .filter { a -> draft.attachments.none { it.id == a.id } }
                .take(maxImages - draft.attachments.size),
        )
    }

    private fun addText(text: String) {
        if (text.length <= IntakeParser.MAX_INLINE_TEXT) {
            draft.input.setTextAndPlaceCursorAtEnd(
                IntakeParser.mergeDraft(draft.input.text.toString(), text),
            )
        } else {
            addBytes(Strings.composerSharedTextFile(), text.toByteArray())
        }
    }

    /** 选的、分享来的文件：原样复制进对话所在的主机，让 CLI 用工具去读。图片也复制原文件，另随消息内联一张缩小的给模型先看 （[FileUpload.inline]）。 */
    fun addFiles(files: List<PickedFile>) {
        if (files.size > FileLimits.MAX_FILES) {
            report(
                Strings.composerTooManyFiles(
                    FileLimits.MAX_FILES,
                    files.size - FileLimits.MAX_FILES,
                ),
            )
        }
        scope.launch { for (file in files.take(FileLimits.MAX_FILES)) addFile(file) }
    }

    private suspend fun CoroutineScope.addFile(file: PickedFile) {
        val (name, type) = withContext(Dispatchers.IO) { file.describe() }
        val size = withContext(Dispatchers.IO) { file.size() }
        if (FileLimits.tooLarge(size)) {
            report(FileLimits.tooLargeReason(name, size), tooLarge = true)
            return
        }
        val composer =
            bridge?.composer
                ?: run {
                    report(
                        Strings.composerNotCopied(
                            name,
                            deviceSettings.unavailable(backend)
                                ?: Strings.composerDeviceUnavailable(),
                        ),
                    )
                    return
                }
        val upload =
            FileUpload(
                UUID.randomUUID().toString(),
                FileLimits.label(name, size),
                fresh = true,
                local = file,
                rawName = name,
                mimeType = type,
                sizeBytes = size,
            )
        draft.uploads.add(upload)
        when {
            type?.startsWith("image/", ignoreCase = true) == true || AttachedPaths.isImage(name) ->
                launch { upload.inline = withContext(Dispatchers.IO) { file.loadImage() } }
            upload.isVideo ->
                launch {
                    upload.videoPreview = withContext(Dispatchers.IO) { file.loadVideoThumbnail() }
                }
        }
        launch { copyUpload(composer, file, name, upload) }
    }

    private suspend fun copyUpload(
        composer: HubComposerOps,
        file: PickedFile,
        name: String,
        upload: FileUpload,
    ) {
        val copied =
            withContext(Dispatchers.IO) {
                composer.uploadFile(backend, name, FileLimits.MAX_BYTES, file::open)
            }
        when {
            copied.path != null -> {
                upload.path = copied.path
                if (upload.removed) discardUpload(composer, upload)
            }
            copied.tooLarge -> {
                draft.uploads.remove(upload)
                report(FileLimits.tooLargeReason(name, null), tooLarge = true)
            }
            else -> upload.failed = true
        }
    }

    private fun addBytes(name: String, bytes: ByteArray) {
        val composer =
            bridge?.composer
                ?: run {
                    report(
                        Strings.composerNotCopied(
                            name,
                            deviceSettings.unavailable(backend)
                                ?: Strings.composerDeviceUnavailable(),
                        ),
                    )
                    return
                }
        val upload =
            FileUpload(
                UUID.randomUUID().toString(),
                FileLimits.label(name, bytes.size.toLong()),
                fresh = true,
                rawName = name,
            )
        draft.uploads.add(upload)
        scope.launch {
            val path = withContext(Dispatchers.IO) { composer.uploadBytes(backend, name, bytes) }
            if (path != null) upload.path = path else upload.failed = true
            if (upload.removed) discardUpload(composer, upload)
        }
    }

    fun remove(upload: FileUpload) {
        draft.uploads.remove(upload)
        upload.removed = true
        val composer = bridge?.composer ?: return
        scope.launch { discardUpload(composer, upload) }
    }

    private suspend fun discardUpload(composer: HubComposerOps, upload: FileUpload) {
        val path = upload.path ?: return
        if (!upload.fresh) return
        withContext(Dispatchers.IO) { composer.removeUpload(backend, path) }
    }

    private fun screenshotName(): String =
        Strings.composerScreenshotFile(
            LocalDateTime.now().format(DateTimeFormatter.ofPattern("yyyyMMdd-HHmmss")),
        )
}

/** 告诉用户哪些没有加进来、为什么。放在聊天页（Miuix 的 Scaffold）里。 */
@Composable
fun IntakeProblemsDialog(sink: IntakeSink) {
    val problems = sink.problems
    val message =
        rememberRetained(
            problems
                .takeIf { it.isNotEmpty() }
                ?.let { list ->
                    list.joinToString("\n") { Strings.composerProblemLine(it) } +
                        if (sink.rejectedLarge) "\n\n" + Strings.composerTooLargeAdvice() else ""
                },
        )
    NoticeDialog(
        show = problems.isNotEmpty(),
        title = Strings.composerIntakeProblemsTitle(),
        summary = message,
        onDismissRequest = sink::dismissProblems,
    )
}

/**
 * 「放进哪个对话」：外面送来的东西（分享、打开、截屏）放进新对话，还是接着最近那个对话。 只有当前对话有内容、或者后台还有对话在进行时才会问（见
 * [com.dzshzx.zeta.core.offerIntake]）。点外面或返回就不要了。
 *
 * 它在应用最外层、盖在所有页面上面，不在任何 Miuix 的 Scaffold 里，所以用窗口版的对话框（没有页面毛玻璃）。
 */
@Composable
fun IntakeChooser() {
    val conversations = LocalConversations.current
    IntakeChooserDialog(
        conversations = conversations,
        onDismissRequest = conversations::dropIntake,
    )
}

@Composable
internal fun IntakeChooserDialog(
    conversations: ConversationStore,
    onDismissRequest: () -> Unit,
    onPlace: (Boolean) -> Unit = { conversations.placeIntake(intoNew = it) },
) {
    val pending = conversations.pendingIntake
    val show = pending != null
    val latestShow by rememberUpdatedState(show)
    val latestDismiss by rememberUpdatedState(onDismissRequest)
    val latestPlace by rememberUpdatedState(onPlace)
    val guardedDismiss: () -> Unit = remember { { if (latestShow) latestDismiss() } }
    val guardedContinue: () -> Unit = remember { { if (latestShow) latestPlace(false) } }
    val guardedNewConversation: () -> Unit = remember { { if (latestShow) latestPlace(true) } }
    val message =
        rememberRetained(
            pending?.let {
                val summary = it.summary
                val title = conversations.intakeTarget()?.title?.clipLine(60)?.ifBlank { null }
                val lead = if (summary.first().isDigit()) "digit" else "other"
                if (title != null) Strings.composerIntakeAskTitled(lead, summary, title)
                else Strings.composerIntakeAsk(lead, summary)
            },
        )
    WindowDialog(
        show = show,
        modifier = Modifier.pointerInput(show) { if (!show) swallowOverlayTouches() },
        title = Strings.composerIntakeTitle(),
        summary = message,
        onDismissRequest = guardedDismiss,
        cornerRadius = ZetaCorner.Sheet,
        outsideMargin = DialogOutsideMargin,
        insideMargin = DpSize(DialogContentPadding, DialogContentPadding),
    ) {
        SyncDialogSystemBarsAppearance()
        InPanelSurface {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                ButtonBar(
                    ButtonBarAction(
                        Strings.composerContinueThis(),
                        role = ButtonRole.Primary,
                        onClick = guardedContinue,
                    ),
                )
                ButtonBar(
                    ButtonBarAction(
                        Strings.composerNewConversation(),
                        onClick = guardedNewConversation,
                    ),
                )
            }
        }
    }
}
