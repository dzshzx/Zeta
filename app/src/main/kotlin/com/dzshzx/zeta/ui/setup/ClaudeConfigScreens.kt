package com.dzshzx.zeta.ui.setup

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.claude.AgyConfigCore
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.TextDocument
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.foldEnter
import com.dzshzx.zeta.ui.components.foldExit
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.BlurInteractionTracker
import com.dzshzx.zeta.ui.components.miuix.ChatPanelShape
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DiscardChangesDialog
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.glassFloatSurface
import com.dzshzx.zeta.ui.components.miuix.invalidateBackdropOnLayoutChange
import com.dzshzx.zeta.ui.components.miuix.layoutGeometryFingerprint
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.components.miuix.rememberStaticBlurFrozen
import com.dzshzx.zeta.ui.components.miuix.trackBlurInteraction
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.overScrollVertical

/** 主机 [backend] 上 Claude Code 自己的配置（~/.claude）的读写口子（经那台的核心），设置里各主机页面下的几页都用它。 */
@Composable
internal fun rememberConfigClient(
    backend: String,
    harness: String = Harnesses.DEFAULT,
): ClaudeConfigCore {
    val bridge = LocalHubBridge.current
    return remember(bridge, backend, harness) {
        bridge?.let { ClaudeConfigCore.of(it, backend, harness) }
            ?: ClaudeConfigCore(Harnesses.normalize(harness)) { _, _, _ ->
                throw ServeError(Strings.coreNotConnected())
            }
    }
}

/** 主机 [backend] 上指定工具 [harness] 的扩展配置（plugins / hooks / sidecars / Antigravity settings）的读写口子。 */
@Composable
internal fun rememberAgyConfigClient(
    backend: String,
    harness: String = AgyConfigCore.DEFAULT_HARNESS,
): AgyConfigCore {
    val bridge = LocalHubBridge.current
    return remember(bridge, backend, harness) {
        bridge?.let { AgyConfigCore.of(it, backend, harness) }
            ?: AgyConfigCore(Harnesses.normalize(harness)) { _, _, _ ->
                throw ServeError(Strings.coreNotConnected())
            }
    }
}

/** 在后台线程跑一个阻塞的配置操作，回到主线程交结果。 */
internal fun <T> CoroutineScope.runConfig(block: () -> T, done: (Result<T>) -> Unit) {
    launch {
        val result = withContext(Dispatchers.IO) { runCatching(block) }
        done(result)
    }
}

/**
 * 一页配置的读写状态：[value] 是读到的内容（还没读到时为 null），[working] 表示改动进行中，[notice] 是出错告知。读取和每次改动都返回整份新内容， 成功就替换
 * [value]。一次也没读出来时原因记在 [loadError]，卡片里显示出错行就地重试（[loadPendingItem]），不弹告知框。
 */
@Stable
internal class ConfigState<T>(private val scope: CoroutineScope) {
    var value by mutableStateOf<T?>(null)
    private val activeOps = mutableStateMapOf<Int, String?>()
    private var opSeq = 0

    val working: Boolean
        get() = activeOps.isNotEmpty()

    var notice by mutableStateOf<ConfigNotice?>(null)
    var loadError by mutableStateOf<String?>(null)
    private var lastLoad: Pair<String, () -> T>? = null
    // 每次读取或改动发出时领一个号，回来时只认最新的那个：还在路上的旧读取不会盖掉刚改好的内容
    private var latest = 0

    /** [key] 对应的行是否正在执行改动。 */
    fun isBusy(key: String): Boolean = key in activeOps.values

    /** 读取；已经读到过内容（刷新没成）时告知框标题用 [failTitle]。 */
    fun load(failTitle: String, op: () -> T) {
        lastLoad = failTitle to op
        loadError = null
        val ticket = ++latest
        scope.runConfig(op) { res ->
            if (ticket != latest) return@runConfig
            res.onSuccess { value = it }
                .onFailure {
                    if (value == null) loadError = it.problem()
                    // 改动没成后紧接着的重读也没成：留着「改动没成」那条，不让读取的告知盖掉真正的原因
                    else if (notice == null) notice = ConfigNotice(failTitle, it.problem())
                }
        }
    }

    /** 照上一次的读法再读一遍：出错行上的重试、改动后的刷新。 */
    fun reload() {
        lastLoad?.let { (title, op) -> load(title, op) }
    }

