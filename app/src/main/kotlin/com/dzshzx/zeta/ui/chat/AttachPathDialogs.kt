package com.dzshzx.zeta.ui.chat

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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import com.dzshzx.zeta.core.AttachPathCore
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.PathProblemKind
import com.dzshzx.zeta.core.PathResolution
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.TextField
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Stable
class PathAttach {
    var path by mutableStateOf(false)
        private set

    var opens by mutableIntStateOf(0)
        private set

    fun openPath() {
        opens++
        path = true
    }

    fun dismiss() {
        path = false
    }
}

/** 引用远程主机上的文件或文件夹路径。选好后交给 [onAttach] 一条附件说明（见 [AttachedPaths]），随消息发出时模型直接读到它。 */
@Composable
fun AttachPathDialogs(state: PathAttach, conversation: Conversation, onAttach: (String) -> Unit) {
    PathAttachDialog(state.path, state.opens, conversation, onAttach, state::dismiss)
}

private sealed interface UiResolution {
    data object Checking : UiResolution

    data class Ready(val linuxPath: String, val folder: Boolean) : UiResolution

    data class Problem(val message: String) : UiResolution
}

private fun PathResolution.toUi(): UiResolution =
    when (this) {
        is PathResolution.Ready -> UiResolution.Ready(linuxPath, folder)
        is PathResolution.Problem -> UiResolution.Problem(problemMessage(kind, path, detail))
    }

private fun problemMessage(kind: PathProblemKind, path: String?, detail: String?): String =
    when (kind) {
        PathProblemKind.DeviceUnavailable -> detail ?: Strings.composerDeviceUnavailable()
        PathProblemKind.Missing -> Strings.composerPathMissing(path.orEmpty())
        PathProblemKind.Denied -> Strings.composerPathDenied(path.orEmpty())
        PathProblemKind.Unknown -> Strings.composerPathUnknown()
        PathProblemKind.BadChars -> Strings.composerPathBadChars()
        PathProblemKind.NotAbsolute -> Strings.composerPathNotAbsolute()
    }

@Composable
private fun PathAttachDialog(
    visible: Boolean,
    opens: Int,
    conversation: Conversation,
    onAttach: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    var input by remember(opens) { mutableStateOf("") }
    var resolution by remember(opens) { mutableStateOf<UiResolution?>(null) }
    val home = deviceSettings.home(conversation.backend)
    LaunchedEffect(visible, input) {
        if (!visible) return@LaunchedEffect
        resolution = null
        if (input.isBlank()) return@LaunchedEffect
        delay(350)
        resolution = UiResolution.Checking
        resolution =
            withContext(Dispatchers.IO) {
                AttachPathCore.resolvePath(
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
    ConfirmDialog(
        show = visible,
        title = Strings.composerAttachPathOnTitle(deviceSettings.backendName(conversation.backend)),
        summary = Strings.composerAttachPathRemoteSummary(),
        confirmText = Strings.composerAttachRef(),
        confirmEnabled = current is UiResolution.Ready,
        onConfirm = {
            if (current is UiResolution.Ready) {
                onAttach(AttachedPaths.reference(current.linuxPath, current.folder))
                onDismiss()
            }
        },
        onDismissRequest = onDismiss,
    ) {
        PathDialogContent(current, input, { input = it }, conversation.cwd)
    }
}

@Composable
private fun PathDialogContent(
    current: UiResolution?,
    input: String,
    onInput: (String) -> Unit,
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
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.padding(start = ZetaSpacing.Sm),
                        )
                    }
                },
        )
        (current as? UiResolution.Problem)?.message?.let {
            SmallNote(it, Modifier.padding(vertical = ZetaSpacing.Sm), error = true)
        }
    }
}

private fun pathKindLabel(current: UiResolution?): String? =
    when (current) {
        is UiResolution.Ready ->
            if (current.folder) Strings.composerKindFolder() else Strings.composerKindFile()
        UiResolution.Checking -> Strings.composerKindChecking()
        else -> null
    }
