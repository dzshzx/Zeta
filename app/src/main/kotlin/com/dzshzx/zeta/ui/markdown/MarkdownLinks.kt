package com.dzshzx.zeta.ui.markdown

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.parseFileLinkTarget
import com.dzshzx.zeta.ui.components.copyText

private const val FILE_SCHEME = "file:"
private const val CONVERSATION_SCHEME = "conversation:"
private const val PATH_LABEL = "path"

/** 当前页面解析相对路径与 `~/` 文件引用所用的基准目录（流式回复、未改写文本与产物文档共用）。 */
@Immutable data class FileLinkBase(val cwd: String = "", val home: String = "")

val LocalFileLinkBase = staticCompositionLocalOf { FileLinkBase() }

/** 产物 Markdown 文档内嵌本地图片的文件版本映射（本地路径 -> version），用于刷新缓存。 */
val LocalArtifactImageVersions = staticCompositionLocalOf<Map<String, String>> { emptyMap() }

/** 点击 Markdown 里的 `conversation://<id>` 链接时的当前页处理回调；未提供时静默忽略，不交给系统打开。 */
val LocalOpenConversationLink = staticCompositionLocalOf<((String) -> Unit)?> { null }

/** 点击 Markdown 里的 `file://` 链接时的当前页预览/打开处理回调（保留行号范围）；未提供时保持复制路径到剪贴板兜底。 */
val LocalOpenFileLink = staticCompositionLocalOf<((FileLinkTarget) -> Unit)?> { null }

/** 点击 Markdown 里的交互图表嵌入卡片时的打开回调（路径、标题）。 */
val LocalOpenWebEmbed = staticCompositionLocalOf<((String, String) -> Unit)?> { null }

/** Markdown 内联本地图片块的渲染委托（由聊天页/产物页注入 `ChatImage`），保持 `ui.markdown` 不反向依赖 `ui.chat`。 */
val LocalMarkdownImageRenderer =
    staticCompositionLocalOf<(@Composable (ImageRef, Modifier) -> Unit)?> { null }

/** 全屏查看单张图片（如点击渲染好的 Mermaid 图表进入全屏缩放与保存）。 */
val LocalOpenImageViewer = staticCompositionLocalOf<((ImageRef) -> Unit)?> { null }

/** 全屏查看 Markdown 表格（支持固定表头、横纵滚动与 CSV/Markdown 复制）。 */
val LocalOpenTableFullScreen = staticCompositionLocalOf<((MarkdownTable) -> Unit)?> { null }

/** 全屏查看块级 LaTeX 公式（支持双指缩放、平移与复制源码）。 */
val LocalOpenMathFullScreen = staticCompositionLocalOf<((MarkdownMath) -> Unit)?> { null }

/**
 * Markdown 内容里的链接点击：`file://` 链接优先交由 [onOpenFile] 处理（携带起始/结束行号），未提供时把主机路径放进剪贴板兜底；
 * 其余交给外层原来的处理器打开，没有能处理的应用等打开失败静默忽略。
 */
internal class MarkdownUriHandler(
    private val outer: UriHandler,
    private val context: Context,
    private val onOpenConversation: ((String) -> Unit)? = null,
    private val onOpenFile: ((FileLinkTarget) -> Unit)? = null,
) : UriHandler {
    override fun openUri(uri: String) {
        val trimmed = uri.trimStart()
        if (trimmed.startsWith(FILE_SCHEME, ignoreCase = true)) {
            parseFileLinkTarget(uri)?.let { target ->
                if (onOpenFile != null) onOpenFile.invoke(target)
                else copyText(context, PATH_LABEL, target.path)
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