    /**
     * 改动；进行中 [working] 为 true。成功后在界面线程上替换 [value] 并调 [done]（如清空不随内容回填的输入框）。没成时把原因交给
     * [onError]（如显示在对话框里），没给就弹告知框； 再照上一次的读法重读一遍：多半是文件在别处改过，列出现在的样子。
     */
    fun change(
        key: String? = null,
        done: () -> Unit = {},
        onError: ((String) -> Unit)? = null,
        op: () -> T,
    ) {
        val opId = ++opSeq
        activeOps[opId] = key
        val ticket = ++latest
        scope.runConfig(op) { res ->
            activeOps.remove(opId)
            res.onSuccess {
                    if (ticket == latest) value = it else reload()
                    done()
                }
                .onFailure {
                    val problem = it.problem()
                    if (onError != null) onError(problem)
                    else notice = ConfigNotice(Strings.setupClaudeChangeFailed(), problem)
                    reload()
                }
        }
    }

    /** 不返回新内容的改动：没成就告知（标题 [failTitle]），成了调 [done]；成不成都照上一次的读法重读一遍（改了一半时页面也跟实际一致）。 */
    fun act(
        failTitle: String = Strings.setupClaudeChangeFailed(),
        key: String? = null,
        done: () -> Unit = {},
        op: () -> Unit,
    ) {
        val opId = ++opSeq
        activeOps[opId] = key
        scope.runConfig(op) { res ->
            activeOps.remove(opId)
            res.onSuccess { done() }.onFailure { notice = ConfigNotice(failTitle, it.problem()) }
            reload()
        }
    }
}

@Composable
internal fun <T> rememberConfigState(): ConfigState<T> {
    val scope = rememberCoroutineScope()
    return remember { ConfigState(scope) }
}

/**
 * 配置页所在的主机用不了（手机没有 Linux 环境、远程设备没连上）时去哪里设置：设备页在这台用不了时给出打开设置的动作，用得了时是 null。
 * 配置页读不出来时，原因是主机用不了就给这条出路，不给重试（重试也读不出来）。
 */
internal val LocalHostSetup = staticCompositionLocalOf<(() -> Unit)?> { null }

/**
 * 一组卡片在读到内容前的那一行：读取中是「正在读取…」，读不出来是出错行（[ConfigLoadErrorRow]）。配置页读不出来都用它， 不弹告知框：页面别处照常，用户在这一行重试或去设置。
 */
internal fun PreferenceGroupScope.loadPendingItem(
    error: String?,
    failTitle: String,
    onRetry: () -> Unit,
) =
    item(key = "load") {
        if (error == null) LoadingRow() else ConfigLoadErrorRow(failTitle, error, onRetry)
    }

/** 配置读不出来的一行：[title] 说读什么没成，[error] 是原因。主机用不了（[LocalHostSetup] 给了出路）时行尾是「去设置」，否则是重试。 */
@Composable
internal fun ConfigLoadErrorRow(title: String, error: String, onRetry: () -> Unit) {
    val setup = LocalHostSetup.current
    if (setup == null) {
        ErrorRow(title, summary = error, onRetry = onRetry)
        return
    }
    NoticeRow(
        title = title,
        tone = StatusTone.Error,
        summary = error,
        endActions = { ActionPill(Strings.setupGoToSetup(), onClick = setup) },
    )
}

/** 列表一组的标题：读到后在后面带上条数，还没读到时不写数。 */
internal fun groupTitle(title: String, count: Int?): String =
    count?.let { Strings.setupGroupCount(title, it) } ?: title

internal fun Throwable.problem(): String =
    message?.takeIf { it.isNotBlank() } ?: Strings.setupClaudeFailed()

internal data class ConfigNotice(val title: String, val message: String)

/** 读写配置出错时的告知框；要放在页面的 dialogs 里（MiuixPage）或页面骨架的内容里（MiuixPageScaffold）。 */
@Composable
internal fun ConfigNoticeDialog(notice: ConfigNotice?, onDismiss: () -> Unit) {
    val shown = rememberRetained(notice)
    NoticeDialog(
        show = notice != null,
        title = shown?.title,
        summary = shown?.message,
        closeText = Strings.setupClaudeGotIt(),
        onDismissRequest = onDismiss,
    )
}

internal fun sizeText(bytes: Long): String =
    when {
        bytes < 1024 -> "$bytes B"
        bytes < 1024 * 1024 -> "%.1f KiB".format(bytes / 1024.0)
        else -> "%.2f MiB".format(bytes / (1024.0 * 1024.0))
    }

