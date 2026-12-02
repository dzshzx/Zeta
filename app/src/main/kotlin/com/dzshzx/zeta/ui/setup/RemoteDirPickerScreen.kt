package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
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
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.RemoteDirConfirmOutcome
import com.dzshzx.zeta.core.RemoteDirPickerMode
import com.dzshzx.zeta.core.RemoteDirPickerState
import com.dzshzx.zeta.core.RemoteDirRequest
import com.dzshzx.zeta.core.RemoteDirStatus
import com.dzshzx.zeta.core.hub.RemoteDirEntry
import com.dzshzx.zeta.core.hub.RemoteDirShortcut
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.fill4
import com.dzshzx.zeta.ui.components.miuix.CardListSegment
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.rememberRetained
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.ButtonDefaults
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.basic.TextButton
import top.yukonga.miuix.kmp.basic.VerticalScrollBar
import top.yukonga.miuix.kmp.basic.rememberScrollBarAdapter
import top.yukonga.miuix.kmp.icon.MiuixIcons
import top.yukonga.miuix.kmp.icon.extended.Folder
import top.yukonga.miuix.kmp.icon.extended.Refresh
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 远程主机目录选择器全屏滑入页（样式照 `LinuxFilesScreen`）：
 * - 顶部玻璃大标题 + 副标题；右上角菜单含「显示隐藏文件夹」（默认关不保存）与「刷新」；
 * - 可编辑路径栏（编辑/聚焦时高亮边框并显示「前往」）+ 快捷入口横排（默认/家/根 + 最近最多 6 个带时钟图标）；
 * - 仅列文件夹（指向目录的符号链接副标题 `→ 目标`），`/` 时不显示「上级目录」；
 * - 底部固定蓝色「使用此目录」按钮；覆盖正常、输入中、进不去、连不上、超 2000 项五种状态。
 */
@Composable
internal fun RemoteDirPickerScreen(
    hub: ConversationHub,
    backend: String,
    mode: RemoteDirPickerMode,
    initialPath: String,
    onSelected: (String) -> Unit,
    onBack: () -> Unit,
    openKey: Int = 0,
    active: Boolean = true,
) {
    val scope = rememberCoroutineScope()
    val focusManager = LocalFocusManager.current
    val deviceName = hub.backendName(backend)
    val state = rememberPickerState(hub, backend, mode, initialPath, openKey)
    val listState = rememberLazyListState()
    var askSave by remember(state) { mutableStateOf<RemoteDirConfirmOutcome.AskSaveAnyway?>(null) }

    val load: (RemoteDirRequest?) -> Unit = { request ->
        if (request != null) {
            focusManager.clearFocus()
            launchDirLoad(scope, hub, backend, state, listState, request)
        }
    }
    val confirm: () -> Unit = {
        val request = state.beginCheck()
        if (request != null) {
            focusManager.clearFocus()
            launchDirConfirm(
                scope = scope,
                hub = hub,
                backend = backend,
                state = state,
                request = request,
                onSelected = onSelected,
                onAskSave = { askSave = it },
            )
        }
    }
    val close: () -> Unit = {
        state.cancel()
        onBack()
    }

    LaunchedEffect(active) {
        if (!active) {
            state.cancel()
            askSave = null
        }
    }
    DisposableEffect(state) { onDispose { state.cancel() } }

    LaunchedEffect(state) {
        launch {
            val got = withContext(Dispatchers.IO) { hub.remoteDirShortcuts(backend) }
            got.onSuccess(state::applyShortcuts)
        }
        load(state.beginLoad(state.path))
    }

    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    MiuixPageScaffold(
        title = pickerTitle(mode),
        onBack = close,
        isContentScrolled = scrolled,
        actions = {
            PickerMenu(
                showHidden = state.showHidden,
                checking = state.checking,
                onToggleHidden = state::toggleShowHidden,
                onRefresh = { load(state.reload()) },
            )
        },
    ) { pageScope ->
        SyncPickerTopBar(pageScope, listState)
        Box(Modifier.fillMaxSize()) {
            PickerScaffoldBody(
                pageScope = pageScope,
                listState = listState,
                subtitle = pickerSubtitle(mode, deviceName),
                state = state,
                onLoad = load,
                onConfirm = confirm,
            )
            UncheckedCwdDialog(
                hub = hub,
                backend = backend,
                deviceName = deviceName,
                askSave = askSave,
                onDismiss = { askSave = null },
                onSaved = { path ->
                    askSave = null
                    onSelected(path)
                },
            )
        }
    }
}

