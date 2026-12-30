package com.dzshzx.zeta.ui.setup

import androidx.compose.animation.Crossfade
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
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
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.harness.HarnessConfigCore
import com.dzshzx.zeta.core.harness.HarnessExtensionsCore
import com.dzshzx.zeta.core.harness.TextDocument
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.FloatingBarPlacement
import com.dzshzx.zeta.ui.components.FloatingBarVisibility
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.StatusDotLabel
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.ChatPanelShape
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DiscardChangesDialog
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.HorizontalDivider
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaCard
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme
import top.yukonga.miuix.kmp.utils.overScrollVertical

@Composable
internal fun rememberConfigClient(
    backend: String,
    harness: String = Harnesses.DEFAULT,
): HarnessConfigCore {
    val bridge = LocalHubBridge.current
    val resolved = Harnesses.resolveOrDefault(harness)
    return remember(bridge, backend, resolved) {
        bridge?.let { HarnessConfigCore.of(it, backend, resolved) }
            ?: HarnessConfigCore(resolved) { _, _, _ ->
                throw ServeError(Strings.coreNotConnected())
            }
    }
}

@Composable
internal fun rememberAgyConfigClient(
    backend: String,
    harness: String = HarnessExtensionsCore.DEFAULT_HARNESS,
): HarnessExtensionsCore {
    val bridge = LocalHubBridge.current
    val resolved = Harnesses.resolveOrDefault(harness)
    return remember(bridge, backend, resolved) {
        bridge?.let { HarnessExtensionsCore.of(it, backend, resolved) }
            ?: HarnessExtensionsCore(resolved) { _, _, _ ->
                throw ServeError(Strings.coreNotConnected())
            }
    }
}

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
    private var latest = 0

    fun isBusy(key: String): Boolean = key in activeOps.values

    fun load(failTitle: String, op: () -> T) {
        lastLoad = failTitle to op
        loadError = null
        val ticket = ++latest
        scope.runConfig(op) { res ->
            if (ticket != latest) return@runConfig
            res.onSuccess { value = it }
                .onFailure {
                    if (value == null) loadError = it.problem()
                    else if (notice == null) notice = ConfigNotice(failTitle, it.problem())
                }
        }
    }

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
                    else notice = ConfigNotice(Strings.setupHarnessChangeFailed(), problem)
                    reload()
                }
        }
    }

    /** 不返回新内容的改动：没成就告知（标题 [failTitle]），成了调 [done]；成不成都照上一次的读法重读一遍（改了一半时页面也跟实际一致）。 */
    fun act(
        failTitle: String = Strings.setupHarnessChangeFailed(),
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

internal fun PreferenceGroupScope.loadPendingItem(
    error: String?,
    failTitle: String,
    onRetry: () -> Unit,
    onOpenSetup: (() -> Unit)? = null,
) =
    item(key = "load") {
        if (error == null) LoadingRow()
        else ConfigLoadErrorRow(failTitle, error, onRetry, onOpenSetup)
    }

@Composable
internal fun ConfigLoadErrorRow(
    title: String,
    error: String,
    onRetry: () -> Unit,
    onOpenSetup: (() -> Unit)? = null,
) {
    if (onOpenSetup == null) {
        ErrorRow(title, summary = error, onRetry = onRetry)
        return
    }
    NoticeRow(
        title = title,
        tone = StatusTone.Error,
        summary = error,
        endActions = { ActionPill(Strings.setupGoToSetup(), onClick = onOpenSetup) },
    )
}

internal fun groupTitle(title: String, count: Int?): String =
    count?.let { Strings.setupGroupCount(title, it) } ?: title

internal fun Throwable.problem(): String =
    message?.takeIf { it.isNotBlank() } ?: Strings.setupHarnessFailed()

internal data class ConfigNotice(val title: String, val message: String)

@Composable
internal fun ConfigNoticeDialog(notice: ConfigNotice?, onDismiss: () -> Unit) {
    val shown = rememberRetained(notice)
    NoticeDialog(
        show = notice != null,
        title = shown?.title,
        summary = shown?.message,
        closeText = Strings.setupHarnessGotIt(),
        onDismissRequest = onDismiss,
    )
}

internal fun sizeText(bytes: Long): String =
    when {
        bytes < 1024 -> "$bytes B"
        bytes < 1024 * 1024 -> "%.1f KiB".format(bytes / 1024.0)
        else -> "%.2f MiB".format(bytes / (1024.0 * 1024.0))
    }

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

@Composable
internal fun ConfigDocumentEditor(
    client: HarnessConfigCore,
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
    fun updateDraft(next: String) {
        draft = next
    }
    var mode by remember { mutableStateOf(DocumentMode.Preview) }
    var saving by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<ConfigNotice?>(null) }
    var conflict by remember { mutableStateOf(false) }
    var confirmDelete by remember { mutableStateOf(false) }
    var confirmLeave by remember { mutableStateOf(false) }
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
                    updateDraft(it.content)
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
                .onFailure { notice = ConfigNotice(Strings.setupHarnessSaveFailed(), it.problem()) }
        }
    }

    val context = LocalContext.current
    BackHandler(enabled = dirty && !confirmLeave) { confirmLeave = true }
    val leave = { if (dirty) confirmLeave = true else onBack() }
    val wrapLines = rememberWrapLines()
    val setWrapLines = rememberSetWrapLines()
    val previewListState = rememberLazyListState()
    val editorVerticalScroll = rememberScrollState()
    val editorHorizontalScroll = rememberScrollState()

    MiuixPageScaffold(
        title = title,
        onBack = leave,
        actions = {
            DocumentEditorMenu(
                loading = loading || loadError != null,
                saving = saving,
                canCopy = draft.isNotEmpty(),
                wrapLines = wrapLines,
                onCopy = { copyText(context, "document", draft) },
                onToggleWrap = { setWrapLines(!wrapLines) },
                deleteTitle = deleteTitle,
                onDelete = onDelete?.let { { confirmDelete = true } },
            )
        },
        bottomBar = {
            SaveBar(
                visible = dirty || saving,
                overLimit = overLimit,
                saving = saving,
                onDiscard = { updateDraft(saved) },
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
                            Strings.setupHarnessLoadFailed(),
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
                    wrapLines = wrapLines,
                    previewListState = previewListState,
                    editorVerticalScroll = editorVerticalScroll,
                    editorHorizontalScroll = editorHorizontalScroll,
                    onContentChange = ::updateDraft,
                    modifier = Modifier.weight(1f).padding(horizontal = CardGroupHorizontalPadding),
                )
            }
            Spacer(Modifier.height(ZetaSpacing.Md))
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

private fun TextDocument.baseSha(): String = if (exists) sha else ""

private fun initialMode(content: String): DocumentMode =
    if (content.isBlank()) DocumentMode.Edit else DocumentMode.Preview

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
        title = Strings.setupHarnessConflictTitle(),
        summary = Strings.setupHarnessConflictSummary(),
        confirmText = Strings.setupHarnessSaveAnyway(),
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
            confirmText = Strings.commonDelete(),
            destructive = true,
            onConfirm = onDelete,
            onDismissRequest = onDismissDelete,
        )
    }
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
    wrapLines: Boolean,
    previewListState: LazyListState,
    editorVerticalScroll: ScrollState,
    editorHorizontalScroll: ScrollState,
    onContentChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    ZetaCard(modifier = modifier.fillMaxWidth()) {
        DocumentCardHeader(fileLabel, sizeLine, overLimit, loading, mode, onModeChange)
        HorizontalDivider(Modifier.padding(horizontal = CardRowHorizontalPadding))
        Box(modifier = Modifier.fillMaxWidth().weight(1f)) {
            when {
                loading -> LoadingPlaceholder(fill = true)
                else ->
                    Crossfade(
                        targetState = mode,
                        animationSpec = ZetaMotion.EffectsFast,
                        label = "document_mode",
                    ) { current ->
                        DocumentBody(
                            mode = current,
                            content = content,
                            placeholder = placeholder,
                            editable = editable,
                            wrapLines = wrapLines,
                            previewListState = previewListState,
                            editorVerticalScroll = editorVerticalScroll,
                            editorHorizontalScroll = editorHorizontalScroll,
                            onStartEditing = { onModeChange(DocumentMode.Edit) },
                            onContentChange = onContentChange,
                        )
                    }
            }
        }
    }
}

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
        modifier = Modifier.fillMaxWidth().padding(CardRowPadding),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            imageVector = MiuixSymbolIcons.Notes,
            contentDescription = null,
            modifier = Modifier.size(ZetaIconSize.Lg),
            tint = colors.primary,
        )
        Spacer(Modifier.width(ZetaSpacing.Sm))
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = fileLabel,
                style = MiuixTheme.textStyles.body2,
                fontWeight = ZetaFontWeight.ItemTitle,
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = if (overLimit) Strings.setupHarnessOverLimit(sizeLine) else sizeLine,
                style = MiuixTheme.textStyles.footnote2,
                color = if (overLimit) colors.error else colors.onSurfaceVariantSummary,
            )
        }
        Spacer(Modifier.width(ZetaSpacing.Sm))
        SegmentedTabs(
            tabs = listOf(Strings.setupHarnessPreview(), Strings.setupHarnessEdit()),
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
    wrapLines: Boolean,
    previewListState: LazyListState,
    editorVerticalScroll: ScrollState,
    editorHorizontalScroll: ScrollState,
    onStartEditing: () -> Unit,
    onContentChange: (String) -> Unit,
) {
    when (mode) {
        DocumentMode.Preview ->
            DocumentPreview(
                content = content,
                placeholder = placeholder,
                listState = previewListState,
                onStartEditing = onStartEditing,
            )
        DocumentMode.Edit ->
            DocumentEditor(
                value = content,
                placeholder = placeholder,
                enabled = editable,
                wrapLines = wrapLines,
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
    listState: LazyListState,
    onStartEditing: () -> Unit,
) {
    val body = remember(content) { stripFrontmatter(content) }
    if (body.isBlank()) {
        PageMessage(
            title = Strings.setupHarnessEmptyDoc(),
            message = placeholder,
            modifier = Modifier.clickable(role = Role.Button, onClick = onStartEditing),
        )
        return
    }
    LazyStaticMarkdown(
        content = body,
        tone = MarkdownTone.Answer,
        modifier = Modifier.fillMaxSize().overScrollVertical(),
        contentPadding = PaddingValues(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.MdPlus),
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
                    .pointerInput(focusRequester) {
                        detectTapGestures { focusRequester.requestFocus() }
                    }
                    .overScrollVertical()
                    .verticalScroll(verticalScroll)
                    .let { if (wrapLines) it else it.horizontalScroll(horizontalScroll) }
                    .padding(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.MdPlus),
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

@Composable
private fun SaveBar(
    visible: Boolean,
    overLimit: Boolean,
    saving: Boolean,
    onDiscard: () -> Unit,
    onSave: () -> Unit,
) {
    FloatingBarVisibility(
        visible = visible,
        placement = FloatingBarPlacement.AtBottom,
        shadowBleed = PaddingValues(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.MdPlus),
        label = "save-bar",
    ) {
        Box(
            modifier =
                Modifier.fillMaxWidth()
                    .padding(horizontal = ZetaSpacing.Md, vertical = ZetaSpacing.SmPlus),
        ) {
            Box(modifier = Modifier.matchParentSize().chatPanelSurface())
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .clip(ChatPanelShape)
                        .padding(horizontal = ZetaSpacing.MdPlus, vertical = ZetaSpacing.SmPlus),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Md),
            ) {
                InPanelSurface {
                    UnsavedHint(overLimit, Modifier.weight(1f))
                    ActionPill(
                        text = Strings.setupHarnessDiscard(),
                        enabled = !saving,
                        onClick = onDiscard,
                    )
                    ActionPill(
                        text = Strings.commonSave(),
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

@Composable
private fun UnsavedHint(overLimit: Boolean, modifier: Modifier) {
    StatusDotLabel(
        if (overLimit) StatusTone.Error else StatusTone.Running,
        if (overLimit) Strings.setupHarnessOverLimitHint() else Strings.setupHarnessUnsaved(),
        modifier,
        mutedText = !overLimit,
        maxLines = 2,
    )
}