/** 正文前面的 --- 前言块：预览时不显示（Markdown 会把它渲染成标题线）。 */
internal fun stripFrontmatter(text: String): String {
    if (!text.startsWith("---")) return text
    val lines = text.lines()
    if (lines.first().trim() != "---") return text
    val end = lines.drop(1).indexOfFirst { it.trim() == "---" }
    return if (end < 0) text else lines.drop(end + 2).joinToString("\n").trimStart('\n')
}

internal enum class DocumentMode {
    Preview,
    Edit,
}

private const val MAX_DOCUMENT_BYTES = 1024 * 1024

/**
 * 整页的文档编辑器，照 Eta 的记忆页：上面是文件卡片（预览 / 编辑），有改动时底下出现保存条。 [onDelete] 非空时顶栏有删除按钮。保存时检查文件在编辑期间是否被 Claude
 * 改过，改过就先问一声。
 */
@Composable
internal fun ConfigDocumentEditor(
    client: ClaudeConfigCore,
    path: String,
    title: String,
    fileLabel: String,
    placeholder: String,
    onBack: () -> Unit,
    onSaved: () -> Unit,
    deleteTitle: String = "",
    deleteMessage: String = "",
    onDelete: (() -> Unit)? = null,
) {
    val scope = rememberCoroutineScope()
    var loading by remember { mutableStateOf(true) }
    var saved by remember { mutableStateOf("") }
    var savedSha by remember { mutableStateOf<String?>(null) }
    var draft by remember { mutableStateOf("") }
    var mode by remember { mutableStateOf(DocumentMode.Preview) }
    var saving by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<ConfigNotice?>(null) }
    var conflict by remember { mutableStateOf(false) }
    var confirmDelete by remember { mutableStateOf(false) }
    var confirmLeave by remember { mutableStateOf(false) }
    // 读不出来时不给编辑：这时没有版本可比，保存会把原文件整个盖掉
    var loadError by remember { mutableStateOf<String?>(null) }
    var loads by remember { mutableStateOf(0) }
    val dirty = !loading && loadError == null && draft != saved
    val bytes = remember(draft) { draft.toByteArray().size }
    val overLimit = bytes > MAX_DOCUMENT_BYTES

    LaunchedEffect(path, loads) {
        loading = true
        loadError = null
        scope.runConfig({ client.read(path) }) { result ->
            result
                .onSuccess {
                    saved = it.content
                    draft = it.content
                    savedSha = it.baseSha()
                    mode = initialMode(it.content)
                }
                .onFailure { loadError = it.problem() }
            loading = false
        }
    }

    fun save(force: Boolean) {
        saving = true
        val content = draft
        // 强制保存时不比对版本，直接覆盖
        scope.runConfig({ client.write(path, content, savedSha.takeUnless { force }) }) { result ->
            saving = false
            result
                .onSuccess { sha ->
                    if (sha == null) {
                        conflict = true
                    } else {
                        saved = content
                        savedSha = sha
                        onSaved()
                    }
                }
                .onFailure { notice = ConfigNotice(Strings.setupClaudeSaveFailed(), it.problem()) }
        }
    }

    // 有没保存的改动时先拦下返回键（比外层页面的处理器晚注册，先收到）
    val context = LocalContext.current
    BackHandler(enabled = dirty) { confirmLeave = true }
    val leave = { if (dirty) confirmLeave = true else onBack() }
    val wrap = rememberDocumentWrapState(path)
    val pageBackdrop = rememberPageBackdrop()
    val interaction = remember { BlurInteractionTracker() }
    val previewListState = rememberLazyListState()
    val editorVerticalScroll = rememberScrollState()
    val editorHorizontalScroll = rememberScrollState()
    val blurFrozen =
        rememberDocumentEditorBlurFrozen(
            backdrop = pageBackdrop,
            interaction = interaction,
            mode = mode,
            loading = loading,
            saving = saving,
            loadError = loadError,
            draft = draft,
            wrapPreviewCode = wrap.previewCode,
            wrapEditor = wrap.editor,
            overlayOpen = hasEditorOverlay(conflict, confirmLeave, confirmDelete, notice),
            previewListState = previewListState,
            editorVerticalScroll = editorVerticalScroll,
            editorHorizontalScroll = editorHorizontalScroll,
        )

    MiuixPageScaffold(
        title = title,
        modifier = Modifier.trackBlurInteraction(interaction),
        onBack = leave,
        pageBackdrop = pageBackdrop,
        blurFrozen = blurFrozen,
        actions = {
            DocumentEditorMenu(
                loading = loading || loadError != null,
                saving = saving,
                canCopy = draft.isNotEmpty(),
                wrapLines = wrap.isWrapped(mode),
                onCopy = { copyText(context, "document", draft) },
                onToggleWrap = { wrap.toggle(mode) },
                deleteTitle = deleteTitle,
                onDelete = onDelete?.let { { confirmDelete = true } },
            )
        },
        bottomBar = {
            SaveBar(
                visible = dirty || saving,
                overLimit = overLimit,
                saving = saving,
                onDiscard = { draft = saved },
                onSave = { save(force = false) },
            )
        },
    ) { scope ->
        Column(modifier = Modifier.fillMaxSize().padding(scope.contentPadding)) {
            val error = loadError
            if (error != null) {
                PreferenceGroup {
                    item {
                        ErrorRow(
                            Strings.setupClaudeLoadFailed(),
                            summary = error,
                            onRetry = { loads++ },
                        )
                    }
                }
                Spacer(Modifier.weight(1f))
            } else {
                DocumentCard(
                    fileLabel = fileLabel,
                    sizeLine = "${sizeText(bytes.toLong())} / 1 MiB",
                    overLimit = overLimit,
                    loading = loading,
                    mode = mode,
                    onModeChange = { mode = it },
                    content = draft,
                    placeholder = placeholder,
                    editable = !saving,
                    wrapPreviewCode = wrap.previewCode,
                    wrapEditor = wrap.editor,
                    previewListState = previewListState,
                    editorVerticalScroll = editorVerticalScroll,
                    editorHorizontalScroll = editorHorizontalScroll,
                    pageBackdrop = pageBackdrop,
                    onContentChange = { draft = it },
                    modifier = Modifier.weight(1f).padding(horizontal = 16.dp),
                )
            }
            Spacer(Modifier.height(12.dp))
        }

        ConfigNoticeDialog(notice) { notice = null }
        EditorConfirmDialogs(
            conflict = conflict,
            onForceSave = {
                conflict = false
                save(force = true)
            },
            onDismissConflict = { conflict = false },
            confirmLeave = confirmLeave,
            onLeave = {
                confirmLeave = false
                onBack()
            },
            onDismissLeave = { confirmLeave = false },
            confirmDelete = confirmDelete,
            deleteTitle = deleteTitle,
            deleteMessage = deleteMessage,
            onDelete =
                onDelete?.let { delete ->
                    {
                        confirmDelete = false
                        delete()
                    }
                },
            onDismissDelete = { confirmDelete = false },
        )
    }
}

