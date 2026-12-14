package com.dzshzx.zeta.ui.markdown

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import com.dzshzx.zeta.core.fileUrlPath
import com.dzshzx.zeta.ui.components.copyText

private const val FILE_SCHEME = "file:"
private const val CONVERSATION_SCHEME = "conversation:"
private const val PATH_LABEL = "path"

/** 点击 Markdown 里的 `conversation://<id>` 链接时的当前页处理回调；未提供时静默忽略，不交给系统打开。 */
val LocalOpenConversationLink = staticCompositionLocalOf<((String) -> Unit)?> { null }

/** 点击 Markdown 里的 `file://` 链接时的当前页预览/打开处理回调（入参为解码后的主机路径）；未提供时保持复制到剪贴板兜底。 */
val LocalOpenFileLink = staticCompositionLocalOf<((String) -> Unit)?> { null }

/**
 * Markdown 内容里的链接点击：`file://` 链接优先交由 [onOpenFile] 处理，未提供时把主机路径放进剪贴板兜底；
 * 其余交给外层原来的处理器打开，没有能处理的应用等打开失败静默忽略。
 */
internal class MarkdownUriHandler(
    private val outer: UriHandler,
    private val context: Context,
    private val onOpenConversation: ((String) -> Unit)? = null,
    private val onOpenFile: ((String) -> Unit)? = null,
) : UriHandler {
    override fun openUri(uri: String) {
        val trimmed = uri.trimStart()
        if (trimmed.startsWith(FILE_SCHEME, ignoreCase = true)) {
            fileUrlPath(uri)?.let { path ->
                if (onOpenFile != null) onOpenFile.invoke(path)
                else copyText(context, PATH_LABEL, path)
            }
            return
        }
        if (trimmed.startsWith(CONVERSATION_SCHEME, ignoreCase = true)) {
            conversationLinkId(uri)?.let { onOpenConversation?.invoke(it) }
            return
        }
        runCatching { outer.openUri(uri) }.let { Unit }
    }
}

@Composable
internal fun ProvideMarkdownLinks(content: @Composable () -> Unit) {
    val outer = LocalUriHandler.current
    val context = LocalContext.current
    val onOpenConversation = LocalOpenConversationLink.current
    val onOpenFile = LocalOpenFileLink.current
    val handler =
        remember(outer, context, onOpenConversation, onOpenFile) {
            MarkdownUriHandler(outer, context, onOpenConversation, onOpenFile)
        }
    CompositionLocalProvider(LocalUriHandler provides handler, content = content)
}
