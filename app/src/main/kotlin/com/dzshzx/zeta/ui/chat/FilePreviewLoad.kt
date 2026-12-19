package com.dzshzx.zeta.ui.chat

import android.content.Context
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.withContext

/** 预览页内容的载入状态。 */
internal sealed interface PreviewState<out T : Any> {
    data object Loading : PreviewState<Nothing>

    /** [file] 是已经取到、只是应用内打不开的文件，可以交给其他应用。 */
    data class Failed(val reason: String, val file: File? = null) : PreviewState<Nothing>

    /** 按文字读的文件内容不是文字。 */
    data class NotText(val size: Long) : PreviewState<Nothing>

    data class Ready<out T : Any>(val value: T) : PreviewState<T>
}

/** 一次载入的当前状态与重试入口，由 [rememberPreviewLoad] 给出。 */
internal class PreviewLoad<out T : Any>(val state: PreviewState<T>, val retry: () -> Unit) {
    val ready: T?
        get() = (state as? PreviewState.Ready)?.value
}

/** 取不到内容时的失败状态；[err] 为 null 表示没有连接。 */
internal fun previewLoadFailed(err: Throwable? = null): PreviewState.Failed =
    PreviewState.Failed(
        Strings.filePreviewLoadFailed(err?.let(::errorReason) ?: Strings.sshNoResponse()),
    )

/**
 * 在后台线程上用 [load] 载入 [keys] 对应的内容，[keys] 变了或重试时重新载入。每次载入各有一份状态，被取代的那次即使晚到也写不进新状态。
 *
 * 内容占着文件等资源时传 [release]：换内容、重试或离开页面后调用一次，载入完成前就被取代的同样会释放。
 */
@Composable
internal fun <T : Any> rememberPreviewLoad(
    vararg keys: Any?,
    release: (suspend (T) -> Unit)? = null,
    load: () -> PreviewState<T>,
): PreviewLoad<T> {
    var attempt by remember { mutableIntStateOf(0) }
    val state = remember(*keys, attempt) { mutableStateOf<PreviewState<T>>(PreviewState.Loading) }
    LaunchedEffect(state) {
        var opened: T? = null
        try {
            // 取消时 withContext 等 load 跑完才抛出、结果随之丢弃，要释放的内容须在里面记下
            state.value =
                withContext(Dispatchers.IO) {
                    runCatching(load).getOrElse(::previewLoadFailed).also {
                        opened = (it as? PreviewState.Ready)?.value
                    }
                }
            if (release != null && opened != null) awaitCancellation()
        } finally {
            val value = opened
            if (release != null && value != null)
                withContext(NonCancellable + Dispatchers.IO) { release(value) }
        }
    }
    return PreviewLoad(state.value) { attempt += 1 }
}

/** 取预览用的文件（本地已有的直接用，否则下载）再交给 [open]。 */
internal fun <T : Any> openPreviewFile(
    context: Context,
    hub: HubBridge?,
    localFile: File?,
    backend: String,
    path: String,
    mtime: Long,
    size: Long,
    open: (File) -> PreviewState<T>,
): PreviewState<T> =
    PreviewFileCache.localOrDownload(
            context = context,
            files = hub?.files,
            localFile = localFile,
            backend = backend,
            path = path,
            mtime = mtime,
            size = size,
        )
        ?.fold(onSuccess = open, onFailure = ::previewLoadFailed) ?: previewLoadFailed()

/** 预览页正文：载入中、失败与重试、不是文字各画统一的占位，载入好了交给 [content]。[onOpenOther] 处理应用内打不开、但已取到的文件。 */
@Composable
internal fun <T : Any> PreviewLoadBody(
    load: PreviewLoad<T>,
    contentPadding: PaddingValues,
    onOpenOther: ((File) -> Unit)? = null,
    content: @Composable (T) -> Unit,
) {
    when (val state = load.state) {
        PreviewState.Loading -> LoadingPlaceholder(Modifier.padding(contentPadding), fill = true)
        is PreviewState.Failed ->
            FilePreviewFailure(
                message = state.reason,
                modifier = Modifier.padding(contentPadding),
                onRetry = load.retry,
                onOpenOther =
                    state.file
                        ?.takeIf { onOpenOther != null && it.isFile }
                        ?.let { file -> { onOpenOther?.invoke(file) } },
            )
        is PreviewState.NotText ->
            PageMessage(
                message = Strings.filePreviewNotText(),
                modifier = Modifier.padding(contentPadding),
            )
        is PreviewState.Ready -> content(state.value)
    }
}

/** 主机上的文件不是文字时关掉预览页，改问要不要下载；返回 true 时页面不用再画。 */
@Composable
internal fun PreviewLoad<*>.handedOverAsDownload(
    path: String,
    name: String,
    mime: String,
    onBack: () -> Unit,
): Boolean {
    val preview = LocalFilePreviewHost.current ?: return false
    val notText = state as? PreviewState.NotText ?: return false
    LaunchedEffect(notText) {
        onBack()
        preview.promptDownload(
            path = path,
            name = name,
            size = notText.size,
            mime = mime,
            tooLargeForPreview = false,
        )
    }
    return true
}

/** 文件已缓存但应用内无法预览时，优先提供交给其他应用打开的入口。 */
@Composable
internal fun FilePreviewFailure(
    message: String,
    modifier: Modifier,
    onRetry: () -> Unit,
    onOpenOther: (() -> Unit)? = null,
) {
    PageMessage(message = message, modifier = modifier) {
        ButtonBar(
            ButtonBarAction(
                Strings.commonRetry(),
                role = if (onOpenOther == null) ButtonRole.Primary else ButtonRole.Normal,
                onClick = onRetry,
            ),
            onOpenOther?.let {
                ButtonBarAction(
                    Strings.fileOpenWithOtherApp(),
                    role = ButtonRole.Primary,
                    onClick = it,
                )
            },
        )
    }
}