@Composable
private fun rememberPickerState(
    hub: ConversationHub,
    backend: String,
    mode: RemoteDirPickerMode,
    initialPath: String,
    openKey: Int,
): RemoteDirPickerState {
    val defaultCwd = hub.defaultCwd(backend)
    val home = hub.home(backend) ?: "/"
    return remember(backend, mode, openKey) {
        RemoteDirPickerState(
            mode = mode,
            initialCurrent = initialPath,
            defaultCwd = defaultCwd,
            initialHome = home,
        )
    }
}

private fun launchDirLoad(
    scope: CoroutineScope,
    hub: ConversationHub,
    backend: String,
    state: RemoteDirPickerState,
    listState: LazyListState,
    request: RemoteDirRequest,
) {
    scope.launch {
        listState.scrollToItem(0)
        val result = withContext(Dispatchers.IO) { hub.listRemoteDirs(backend, request.path) }
        state.applyList(request.seq, result)
    }
}

private fun launchDirConfirm(
    scope: CoroutineScope,
    hub: ConversationHub,
    backend: String,
    state: RemoteDirPickerState,
    request: RemoteDirRequest,
    onSelected: (String) -> Unit,
    onAskSave: (RemoteDirConfirmOutcome.AskSaveAnyway) -> Unit,
) {
    scope.launch {
        val result =
            withContext(Dispatchers.IO) {
                if (state.mode == RemoteDirPickerMode.DefaultCwd) {
                    hub.checkRemoteCwd(backend, request.path)
                } else {
                    hub.checkRemoteDir(backend, request.path)
                }
            }
        when (val outcome = state.applyCheck(request.seq, request.path, result)) {
            is RemoteDirConfirmOutcome.Accepted -> {
                if (state.mode == RemoteDirPickerMode.DefaultCwd) {
                    hub.applyDefaultCwdLocally(backend, outcome.path)
                }
                onSelected(outcome.path)
            }
            is RemoteDirConfirmOutcome.AskSaveAnyway -> onAskSave(outcome)
            RemoteDirConfirmOutcome.Blocked,
            null -> Unit
        }
    }
}

@Composable
private fun SyncPickerTopBar(pageScope: MiuixPageContentScope, listState: LazyListState) {
    LaunchedEffect(pageScope.scrollBehavior, listState) {
        val bar = pageScope.scrollBehavior.state
        var first = true
        snapshotFlow { listState.canScrollBackward to bar.heightOffsetLimit }
            .collect { (away, limit) ->
                if (away) bar.heightOffset = limit else if (first) bar.heightOffset = 0f
                first = false
            }
    }
}

@Composable
private fun PickerScaffoldBody(
    pageScope: MiuixPageContentScope,
    listState: LazyListState,
    subtitle: String,
    state: RemoteDirPickerState,
    onLoad: (RemoteDirRequest?) -> Unit,
    onConfirm: () -> Unit,
) {
    val dir = LocalLayoutDirection.current
    val listPadding =
        PaddingValues(
            start = pageScope.contentPadding.calculateLeftPadding(dir),
            top = pageScope.contentPadding.calculateTopPadding(),
            end = pageScope.contentPadding.calculateRightPadding(dir),
            bottom = 12.dp,
        )
    Column(Modifier.fillMaxSize()) {
        Box(Modifier.weight(1f).fillMaxWidth()) {
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize().miuixPageScroll(pageScope),
                contentPadding = listPadding,
            ) {
                item(key = "subtitle") { PickerSubtitle(subtitle) }
                item(key = "path_bar") {
                    PathInputBar(
                        value = state.input,
                        dirty = state.dirty,
                        enabled = !state.checking,
                        onValueChange = state::updateInput,
                        onSubmit = { onLoad(state.submitInput()) },
                    )
                }
                if (state.shortcuts.isNotEmpty()) {
                    item(key = "shortcuts") {
                        ShortcutChipsRow(
                            shortcuts = state.shortcuts,
                            enabled = !state.checking,
                            onSelect = { onLoad(state.beginLoad(it)) },
                        )
                    }
                }
                pickerBodyItems(
                    state = state,
                    onGoUp = { onLoad(state.goUp()) },
                    onEnter = { name -> onLoad(state.enter(name)) },
                    onRetry = { onLoad(state.reload()) },
                )
            }
            VerticalScrollBar(
                adapter = rememberScrollBarAdapter(listState),
                modifier = Modifier.align(Alignment.CenterEnd).fillMaxHeight(),
                trackPadding = listPadding,
            )
        }
        BottomConfirmBar(
            enabled = state.canConfirm,
            bottomInset = pageScope.contentPadding.calculateBottomPadding(),
            onClick = onConfirm,
        )
    }
}

