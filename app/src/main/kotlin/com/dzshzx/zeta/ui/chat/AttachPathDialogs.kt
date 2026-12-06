package com.dzshzx.zeta.ui.chat

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AttachPathCore
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.HelperResult
import com.dzshzx.zeta.core.PathProblemKind
import com.dzshzx.zeta.core.PathResolution
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ShareCheckResult
import com.dzshzx.zeta.core.SharedFolders
import com.dzshzx.zeta.core.fromTreeUri
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.treeUri
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.FolderBrowserContent
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.TextField
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 附件菜单里“文件夹”“输入路径”两项各自的对话框开没开。每次打开都从头来（[opens] 加一）。 */
@Stable
class PathAttach {
    var folder by mutableStateOf(false)
        private set

    var path by mutableStateOf(false)
        private set

    var opens by mutableIntStateOf(0)
        private set

    fun openFolder() {
        opens++
        folder = true
    }

    fun openPath() {
        opens++
        path = true
    }

    fun dismiss() {
        folder = false
        path = false
    }
}

/**
 * 引用 Linux 里的文件夹或路径。选好后交给 [onAttach] 一条附件说明（见 [AttachedPaths]），随消息发出时 Claude Code 直接读到它。
 * 路径可见性检查、共享目录映射与 `media_rw` 自愈在 [AttachPathCore]，这里只负责对话框交互与文案映射。
 */
@Composable
fun AttachPathDialogs(state: PathAttach, conversation: Conversation, onAttach: (String) -> Unit) {
    FolderAttachDialog(state.folder, state.opens, conversation, onAttach, state::dismiss)
    PathAttachDialog(state.path, state.opens, conversation, onAttach, state::dismiss)
}

/** 进程能不能停下来重启：这一轮没在跑、没有等确认、没有后台任务。重启后下次发送用 --resume 接上，对话内容不变。 */
private fun Conversation.canRestart(): Boolean = !active

private sealed interface UiResolution {
    data object Checking : UiResolution

    data class Ready(val linuxPath: String, val folder: Boolean) : UiResolution

    data class NeedsRestart(val linuxPath: String, val folder: Boolean) : UiResolution

    data class NeedsShare(val name: String, val problem: String?) : UiResolution

    data class Problem(val message: String) : UiResolution
}

private fun PathResolution.toUi(): UiResolution =
    when (this) {
        is PathResolution.Ready -> UiResolution.Ready(linuxPath, folder)
        is PathResolution.NeedsRestart -> UiResolution.NeedsRestart(linuxPath, folder)
        is PathResolution.NeedsShare -> UiResolution.NeedsShare(name, problem)
        is PathResolution.Problem -> UiResolution.Problem(problemMessage(kind, path, detail))
    }

private fun problemMessage(kind: PathProblemKind, path: String?, detail: String?): String =
    when (kind) {
        PathProblemKind.DeviceUnavailable -> detail ?: Strings.composerDeviceUnavailable()
        PathProblemKind.NoLinuxEnv -> Strings.composerNoLinuxEnv()
        PathProblemKind.IsFolder -> Strings.composerIsFolder()
        PathProblemKind.IsFileNotFolder -> Strings.composerIsFileNotFolder()
        PathProblemKind.Missing -> Strings.composerPathMissing(path.orEmpty())
        PathProblemKind.Denied -> Strings.composerPathDenied(path.orEmpty())
        PathProblemKind.Unknown -> Strings.composerPathUnknown()
        PathProblemKind.BadChars -> Strings.composerPathBadChars()
        PathProblemKind.NotAbsolute -> Strings.composerPathNotAbsolute()
        PathProblemKind.PhoneNotShared -> Strings.composerPathOnPhoneNotShared()
    }

private fun ShareCheckResult.toErrorMessage(): String? =
    when (this) {
        ShareCheckResult.Ok -> null
        ShareCheckResult.NoLinuxEnv -> Strings.composerNoLinuxEnv()
        is ShareCheckResult.ValidationProblem -> message
        ShareCheckResult.Denied -> Strings.composerSharedButDenied()
        ShareCheckResult.Unknown -> Strings.composerSharedButUnknown()
        ShareCheckResult.NotMounted -> Strings.composerSharedButNotMounted()
    }

