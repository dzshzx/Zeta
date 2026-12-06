package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.hub.RemoteDirConfirmOutcome
import com.dzshzx.zeta.core.hub.RemoteDirEntry
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.hub.RemoteDirPickerSnapshot
import com.dzshzx.zeta.core.hub.RemoteDirShortcut
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.CardListSegment
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.SyncMiuixTopBar
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSection
import com.dzshzx.zeta.ui.components.miuix.glassFloatSurface
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.rememberRetained
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.VerticalScrollBar
import top.yukonga.miuix.kmp.basic.rememberScrollBarAdapter
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 默认工作目录核对不了时弹窗询问「仍然保存」所需信息。 */
internal data class AskSavePrompt(val path: String, val reason: String, val off: Boolean)

/**
 * 远程目录选择器的极薄视图绑定适配器：状态机留在 Go 中枢 `hub/dirpicker.State`，本类仅维护单调 `latestAppliedSeq` 去重、`dismissed`
 * 保护、原生输入框本地 `dirty`（含 `ProblemInvalid` 编辑标脏）与隐藏项本地过滤。
 */
internal class DirPickerAdapter(val mode: RemoteDirPickerMode, initialInput: String) {
    var pickerId: String? = null
        private set

    var latestAppliedSeq: Long = 0L
        private set

    var dismissed: Boolean = false
        private set

    var snapshot: RemoteDirPickerSnapshot by
        mutableStateOf(RemoteDirPickerSnapshot(pickerId = "", stateSeq = 0L, loading = true))
        private set

    var input: String by mutableStateOf(initialInput)
        private set

    var dirty: Boolean by mutableStateOf(false)
        private set

    private var invalidInput: String? = null

    var showHidden: Boolean by mutableStateOf(false)
        private set

    var loading: Boolean by mutableStateOf(true)
        private set

    var checking: Boolean by mutableStateOf(false)
        private set

    var transportError: String by mutableStateOf("")
        private set

    val visibleEntries: List<RemoteDirEntry> by derivedStateOf {
        if (showHidden) snapshot.entries else snapshot.entries.filterNot { it.name.startsWith(".") }
    }

    val unreachableReason: String
        get() = snapshot.unreachable.ifEmpty { transportError }

    val isUnreachable: Boolean
        get() = unreachableReason.isNotEmpty()

    val dimList: Boolean
        get() = !isUnreachable && dirty && snapshot.problem.isEmpty()

    val parent: String?
        get() = snapshot.parent.takeIf { it.isNotEmpty() }

    val canConfirm: Boolean
        get() =
            when {
                loading || checking || pickerId == null -> false
                isUnreachable -> if (dirty) input.trim().isNotEmpty() else snapshot.canConfirm
                else -> snapshot.canConfirm && !dirty
            }

    fun toggleShowHidden() {
        showHidden = !showHidden
    }

    fun updateInput(text: String) {
        input = text
        dirty =
            if (invalidInput != null) {
                text != invalidInput
            } else {
                text.trim() != snapshot.path
            }
    }

    fun beginGo(): String? {
        if (dismissed || checking) return null
        val id = pickerId ?: return null
        loading = true
        dirty = false
        invalidInput = null
        transportError = ""
        return id
    }

    fun beginConfirm(): Pair<String, String?>? {
        if (dismissed || !canConfirm) return null
        val id = pickerId ?: return null
        checking = true
        return id to (if (isUnreachable) input else null)
    }

    fun applySnapshot(next: RemoteDirPickerSnapshot): Boolean {
        if (dismissed || next.stale || next.closed) return false
        if (pickerId != null && next.pickerId != pickerId) return false
        if (next.stateSeq < latestAppliedSeq) return false
        pickerId = next.pickerId
        latestAppliedSeq = next.stateSeq
        snapshot = next
        loading = next.loading
        checking = next.checking
        transportError = ""
        syncInput(next)
        return true
    }

    private fun syncInput(next: RemoteDirPickerSnapshot) {
        if (next.problemKind == "invalid") {
            if (next.input.isNotEmpty()) input = next.input
            invalidInput = input
            dirty = false
            return
        }
        invalidInput = null
        val forceSync = next.confirmOutcome == RemoteDirConfirmOutcome.Blocked
        if (next.path.isNotEmpty() && (!dirty || forceSync)) {
            input = next.path
            dirty = false
        }
    }