@Composable
private fun UncheckedCwdDialog(
    hub: ConversationHub,
    backend: String,
    deviceName: String,
    askSave: RemoteDirConfirmOutcome.AskSaveAnyway?,
    onDismiss: () -> Unit,
    onSaved: (String) -> Unit,
) {
    val last = rememberRetained(askSave)
    ConfirmDialog(
        show = askSave != null,
        title = Strings.dirPickerUncheckedTitle(),
        summary = last?.let { uncheckedDialogSummary(deviceName, it) },
        confirmText = Strings.setupClaudeSaveAnyway(),
        onConfirm = {
            askSave?.let { pending ->
                hub.setDefaultCwd(backend, pending.path)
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

private fun uncheckedDialogSummary(
    deviceName: String,
    pending: RemoteDirConfirmOutcome.AskSaveAnyway,
): String =
    if (pending.off) Strings.dirPickerOffMessage(deviceName, pending.path)
    else Strings.dirPickerUncheckedMessage(deviceName, pending.path, pending.reason)

@Composable
private fun PickerMenu(
    showHidden: Boolean,
    checking: Boolean,
    onToggleHidden: () -> Unit,
    onRefresh: () -> Unit,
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
                        MenuItem(
                            text = Strings.setupLinuxFilesRefresh(),
                            icon = MiuixIcons.Refresh,
                            onClick = { if (!checking) onRefresh() },
                        ),
                    ),
            ),
        ),
    )
}

@Composable
private fun PickerSubtitle(text: String) {
    Text(
        text = text,
        style = MiuixTheme.textStyles.body2,
        color = MiuixTheme.colorScheme.onBackgroundVariant,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 24.dp).padding(bottom = 12.dp),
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
    val colors = MiuixTheme.colorScheme
    var focused by remember { mutableStateOf(false) }
    val active = focused || dirty
    val shape = RoundedCornerShape(CardDefaults.CornerRadius)
    val borderMod = if (active) Modifier.border(1.5.dp, colors.primary, shape) else Modifier

    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = 12.dp)
                .clip(shape)
                .background(colors.surfaceContainer, shape)
                .then(borderMod)
                .padding(horizontal = 14.dp, vertical = 12.dp),
    ) {
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            if (value.isEmpty()) {
                Text(
                    text = Strings.dirPickerPathHint(),
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                enabled = enabled,
                singleLine = true,
                textStyle = MiuixTheme.textStyles.body2.copy(color = colors.onSurface),
                cursorBrush = SolidColor(colors.primary),
                keyboardOptions =
                    KeyboardOptions(imeAction = ImeAction.Go, autoCorrectEnabled = false),
                keyboardActions = KeyboardActions(onGo = { if (enabled) onSubmit() }),
                modifier = Modifier.fillMaxWidth().onFocusChanged { focused = it.isFocused },
            )
        }
        if (active) {
            Spacer(Modifier.width(8.dp))
            Text(
                text = Strings.dirPickerGo(),
                style = MiuixTheme.textStyles.button,
                color = colors.primary,
                maxLines = 1,
                modifier =
                    Modifier.clip(RoundedCornerShape(8.dp))
                        .clickable(enabled = enabled, onClick = onSubmit)
                        .padding(horizontal = 6.dp, vertical = 2.dp),
            )
        }
    }
}

@Composable
private fun ShortcutChipsRow(
    shortcuts: List<RemoteDirShortcut>,
    enabled: Boolean,
    onSelect: (String) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        modifier =
            Modifier.fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 12.dp, vertical = 10.dp),
    ) {
        shortcuts.forEach { item ->
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier =
                    Modifier.clip(CircleShape)
                        .background(colors.fill4, CircleShape)
                        .clickable(enabled = enabled) { onSelect(item.path) }
                        .padding(horizontal = 12.dp, vertical = 6.dp),
            ) {
                if (item.kind == RemoteDirShortcutKind.Recent) {
                    Icon(
                        imageVector = ZetaIcons.Clock,
                        contentDescription = null,
                        modifier = Modifier.size(13.dp),
                        tint = colors.onBackgroundVariant,
                    )
                    Spacer(Modifier.width(4.dp))
                }
                Text(
                    text = shortcutLabel(item),
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onBackground,
                    maxLines = 1,
                )
            }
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
    state: RemoteDirPickerState,
    onGoUp: () -> Unit,
    onEnter: (String) -> Unit,
    onRetry: () -> Unit,
) {
    when {
        state.loading -> item(key = "loading") { Loading(verticalPadding = 36.dp) }
        state.status == RemoteDirStatus.Unreachable ->
            item(key = "unreachable") { UnreachableBody(state.unreachable, onRetry) }
        state.problem.isNotEmpty() -> problemItems(state.parent, state.problem, onGoUp)
        else -> folderListItems(state, onGoUp, onEnter)
    }
}