/** 选手机上的一个文件夹：照“共享文件夹”那样用 root 一层层点进去，也可以输入路径或用系统选择器。 */
@Stable
private class AndroidFolderBrowser(start: String) {
    var path by mutableStateOf(start)
    var input by mutableStateOf(start)
    var entries by mutableStateOf<List<String>?>(null)
    var browseError by mutableStateOf<String?>(null)
    var resolution by mutableStateOf<UiResolution>(UiResolution.Checking)
    var working by mutableStateOf(false)
    var error by mutableStateOf<String?>(null)

    fun navigate(target: String) {
        val normalized =
            SharedFolders.normalize(target)
                ?: run {
                    error = Strings.composerFolderPathInvalid()
                    return
                }
        path = normalized
        input = normalized
        browseError = null
        error = null
    }
}

@Composable
private fun FolderAttachDialog(
    visible: Boolean,
    opens: Int,
    conversation: Conversation,
    onAttach: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val platform = LocalPlatform.current
    val scope = rememberCoroutineScope()
    val browser = remember(opens) { AndroidFolderBrowser("/sdcard") }
    val pickTree = rememberFolderTreePicker { path ->
        if (path == null) browser.error = Strings.composerPickerInternalOnly()
        else browser.navigate(path)
    }
    val resolution = browser.resolution
    val idle = conversation.canRestart()
    PageBottomSheet(
        show = visible,
        onDismissRequest = onDismiss,
        title = Strings.composerAttachFolderTitle(),
        bottomBar = {
            ButtonBar(
                ButtonBarAction(Strings.commonCancel(), onClick = onDismiss),
                ButtonBarAction(
                    if (browser.browseError != null) Strings.composerAttachRef()
                    else folderConfirmText(resolution),
                    enabled =
                        !browser.working &&
                            browser.browseError == null &&
                            folderConfirmAllowed(resolution, idle, conversation.isProcessAlive),
                    role = ButtonRole.Primary,
                    onClick = {
                        val typed = SharedFolders.normalize(browser.input)
                        if (typed != null && typed != browser.path) {
                            browser.navigate(typed)
                        } else {
                            confirmFolder(
                                resolution = resolution,
                                browser = browser,
                                settings = settings,
                                deviceSettings = deviceSettings,
                                bridge = bridge,
                                platform = platform,
                                conversation = conversation,
                                scope = scope,
                                onAttach = onAttach,
                                onDismiss = onDismiss,
                            )
                        }
                    },
                ),
            )
        },
    ) {
        FolderDialogContent(
            browser = browser,
            resolution = resolution,
            idle = idle,
            settings = settings,
            deviceSettings = deviceSettings,
            bridge = bridge,
            conversation = conversation,
        ) {
            pickTree(browser.path)
        }
    }
}

/** 引用文件夹对话框的确认键文字：要先共享或重启时说清楚。 */
private fun folderConfirmText(resolution: UiResolution): String =
    when (resolution) {
        is UiResolution.NeedsShare -> Strings.composerShareAndAttach()
        is UiResolution.NeedsRestart -> Strings.composerRestartAndAttach()
        else -> Strings.composerAttachRef()
    }

/** 按查到的结果能不能引用：要重启的得等这一轮结束；要共享的不能有问题，且（已在跑的进程要重启）得空闲。 */
private fun folderConfirmAllowed(
    resolution: UiResolution,
    idle: Boolean,
    running: Boolean,
): Boolean =
    when (resolution) {
        is UiResolution.Ready -> true
        is UiResolution.NeedsRestart -> idle
        is UiResolution.NeedsShare -> resolution.problem == null && (!running || idle)
        else -> false
    }