    fun applyTransportFailure(err: Throwable) {
        if (dismissed) return
        loading = false
        checking = false
        transportError = err.message?.takeIf { it.isNotEmpty() } ?: Strings.coreNotConnected()
    }

    fun confirmTransportError(err: Throwable): AskSavePrompt? {
        if (dismissed) return null
        checking = false
        val reason = err.message?.takeIf { it.isNotEmpty() } ?: Strings.coreNotConnected()
        return AskSavePrompt(
            path = input.trim().ifEmpty { snapshot.path },
            reason = reason,
            off = false,
        )
    }

    fun dismiss(): String? {
        dismissed = true
        loading = false
        checking = false
        val id = pickerId
        pickerId = null
        return id
    }
}

private data class PickerGoRequest(
    val action: String = "",
    val path: String = "",
    val name: String = "",
    val input: String? = null,
)

/**
 * 远程主机目录选择器全屏滑入页（样式照 `LinuxFilesScreen`）：
 * - 顶部玻璃大标题 + 副标题；右上角菜单含「显示隐藏文件夹」（默认关不保存）与「刷新」；
 * - 可编辑路径栏（编辑/聚焦时高亮边框并显示「前往」）+ 快捷入口横排（默认/家/根 + 最近最多 6 个带时钟图标）；
 * - 仅列文件夹（指向目录的符号链接副标题 `→ 目标`），`/` 时不显示「上级目录」；
 * - 底部固定蓝色「使用此目录」按钮；覆盖正常、输入中、进不去、连不上、超 2000 项五种状态。
 */
@Composable
internal fun RemoteDirPickerScreen(
    backend: String,
    mode: RemoteDirPickerMode,
    initialPath: String,
    onSelected: (String) -> Unit,
    onBack: () -> Unit,
    openKey: Int = 0,
    active: Boolean = true,
) {
    val deviceSettings = LocalDeviceSettings.current
    val scope = rememberCoroutineScope()
    val focusManager = LocalFocusManager.current
    val deviceName = deviceSettings.backendName(backend)
    val state = remember(backend, mode, openKey) { DirPickerAdapter(mode, initialPath) }
    val listState = rememberLazyListState()
    var askSave by remember(state) { mutableStateOf<AskSavePrompt?>(null) }

    val closeSession: () -> Unit = { state.dismiss()?.let(deviceSettings::closeDirPicker) }
    val go: (PickerGoRequest) -> Unit = { req ->
        val id = state.beginGo()
        if (id != null) {
            focusManager.clearFocus()
            launchDirGo(scope, deviceSettings, state, listState, id, req)
        }
    }
    val reload: () -> Unit = {
        val rawInput = if (state.isUnreachable && state.dirty) state.input else null
        go(PickerGoRequest(action = "reload", input = rawInput))
    }
    val confirm: () -> Unit = {
        val pair = state.beginConfirm()
        if (pair != null) {
            focusManager.clearFocus()
            launchDirConfirm(
                scope = scope,
                deviceSettings = deviceSettings,
                backend = backend,
                state = state,
                pickerId = pair.first,
                rawInput = pair.second,
                onSelected = { path ->
                    closeSession()
                    onSelected(path)
                },
                onAskSave = { askSave = it },
            )
        }
    }
    val close: () -> Unit = {
        closeSession()
        onBack()
    }

    LaunchedEffect(active) {
        if (!active) {
            closeSession()
            askSave = null
        }
    }
    DisposableEffect(state) { onDispose { closeSession() } }

    LaunchedEffect(state) {
        val opened =
            withContext(Dispatchers.IO) { deviceSettings.openDirPicker(backend, mode, initialPath) }
        val snap = opened.getOrElse {
            state.applyTransportFailure(it)
            return@LaunchedEffect
        }
        if (!state.applySnapshot(snap)) {
            deviceSettings.closeDirPicker(snap.pickerId)
            return@LaunchedEffect
        }
        val listed =
            withContext(Dispatchers.IO) {
                deviceSettings.goDirPicker(snap.pickerId, action = "reload")
            }
        listed.fold(state::applySnapshot, state::applyTransportFailure)
    }

    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    MiuixPageScaffold(
        title = pickerTitle(mode),
        onBack = close,
        isContentScrolled = scrolled,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Refresh,
                Strings.setupLinuxFilesRefresh(),
                enabled = !state.checking,
                onClick = reload,
            )
            PickerMenu(
                showHidden = state.showHidden,
                checking = state.checking,
                onToggleHidden = state::toggleShowHidden,
            )
        },
        bottomBar = { BottomConfirmBar(enabled = state.canConfirm, onClick = confirm) },
    ) { pageScope ->
        SyncMiuixTopBar(pageScope, listState)
        Box(Modifier.fillMaxSize()) {
            PickerScaffoldBody(
                pageScope = pageScope,
                listState = listState,
                subtitle = pickerSubtitle(mode, deviceName),
                state = state,
                onGo = go,
                onRetry = reload,
            )
            UncheckedCwdDialog(
                backend = backend,
                deviceName = deviceName,
                askSave = askSave,
                onDismiss = { askSave = null },
                onSaved = { path ->
                    askSave = null
                    closeSession()
                    onSelected(path)
                },
            )
        }
    }
}