/** 写入时比对的版本；文件还不存在时是空串。 */
private fun TextDocument.baseSha(): String = if (exists) sha else ""

/** 空文件直接进编辑，有内容先预览。 */
private fun initialMode(content: String): DocumentMode =
    if (content.isBlank()) DocumentMode.Edit else DocumentMode.Preview

/** 文档编辑页预览与编辑两种模式的折行状态：预览默认代码不折行，编辑默认折行。 */
@Stable
private class DocumentWrapState(
    private val previewState: MutableState<Boolean>,
    private val editorState: MutableState<Boolean>,
) {
    val previewCode: Boolean
        get() = previewState.value

    val editor: Boolean
        get() = editorState.value

    fun isWrapped(mode: DocumentMode): Boolean =
        if (mode == DocumentMode.Preview) previewCode else editor

    fun toggle(mode: DocumentMode) {
        if (mode == DocumentMode.Preview) previewState.value = !previewState.value
        else editorState.value = !editorState.value
    }
}

@Composable
private fun rememberDocumentWrapState(path: String): DocumentWrapState {
    val previewCode = rememberSaveable(path, "preview") { mutableStateOf(false) }
    val editor = rememberSaveable(path, "editor") { mutableStateOf(true) }
    return remember(previewCode, editor) { DocumentWrapState(previewCode, editor) }
}