/** 按下引用文件夹的确认键：看得到的直接引用，要重启的先停进程、换核心，要共享的先加共享文件夹。 */
private fun confirmFolder(
    resolution: UiResolution,
    browser: AndroidFolderBrowser,
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    bridge: HubBridge?,
    platform: PlatformCoordinator,
    conversation: Conversation,
    scope: CoroutineScope,
    onAttach: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    when (resolution) {
        is UiResolution.Ready -> {
            onAttach(AttachedPaths.reference(resolution.linuxPath, folder = true))
            onDismiss()
        }
        is UiResolution.NeedsRestart -> {
            browser.working = true
            scope.launch {
                browser.error =
                    restartAndAttach(platform, conversation, resolution, onAttach, onDismiss)
                browser.working = false
            }
        }
        is UiResolution.NeedsShare -> {
            browser.working = true
            scope.launch {
                shareAndAttach(
                    name = resolution.name,
                    browser = browser,
                    settings = settings,
                    deviceSettings = deviceSettings,
                    bridge = bridge,
                    platform = platform,
                    conversation = conversation,
                    onAttach = onAttach,
                    onDismiss = onDismiss,
                )
            }
        }
        else -> Unit
    }
}

/** 把选的目录加为共享文件夹 [name] 再引用；加不成时留在对话框里说明原因，并重查一遍。 */
private suspend fun shareAndAttach(
    name: String,
    browser: AndroidFolderBrowser,
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    bridge: HubBridge?,
    platform: PlatformCoordinator,
    conversation: Conversation,
    onAttach: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val failure =
        withContext(Dispatchers.IO) {
            AttachPathCore.shareAndCheck(settings, browser.path, name).toErrorMessage()
        } ?: renewCore(platform, conversation, end = conversation.isProcessAlive)
    browser.working = false
    if (failure != null) {
        browser.error = failure
        browser.resolution =
            withContext(Dispatchers.IO) {
                AttachPathCore.resolveFolder(
                        settings,
                        deviceSettings,
                        bridge,
                        conversation,
                        browser.path,
                    )
                    .toUi()
            }
        return
    }
    AttachedPaths.linuxPathFor(browser.path, settings.sharedFolders, settings.env?.rootfs)?.let {
        onAttach(AttachedPaths.reference(it, folder = true))
    }
    onDismiss()
}

/** 引用文件夹对话框的内容：路径输入框、系统选择器链接、子文件夹列表和 Linux 里看不看得到的说明。 */
@Composable
private fun FolderDialogContent(
    browser: AndroidFolderBrowser,
    resolution: UiResolution,
    idle: Boolean,
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    bridge: HubBridge?,
    conversation: Conversation,
    onPickTree: () -> Unit,
) {
    LaunchedEffect(browser, browser.path) {
        browser.entries = null
        browser.resolution = UiResolution.Checking
        val path = browser.path
        val resolving =
            async(Dispatchers.IO) {
                AttachPathCore.resolveFolder(settings, deviceSettings, bridge, conversation, path)
                    .toUi()
            }
        val found = withContext(Dispatchers.IO) { SharedFolders.subfolders(path) }
        browser.entries = found.orEmpty()
        browser.browseError = if (found == null) Strings.composerBrowseFailed() else null
        browser.resolution = resolving.await()
    }
    FolderBrowserContent(
        path = browser.path,
        input = browser.input,
        onInputChange = {
            browser.input = it
            browser.error = null
        },
        entries = browser.entries,
        browseError = browser.browseError,
        pathLabel = Strings.composerPhoneFolderLabel(),
        onNavigate = browser::navigate,
        onSystemPicker = onPickTree,
    ) {
        if (browser.browseError == null) {
            val status = folderStatus(resolution, idle, conversation.isProcessAlive)
            SmallNote(
                status.first,
                Modifier.padding(top = 8.dp),
                error = status.second,
                mono = resolution is UiResolution.Ready,
            )
        }
        browser.error?.let { SmallNote(it, Modifier.padding(vertical = 8.dp), error = true) }
    }
}