private fun launchDirGo(
    scope: CoroutineScope,
    deviceSettings: DeviceSettingsStore,
    state: DirPickerAdapter,
    listState: LazyListState,
    pickerId: String,
    req: PickerGoRequest,
) {
    scope.launch {
        listState.scrollToItem(0)
        val result =
            withContext(Dispatchers.IO) {
                deviceSettings.goDirPicker(
                    pickerId = pickerId,
                    action = req.action,
                    path = req.path,
                    name = req.name,
                    input = req.input,
                )
            }
        result.fold(state::applySnapshot, state::applyTransportFailure)
    }
}

private fun launchDirConfirm(
    scope: CoroutineScope,
    deviceSettings: DeviceSettingsStore,
    backend: String,
    state: DirPickerAdapter,
    pickerId: String,
    rawInput: String?,
    onSelected: (String) -> Unit,
    onAskSave: (AskSavePrompt) -> Unit,
) {
    scope.launch {
        val result =
            withContext(Dispatchers.IO) { deviceSettings.confirmDirPicker(pickerId, rawInput) }
        val snap = result.getOrElse { err ->
            val fallback = state.confirmTransportError(err) ?: return@launch
            if (state.mode == RemoteDirPickerMode.DefaultCwd) {
                onAskSave(fallback)
            } else if (fallback.path.isNotEmpty()) {
                onSelected(fallback.path)
            }
            return@launch
        }
        if (!state.applySnapshot(snap)) return@launch
        when (snap.confirmOutcome) {
            RemoteDirConfirmOutcome.Accept -> {
                if (state.mode == RemoteDirPickerMode.DefaultCwd) {
                    deviceSettings.applyDefaultCwdLocally(backend, snap.confirmPath)
                }
                onSelected(snap.confirmPath)
            }
            RemoteDirConfirmOutcome.AskSave ->
                onAskSave(AskSavePrompt(snap.confirmPath, snap.uncheckedReason, snap.off))
            RemoteDirConfirmOutcome.Blocked,
            null -> Unit
        }
    }
}

@Composable
private fun PickerScaffoldBody(
    pageScope: MiuixPageContentScope,
    listState: LazyListState,
    subtitle: String,
    state: DirPickerAdapter,
    onGo: (PickerGoRequest) -> Unit,
    onRetry: () -> Unit,
) {
    val dir = LocalLayoutDirection.current
    val listPadding =
        PaddingValues(
            start = pageScope.contentPadding.calculateLeftPadding(dir),
            top = pageScope.contentPadding.calculateTopPadding(),
            end = pageScope.contentPadding.calculateRightPadding(dir),
            bottom = pageScope.contentPadding.calculateBottomPadding() + 12.dp,
        )
    Box(Modifier.fillMaxSize()) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize().miuixPageScroll(pageScope),
            contentPadding = listPadding,
        ) {
            item(key = "subtitle") { FooterHint(subtitle) }
            item(key = "path_bar") {
                PathInputBar(
                    value = state.input,
                    dirty = state.dirty,
                    enabled = !state.checking,
                    onValueChange = state::updateInput,
                    onSubmit = { onGo(PickerGoRequest(path = state.input)) },
                )
            }
            if (state.snapshot.shortcuts.isNotEmpty()) {
                item(key = "shortcuts") {
                    ShortcutChipsRow(
                        shortcuts = state.snapshot.shortcuts,
                        enabled = !state.checking,
                        onSelect = { onGo(PickerGoRequest(path = it)) },
                    )
                }
            }
            pickerBodyItems(
                state = state,
                onGoUp = { onGo(PickerGoRequest(action = "up")) },
                onEnter = { name -> onGo(PickerGoRequest(action = "enter", name = name)) },
                onRetry = onRetry,
            )
        }
        VerticalScrollBar(
            adapter = rememberScrollBarAdapter(listState),
            modifier = Modifier.align(Alignment.CenterEnd).fillMaxHeight(),
            trackPadding = listPadding,
        )
    }
}