/** 文档编辑页右上角「更多」菜单：复制全文、自动折行开关，以及（可删除时）警示分组里的删除。 */
@Composable
private fun DocumentEditorMenu(
    loading: Boolean,
    saving: Boolean,
    canCopy: Boolean,
    wrapLines: Boolean,
    onCopy: () -> Unit,
    onToggleWrap: () -> Unit,
    deleteTitle: String,
    onDelete: (() -> Unit)?,
) {
    val entries = buildList {
        add(
            MenuEntry(
                items =
                    listOf(
                        MenuItem(
                            text = Strings.markdownCopyAll(),
                            icon = MiuixSymbolIcons.Copy,
                            enabled = !loading && canCopy,
                            onClick = onCopy,
                        ),
                        MenuItem(
                            text = Strings.markdownWrapLines(),
                            icon = ZetaIcons.WrapText,
                            enabled = !loading,
                            selected = wrapLines,
                            onClick = onToggleWrap,
                        ),
                    ),
            ),
        )
        if (onDelete != null) {
            add(
                MenuEntry(
                    items =
                        listOf(
                            MenuItem(
                                text = deleteTitle,
                                icon = MiuixSymbolIcons.Delete,
                                enabled = !loading && !saving,
                                alert = true,
                                onClick = onDelete,
                            ),
                        ),
                ),
            )
        }
    }
    TopBarMoreMenu(entries)
}

/** 编辑器的三个确认框：保存时文件已被改过、放弃未保存的更改、删除（[onDelete] 为 null 时没有）。 */
@Composable
private fun EditorConfirmDialogs(
    conflict: Boolean,
    onForceSave: () -> Unit,
    onDismissConflict: () -> Unit,
    confirmLeave: Boolean,
    onLeave: () -> Unit,
    onDismissLeave: () -> Unit,
    confirmDelete: Boolean,
    deleteTitle: String,
    deleteMessage: String,
    onDelete: (() -> Unit)?,
    onDismissDelete: () -> Unit,
) {
    ConfirmDialog(
        show = conflict,
        title = Strings.setupClaudeConflictTitle(),
        summary = Strings.setupClaudeConflictSummary(),
        confirmText = Strings.setupClaudeSaveAnyway(),
        destructive = true,
        onConfirm = onForceSave,
        onDismissRequest = onDismissConflict,
    )
    DiscardChangesDialog(
        show = confirmLeave,
        onDiscard = onLeave,
        onDismiss = onDismissLeave,
    )
    if (onDelete != null) {
        ConfirmDialog(
            show = confirmDelete,
            title = deleteTitle,
            summary = deleteMessage,
            confirmText = Strings.setupClaudeDelete(),
            destructive = true,
            onConfirm = onDelete,
            onDismissRequest = onDismissDelete,
        )
    }
}

private fun hasEditorOverlay(
    conflict: Boolean,
    confirmLeave: Boolean,
    confirmDelete: Boolean,
    notice: ConfigNotice?,
): Boolean = conflict || confirmLeave || confirmDelete || notice != null

private data class DocumentEditorBlurKey(
    val windowFocused: Boolean,
    val mode: DocumentMode,
    val loading: Boolean,
    val saving: Boolean,
    val loadError: String?,
    val draft: String,
    val wrapPreviewCode: Boolean,
    val wrapEditor: Boolean,
    val overlayOpen: Boolean,
    val layoutFingerprint: Long,
    val scrollX: Int,
    val scrollY: Int,
)

@Composable
private fun rememberDocumentEditorBlurFrozen(
    backdrop: PageLayerBackdrop?,
    interaction: BlurInteractionTracker,
    mode: DocumentMode,
    loading: Boolean,
    saving: Boolean,
    loadError: String?,
    draft: String,
    wrapPreviewCode: Boolean,
    wrapEditor: Boolean,
    overlayOpen: Boolean,
    previewListState: LazyListState,
    editorVerticalScroll: ScrollState,
    editorHorizontalScroll: ScrollState,
): Boolean {
    val windowFocused = LocalWindowInfo.current.isWindowFocused
    return rememberStaticBlurFrozen(
        backdrop = backdrop,
        interaction = interaction,
        blocked = {
            if (mode == DocumentMode.Preview) previewListState.isScrollInProgress
            else
                editorVerticalScroll.isScrollInProgress ||
                    (!wrapEditor && editorHorizontalScroll.isScrollInProgress)
        },
        extraKey = {
            DocumentEditorBlurKey(
                windowFocused = windowFocused,
                mode = mode,
                loading = loading,
                saving = saving,
                loadError = loadError,
                draft = draft,
                wrapPreviewCode = wrapPreviewCode,
                wrapEditor = wrapEditor,
                overlayOpen = overlayOpen,
                layoutFingerprint =
                    if (mode == DocumentMode.Preview) {
                        layoutGeometryFingerprint(previewListState.layoutInfo)
                    } else {
                        0L
                    },
                scrollX =
                    if (mode == DocumentMode.Edit && !wrapEditor) editorHorizontalScroll.value
                    else 0,
                scrollY = if (mode == DocumentMode.Edit) editorVerticalScroll.value else 0,
            )
        },
    )
}