/** 选中的目录在 Linux 里看不看得到的说明，和它算不算问题（标红）。 */
private fun folderStatus(
    resolution: UiResolution,
    idle: Boolean,
    running: Boolean,
): Pair<String, Boolean> =
    when (resolution) {
        UiResolution.Checking -> Strings.composerLinuxChecking() to false
        is UiResolution.Ready -> Strings.composerLinuxPathIs(resolution.linuxPath) to false
        is UiResolution.NeedsRestart ->
            Strings.composerLinuxPathNeedsRestart(resolution.linuxPath, restartHint(idle)) to !idle
        is UiResolution.NeedsShare ->
            (resolution.problem?.let { Strings.composerNotVisibleCantShare(it) }
                ?: needsShareText(
                    "${SharedFolders.LINUX_ROOT}/${resolution.name}",
                    idle,
                    running,
                )) to (resolution.problem != null || (running && !idle))
        is UiResolution.Problem -> resolution.message to true
    }

/** 进程要重启才看得到时，空闲与否的说法。 */
private fun restartHint(idle: Boolean): String =
    if (idle) Strings.composerRestartHintIdle() else Strings.composerRestartHintBusy()

/** 目录要先共享时的说明：共享后在 Linux 里的路径 [path]，对话的 Claude Code 要不要重启、什么时候重启。 */
private fun needsShareText(path: String, idle: Boolean, running: Boolean): String =
    when {
        !running -> Strings.composerNeedsShare(path)
        idle -> Strings.composerNeedsShareRestart(path)
        else -> Strings.composerNeedsShareWait(path)
    }

private suspend fun renewCore(
    platform: PlatformCoordinator,
    conversation: Conversation,
    end: Boolean,
): String? {
    val result = AttachPathCore.renewCore(platform, conversation, end, Strings.composerNotRun())
    val failed = result as? HelperResult.Failed ?: return null
    return Strings.composerRenewFailed(failed.reason)
}

/** 引用要重启才看得到的 [target]：先结束进程、换核心（[renewCore]），成了再引用并关掉对话框；没成返回原因，对话框留着。 */
private suspend fun restartAndAttach(
    platform: PlatformCoordinator,
    conversation: Conversation,
    target: UiResolution.NeedsRestart,
    onAttach: (String) -> Unit,
    onDismiss: () -> Unit,
): String? {
    renewCore(platform, conversation, end = true)?.let {
        return it
    }
    onAttach(AttachedPaths.reference(target.linuxPath, target.folder))
    onDismiss()
    return null
}

/** 直接输入 Linux 里的路径，边输入边查它在不在。手机上的路径能对应到 Linux 里的，换成那边的路径。 */
@Composable
private fun PathAttachDialog(
    visible: Boolean,
    opens: Int,
    conversation: Conversation,
    onAttach: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val platform = LocalPlatform.current
    var input by remember(opens) { mutableStateOf("") }
    var resolution by remember(opens) { mutableStateOf<UiResolution?>(null) }
    var working by remember(opens) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val home = deviceSettings.home(conversation.backend)
    val remote = conversation.backend != Backends.LOCAL
    LaunchedEffect(visible, input) {
        if (!visible) return@LaunchedEffect
        resolution = null
        if (input.isBlank()) return@LaunchedEffect
        delay(350)
        resolution = UiResolution.Checking
        resolution =
            withContext(Dispatchers.IO) {
                AttachPathCore.resolvePath(
                        settings,
                        deviceSettings,
                        bridge,
                        conversation,
                        input,
                        home,
                    )
                    .toUi()
            }
    }
    val current = resolution
    val idle = conversation.canRestart()
    ConfirmDialog(
        show = visible,
        title =
            if (remote)
                Strings.composerAttachPathOnTitle(deviceSettings.backendName(conversation.backend))
            else Strings.composerAttachLinuxPathTitle(),
        summary = pathDialogSummary(remote),
        confirmText =
            if (current is UiResolution.NeedsRestart) Strings.composerRestartAndAttach()
            else Strings.composerAttachRef(),
        confirmEnabled =
            !working &&
                (current is UiResolution.Ready || (current is UiResolution.NeedsRestart && idle)),
        onConfirm = {
            confirmPath(
                current,
                platform,
                conversation,
                scope,
                { working = it },
                onAttach,
                onDismiss,
            ) {
                resolution = UiResolution.Problem(it)
            }
        },
        onDismissRequest = onDismiss,
    ) {
        PathDialogContent(current, input, { input = it }, home, idle, conversation.cwd)
    }
}