@Composable
private fun UncheckedCwdDialog(
    backend: String,
    deviceName: String,
    askSave: AskSavePrompt?,
    onDismiss: () -> Unit,
    onSaved: (String) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val last = rememberRetained(askSave)
    ConfirmDialog(
        show = askSave != null,
        title = Strings.dirPickerUncheckedTitle(),
        summary = last?.let { uncheckedDialogSummary(deviceName, it) },
        confirmText = Strings.setupClaudeSaveAnyway(),
        onConfirm = {
            askSave?.let { pending ->
                deviceSettings.setDefaultCwd(backend, pending.path)
                onSaved(pending.path)
            }
        },
        onDismissRequest = onDismiss,
    )
}

private fun pickerTitle(mode: RemoteDirPickerMode): String =
    if (mode == RemoteDirPickerMode.DefaultCwd) Strings.setupDefaultCwd()
    else Strings.chatCwdTitle()

private fun pickerSubtitle(mode: RemoteDirPickerMode, deviceName: String): String =
    if (mode == RemoteDirPickerMode.DefaultCwd) Strings.dirPickerDefaultCwdSubtitle(deviceName)
    else Strings.chatCwdRemote(deviceName)

private fun uncheckedDialogSummary(deviceName: String, pending: AskSavePrompt): String {
    val path = noBreakPath(pending.path)
    return if (pending.off) Strings.dirPickerOffMessage(deviceName, path)
    else Strings.dirPickerUncheckedMessage(deviceName, path, pending.reason)
}

@Composable
private fun PickerMenu(
    showHidden: Boolean,
    checking: Boolean,
    onToggleHidden: () -> Unit,
) {
    TopBarMoreMenu(
        listOf(
            MenuEntry(
                items =
                    listOf(
                        MenuItem(
                            text = Strings.dirPickerShowHidden(),
                            selected = showHidden,
                            onClick = { if (!checking) onToggleHidden() },
                        ),
                    ),
            ),
        ),
    )
}

@Composable
private fun PathInputBar(
    value: String,
    dirty: Boolean,
    enabled: Boolean,
    onValueChange: (String) -> Unit,
    onSubmit: () -> Unit,
) {
    var focused by remember { mutableStateOf(false) }
    TextField(
        value = value,
        onValueChange = onValueChange,
        modifier =
            Modifier.fillMaxWidth().padding(horizontal = 12.dp).onFocusChanged {
                focused = it.isFocused
            },
        label = Strings.dirPickerPathHint(),
        enabled = enabled,
        showClearButton = true,
        singleLine = true,
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Go, autoCorrectEnabled = false),
        keyboardActions = KeyboardActions(onGo = { if (enabled) onSubmit() }),
        trailingIcon =
            if (focused || dirty) {
                {
                    Text(
                        text = Strings.dirPickerGo(),
                        style = MiuixTheme.textStyles.button,
                        color = MiuixTheme.colorScheme.primary,
                        maxLines = 1,
                        modifier =
                            Modifier.clip(RoundedCornerShape(ZetaCorner.S))
                                .clickable(enabled = enabled, onClick = onSubmit)
                                .padding(horizontal = 6.dp, vertical = 2.dp),
                    )
                }
            } else {
                null
            },
    )
}

@Composable
private fun ShortcutChipsRow(
    shortcuts: List<RemoteDirShortcut>,
    enabled: Boolean,
    onSelect: (String) -> Unit,
) {
    val scroll = rememberScrollState()
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        modifier =
            Modifier.fillMaxWidth()
                .overflowFade(scroll, Orientation.Horizontal)
                .horizontalScroll(scroll)
                .padding(horizontal = 12.dp, vertical = 10.dp),
    ) {
        shortcuts.forEach { item ->
            ActionPill(
                text = shortcutLabel(item),
                onClick = { onSelect(item.path) },
                icon = if (item.kind == RemoteDirShortcutKind.Recent) ZetaIcons.Clock else null,
                enabled = enabled,
            )
        }
    }
}