private fun LazyListScope.problemItems(parent: String?, problem: String, onGoUp: () -> Unit) {
    if (parent != null) {
        item(key = "..") {
            CardListSegment(index = 0, count = 1) {
                ParentDirRow(parent = parent, onClick = onGoUp)
            }
        }
    }
    item(key = "problem") {
        Text(
            text = problem,
            style = MiuixTheme.textStyles.body2,
            color = MiuixTheme.colorScheme.error,
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 14.dp),
        )
    }
}

private fun LazyListScope.folderListItems(
    state: RemoteDirPickerState,
    onGoUp: () -> Unit,
    onEnter: (String) -> Unit,
) {
    val parent = state.parent
    val entries = state.visibleEntries
    val offset = if (parent != null) 1 else 0
    val count = offset + entries.size
    val dimAlpha = if (state.dimList) DIM_LIST_ALPHA else 1f
    val dimModifier = Modifier.graphicsLayer { alpha = dimAlpha }

    if (parent != null) {
        item(key = "..") {
            CardListSegment(index = 0, count = count, modifier = dimModifier) {
                ParentDirRow(parent = parent, onClick = onGoUp)
            }
        }
    }
    itemsIndexed(entries, key = { index, entry -> "d$index:${entry.name}" }) { index, entry ->
        CardListSegment(index = offset + index, count = count, modifier = dimModifier) {
            FolderDirRow(entry = entry, onClick = { onEnter(entry.name) })
        }
    }
    if (entries.isEmpty()) {
        item(key = "empty") {
            FooterHint(
                summary = Strings.dirPickerEmpty(),
                modifier = dimModifier.padding(top = 6.dp),
            )
        }
    }
    if (state.truncated) {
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
        startAction = { RowIcon(ZetaIcons.FolderUp, MiuixTheme.colorScheme.primary) },
        onClick = onClick,
    )
}

@Composable
private fun FolderDirRow(entry: RemoteDirEntry, onClick: () -> Unit) {
    ArrowPreference(
        title = entry.name,
        summary = entry.target.takeIf { it.isNotEmpty() }?.let { "→ $it" },
        startAction = { RowIcon(MiuixIcons.Folder, MiuixTheme.colorScheme.primary) },
        onClick = onClick,
    )
}

@Composable
private fun UnreachableBody(reason: String, onRetry: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 28.dp).padding(top = 72.dp),
    ) {
        Text(
            text = reason,
            style = MiuixTheme.textStyles.body2,
            color = colors.onBackgroundVariant,
            textAlign = TextAlign.Center,
        )
        Spacer(Modifier.height(14.dp))
        Text(
            text = Strings.commonRetry(),
            style = MiuixTheme.textStyles.button,
            color = colors.primary,
            modifier =
                Modifier.clip(RoundedCornerShape(8.dp))
                    .clickable(onClick = onRetry)
                    .padding(horizontal = 16.dp, vertical = 8.dp),
        )
        Spacer(Modifier.height(14.dp))
        Text(
            text = Strings.dirPickerUnreachableHint(),
            style = MiuixTheme.textStyles.footnote1,
            color = colors.onSurfaceVariantSummary,
            textAlign = TextAlign.Center,
        )
    }
}

@Composable
private fun BottomConfirmBar(enabled: Boolean, bottomInset: Dp, onClick: () -> Unit) {
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = 12.dp)
                .padding(top = 8.dp, bottom = bottomInset + 12.dp),
    ) {
        TextButton(
            text = Strings.dirPickerUseThisDir(),
            onClick = onClick,
            enabled = enabled,
            colors = ButtonDefaults.textButtonColorsPrimary(),
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

private const val DIM_LIST_ALPHA = 0.4f