/** 引用路径对话框的说明：远程设备上直接写路径，手机本机还要说手机上的目录怎么进 Linux。 */
private fun pathDialogSummary(remote: Boolean): String =
    if (remote) Strings.composerAttachPathRemoteSummary()
    else Strings.composerAttachPathLocalSummary(SharedFolders.LINUX_ROOT)

private fun confirmPath(
    current: UiResolution?,
    platform: PlatformCoordinator,
    conversation: Conversation,
    scope: CoroutineScope,
    setWorking: (Boolean) -> Unit,
    onAttach: (String) -> Unit,
    onDismiss: () -> Unit,
    onFailed: (String) -> Unit,
) {
    when (current) {
        is UiResolution.Ready -> {
            onAttach(AttachedPaths.reference(current.linuxPath, current.folder))
            onDismiss()
        }
        is UiResolution.NeedsRestart -> {
            setWorking(true)
            scope.launch {
                restartAndAttach(platform, conversation, current, onAttach, onDismiss)
                    ?.let(onFailed)
                setWorking(false)
            }
        }
        else -> Unit
    }
}

/** 引用路径对话框的内容：输入框末尾跟着查到的结果，下面一行说明。 */
@Composable
private fun PathDialogContent(
    current: UiResolution?,
    input: String,
    onInput: (String) -> Unit,
    home: String?,
    idle: Boolean,
    cwd: String,
) {
    Column(modifier = Modifier.fillMaxWidth()) {
        val kind = pathKindLabel(current)
        val colors = MiuixTheme.colorScheme
        TextField(
            value = input,
            onValueChange = onInput,
            label = cwd.trimEnd('/') + "/…",
            singleLine = true,
            showClearButton = true,
            keyboardOptions =
                KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Done),
            trailingIcon =
                kind?.let { text ->
                    {
                        Text(
                            text = text,
                            style = MiuixTheme.textStyles.footnote1,
                            color =
                                if (current is UiResolution.Ready) colors.primary
                                else colors.onSurfaceVariantSummary,
                            maxLines = 1,
                            modifier = Modifier.padding(start = 8.dp),
                        )
                    }
                },
        )
        pathNote(current, input, home, idle)?.let {
            SmallNote(it, Modifier.padding(vertical = 8.dp), error = current !is UiResolution.Ready)
        }
    }
}

/** 跟在路径输入框末尾的查询结果：是文件还是文件夹、正在查。用不了时不写，原因只在框下面说一遍。 */
private fun pathKindLabel(current: UiResolution?): String? =
    when (current) {
        is UiResolution.Ready ->
            if (current.folder) Strings.composerKindFolder() else Strings.composerKindFile()
        UiResolution.Checking -> Strings.composerKindChecking()
        else -> null
    }

/** 路径输入框下面的说明：手机路径换成了 Linux 路径、要重启进程或不可用的原因。 */
private fun pathNote(current: UiResolution?, input: String, home: String?, idle: Boolean): String? =
    when (current) {
        is UiResolution.Ready ->
            if (current.linuxPath != AttachedPaths.normalize(input, home))
                Strings.composerPhonePathMapped(current.linuxPath)
            else null
        is UiResolution.NeedsRestart -> Strings.composerStartedBeforeShare(restartHint(idle))
        is UiResolution.Problem -> current.message
        else -> null
    }

/** 引用文件夹对话框里“用系统选择器选”：从路径 [startPath] 打开选择器，选好的文件夹在 Linux 里的路径交给 [onPicked]（不在内部存储里是 null）。 */
@Composable
private fun rememberFolderTreePicker(onPicked: (String?) -> Unit): (startPath: String) -> Unit {
    val launcher =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { uri ->
            if (uri != null) onPicked(SharedFolders.fromTreeUri(uri))
        }
    return { path -> runCatching { launcher.launch(SharedFolders.treeUri(path)) } }
}