private fun shortcutLabel(item: RemoteDirShortcut): String =
    when (item.kind) {
        RemoteDirShortcutKind.Default -> Strings.dirPickerShortcutDefault()
        RemoteDirShortcutKind.Home -> Strings.dirPickerShortcutHome()
        RemoteDirShortcutKind.Root -> Strings.dirPickerShortcutRoot()
        RemoteDirShortcutKind.Recent -> item.label.ifEmpty { item.path }
    }

private fun LazyListScope.pickerBodyItems(
    state: DirPickerAdapter,
    onGoUp: () -> Unit,
    onEnter: (String) -> Unit,
    onRetry: () -> Unit,
) {
    when {
        state.loading ->
            item(key = "loading") { CardListSegment(index = 0, count = 1) { LoadingRow() } }
        state.isUnreachable ->
            item(key = "unreachable") { UnreachableGroup(state.unreachableReason, onRetry) }
        state.snapshot.problem.isNotEmpty() ->
            problemItems(state.parent, state.snapshot.problem, onGoUp, onRetry)
        else -> folderListItems(state, onGoUp, onEnter)
    }
}

private fun LazyListScope.problemItems(
    parent: String?,
    problem: String,
    onGoUp: () -> Unit,
    onRetry: () -> Unit,
) {
    val offset = if (parent != null) 1 else 0
    if (parent != null) {
        item(key = "..") {
            CardListSegment(index = 0, count = offset + 1) {
                ParentDirRow(parent = parent, onClick = onGoUp)
            }
        }
    }
    item(key = "problem") {
        CardListSegment(index = offset, count = offset + 1) {
            ErrorRow(
                Strings.dirPickerCantOpen(),
                summary = noBreakPath(problem),
                onRetry = onRetry,
            )
        }
    }
}

private fun LazyListScope.folderListItems(
    state: DirPickerAdapter,
    onGoUp: () -> Unit,
    onEnter: (String) -> Unit,
) {
    val parent = state.parent
    val entries = state.visibleEntries
    val offset = if (parent != null) 1 else 0
    val count = offset + maxOf(entries.size, 1)
    val dimAlpha = if (state.dimList) DIM_LIST_ALPHA else 1f
    val dimModifier = Modifier.graphicsLayer {
        alpha = dimAlpha
        compositingStrategy = CompositingStrategy.ModulateAlpha
    }

    if (parent != null) {
        item(key = "..") {
            CardListSegment(index = 0, count = count) {
                Box(dimModifier) { ParentDirRow(parent = parent, onClick = onGoUp) }
            }
        }
    }
    cardSection(
        entries,
        key = { index, entry -> "d$index:${entry.name}" },
        leading = offset,
        total = count,
    ) { _, entry ->
        Box(dimModifier) { FolderDirRow(entry = entry, onClick = { onEnter(entry.name) }) }
    }
    if (entries.isEmpty()) {
        item(key = "empty") {
            CardListSegment(index = offset, count = count) {
                Box(dimModifier) { EmptyRow(Strings.dirPickerEmpty()) }
            }
        }
    }
    if (state.snapshot.truncated) {
        item(key = "truncated") {
            FooterHint(summary = Strings.dirPickerTruncated(), modifier = dimModifier)
        }
    }
}

@Composable
private fun ParentDirRow(parent: String, onClick: () -> Unit) {
    ArrowPreference(
        title = Strings.setupLinuxFilesParent(),
        summary = parent,
        startAction = { SettingsIcon(ZetaIcons.FolderUp) },
        onClick = onClick,
    )
}

@Composable
private fun FolderDirRow(entry: RemoteDirEntry, onClick: () -> Unit) {
    ArrowPreference(
        title = entry.name,
        summary = entry.target.takeIf { it.isNotEmpty() }?.let { "→ $it" },
        startAction = { SettingsIcon(MiuixSymbolIcons.Folder) },
        onClick = onClick,
    )
}

@Composable
private fun UnreachableGroup(reason: String, onRetry: () -> Unit) {
    PreferenceGroup {
        item { ErrorRow(reason, summary = Strings.dirPickerUnreachableHint(), onRetry = onRetry) }
    }
}

@Composable
private fun BottomConfirmBar(enabled: Boolean, onClick: () -> Unit) {
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 10.dp)
                .glassFloatSurface()
                .padding(8.dp),
    ) {
        OnGlassPanel {
            ButtonBar(
                ButtonBarAction(
                    Strings.dirPickerUseThisDir(),
                    enabled = enabled,
                    role = ButtonRole.Primary,
                    onClick = onClick,
                ),
            )
        }
    }
}

private const val DIM_LIST_ALPHA = 0.4f