@Composable
private fun DocumentCard(
    fileLabel: String,
    sizeLine: String,
    overLimit: Boolean,
    loading: Boolean,
    mode: DocumentMode,
    onModeChange: (DocumentMode) -> Unit,
    content: String,
    placeholder: String,
    editable: Boolean,
    wrapPreviewCode: Boolean,
    wrapEditor: Boolean,
    previewListState: LazyListState,
    editorVerticalScroll: ScrollState,
    editorHorizontalScroll: ScrollState,
    pageBackdrop: PageLayerBackdrop?,
    onContentChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    Card(modifier = modifier.fillMaxWidth()) {
        DocumentCardHeader(fileLabel, sizeLine, overLimit, loading, mode, onModeChange)
        HorizontalDivider(Modifier.padding(horizontal = 16.dp))
        Box(modifier = Modifier.fillMaxWidth().weight(1f)) {
            when {
                loading -> LoadingPlaceholder(fill = true)
                else ->
                    Crossfade(
                        targetState = mode,
                        animationSpec = DocumentModeFadeSpec,
                        label = "document_mode",
                    ) { current ->
                        DocumentBody(
                            mode = current,
                            content = content,
                            placeholder = placeholder,
                            editable = editable,
                            wrapPreviewCode = wrapPreviewCode,
                            wrapEditor = wrapEditor,
                            previewListState = previewListState,
                            editorVerticalScroll = editorVerticalScroll,
                            editorHorizontalScroll = editorHorizontalScroll,
                            pageBackdrop = pageBackdrop,
                            onStartEditing = { onModeChange(DocumentMode.Edit) },
                            onContentChange = onContentChange,
                        )
                    }
            }
        }
    }
}

/** 文件卡片的头：文件名、大小（超过上限标红）、预览 / 编辑切换。 */
@Composable
internal fun DocumentCardHeader(
    fileLabel: String,
    sizeLine: String,
    overLimit: Boolean,
    loading: Boolean,
    mode: DocumentMode,
    onModeChange: (DocumentMode) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            imageVector = MiuixSymbolIcons.Notes,
            contentDescription = null,
            modifier = Modifier.size(18.dp),
            tint = colors.primary,
        )
        Spacer(Modifier.width(8.dp))
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = fileLabel,
                style = MiuixTheme.textStyles.body2,
                fontWeight = FontWeight.Medium,
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = if (overLimit) Strings.setupClaudeOverLimit(sizeLine) else sizeLine,
                style = MiuixTheme.textStyles.footnote2,
                color = if (overLimit) colors.error else colors.onSurfaceVariantSummary,
            )
        }
        Spacer(Modifier.width(8.dp))
        SegmentedTabs(
            tabs = listOf(Strings.setupClaudePreview(), Strings.setupClaudeEdit()),
            selectedIndex = DocumentMode.entries.indexOf(mode),
            onSelect = { index -> DocumentMode.entries.getOrNull(index)?.let(onModeChange) },
            modifier = Modifier.width(160.dp),
            enabled = !loading,
        )
    }
}

@Composable
private fun DocumentBody(
    mode: DocumentMode,
    content: String,
    placeholder: String,
    editable: Boolean,
    wrapPreviewCode: Boolean,
    wrapEditor: Boolean,
    previewListState: LazyListState,
    editorVerticalScroll: ScrollState,
    editorHorizontalScroll: ScrollState,
    pageBackdrop: PageLayerBackdrop?,
    onStartEditing: () -> Unit,
    onContentChange: (String) -> Unit,
) {
    when (mode) {
        DocumentMode.Preview ->
            DocumentPreview(
                content = content,
                placeholder = placeholder,
                wrapCode = wrapPreviewCode,
                listState = previewListState,
                pageBackdrop = pageBackdrop,
                onStartEditing = onStartEditing,
            )
        DocumentMode.Edit ->
            DocumentEditor(
                value = content,
                placeholder = placeholder,
                enabled = editable,
                wrapLines = wrapEditor,
                verticalScroll = editorVerticalScroll,
                horizontalScroll = editorHorizontalScroll,
                onValueChange = onContentChange,
            )
    }
}

@Composable
private fun DocumentPreview(
    content: String,
    placeholder: String,
    wrapCode: Boolean,
    listState: LazyListState,
    pageBackdrop: PageLayerBackdrop?,
    onStartEditing: () -> Unit,
) {
    val body = remember(content) { stripFrontmatter(content) }
    if (body.isBlank()) {
        PageMessage(
            title = Strings.setupClaudeEmptyDoc(),
            message = placeholder,
            modifier = Modifier.clickable(onClick = onStartEditing),
        )
        return
    }
    LazyStaticMarkdown(
        content = body,
        tone = MarkdownTone.Answer,
        modifier =
            Modifier.fillMaxSize()
                .overScrollVertical()
                .invalidateBackdropOnLayoutChange(pageBackdrop, listState),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 14.dp),
        wrapCode = wrapCode,
        listState = listState,
    )
}

@Composable
private fun DocumentEditor(
    value: String,
    placeholder: String,
    enabled: Boolean,
    wrapLines: Boolean,
    verticalScroll: ScrollState,
    horizontalScroll: ScrollState,
    onValueChange: (String) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val focusRequester = remember { FocusRequester() }
    val textStyle = MiuixTheme.textStyles.body2.copy(lineHeight = 22.sp)
    BoxWithConstraints(modifier = Modifier.fillMaxSize()) {
        val innerMinWidth = (maxWidth - 32.dp).coerceAtLeast(0.dp)
        val fieldModifier =
            if (wrapLines) Modifier.fillMaxWidth() else Modifier.widthIn(min = innerMinWidth)
        Box(
            modifier =
                Modifier.fillMaxSize()
                    .clickable(interactionSource = null, indication = null) {
                        focusRequester.requestFocus()
                    }
                    .overScrollVertical()
                    .verticalScroll(verticalScroll)
                    .let { if (wrapLines) it else it.horizontalScroll(horizontalScroll) }
                    .padding(horizontal = 16.dp, vertical = 14.dp),
        ) {
            if (value.isEmpty())
                Text(
                    text = placeholder,
                    style = textStyle,
                    color = colors.onBackgroundVariant,
                    modifier = Modifier.widthIn(max = innerMinWidth),
                )
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                enabled = enabled,
                textStyle = textStyle.copy(color = colors.onBackground),
                cursorBrush = SolidColor(colors.primary),
                modifier = fieldModifier.focusRequester(focusRequester),
            )
        }
    }
}

private val DocumentModeFadeSpec = tween<Float>(180)
private val SaveBarEnter = foldEnter(Alignment.Top)
private val SaveBarExit = foldExit(Alignment.Top)

@Composable
private fun SaveBar(
    visible: Boolean,
    overLimit: Boolean,
    saving: Boolean,
    onDiscard: () -> Unit,
    onSave: () -> Unit,
) {
    AnimatedVisibility(
        visible = visible,
        enter = SaveBarEnter,
        exit = SaveBarExit,
    ) {
        Box(modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 10.dp)) {
            Box(modifier = Modifier.matchParentSize().graphicsLayer().glassFloatSurface())
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .clip(ChatPanelShape)
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                OnGlassPanel {
                    UnsavedHint(overLimit, Modifier.weight(1f))
                    ActionPill(
                        text = Strings.setupClaudeDiscard(),
                        enabled = !saving,
                        onClick = onDiscard,
                    )
                    ActionPill(
                        text =
                            if (saving) Strings.setupClaudeSaving() else Strings.setupClaudeSave(),
                        enabled = !overLimit,
                        loading = saving,
                        primary = true,
                        onClick = onSave,
                    )
                }
            }
        }
    }
}

/** 保存条左边的提示：未保存的更改，超过上限时标红并提示删减。 */
@Composable
private fun UnsavedHint(overLimit: Boolean, modifier: Modifier) {
    StatusDotLabel(
        if (overLimit) StatusTone.Error else StatusTone.Running,
        if (overLimit) Strings.setupClaudeOverLimitHint() else Strings.setupClaudeUnsaved(),
        modifier,
        mutedText = !overLimit,
        maxLines = 2,
    )
}
