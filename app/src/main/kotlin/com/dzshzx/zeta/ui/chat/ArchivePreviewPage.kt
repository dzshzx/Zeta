package com.dzshzx.zeta.ui.chat

import android.content.Context
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.FileOpenAction
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.MAX_PREVIEW_FILE_BYTES
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.classifyFileClickAction
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.ArchiveEntry
import com.dzshzx.zeta.core.hub.ArchiveListing
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.fileIconFor
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.markdown.LocalFileLinkBase
import java.io.File
import java.util.Base64
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
data class ArchivePreviewTarget(
    val title: String,
    val backend: String,
    val path: String,
    val size: Long = 0L,
    val mtime: Long = 0L,
    val mime: String = "",
)

/** 压缩包目录树的一个节点。[entry] 为 null 的是条目里没有单独列出、由子路径推出来的目录。 */
internal class ArchiveNode(val fullPath: String, entry: ArchiveEntry?) {
    var entry: ArchiveEntry? = entry
        private set

    val children = ArrayList<ArchiveNode>()
    val name: String = fullPath.substringAfterLast('/')
    val depth: Int = fullPath.count { it == '/' }
    val isDir: Boolean
        get() = entry?.isDir ?: true

    val size: Long
        get() = entry?.size ?: 0L

    /** 同一路径又出现一条：目录盖过文件，文件盖不过目录，同类以后来的为准。 */
    fun merge(next: ArchiveEntry?) {
        if (next == null) {
            if (!isDir) entry = null
        } else if (next.isDir || !isDir) {
            entry = next
        }
    }

    fun sort() {
        children.sortWith(
            compareByDescending<ArchiveNode> { it.isDir }
                .thenBy(String.CASE_INSENSITIVE_ORDER) { it.name },
        )
        children.forEach { it.sort() }
    }
}

/** 把扁平的压缩包条目建成目录树，返回不显示的根节点：补上缺的父目录，同路径合并，目录在前、按名称排序。 */
internal fun buildArchiveTree(entries: List<ArchiveEntry>): ArchiveNode {
    val root = ArchiveNode("", null)
    val nodes = hashMapOf("" to root)
    fun put(path: String, entry: ArchiveEntry?): ArchiveNode {
        nodes[path]?.let {
            it.merge(entry)
            return it
        }
        val parent = put(path.substringBeforeLast('/', ""), null)
        val node = ArchiveNode(path, entry)
        nodes[path] = node
        parent.children += node
        return node
    }
    for (entry in entries) {
        val path = normalizeArchiveEntryPath(entry.path)
        if (path.isNotEmpty()) put(path, entry)
    }
    root.sort()
    return root
}

/** 当前该显示的行：从 [root] 往下，只展开 [expandedDirs] 里的目录。 */
internal fun visibleArchiveNodes(
    root: ArchiveNode,
    expandedDirs: Set<String>,
): List<ArchiveNode> = buildList {
    fun append(nodes: List<ArchiveNode>) {
        for (node in nodes) {
            add(node)
            if (node.isDir && node.fullPath in expandedDirs) append(node.children)
        }
    }
    append(root.children)
}

private fun normalizeArchiveEntryPath(raw: String): String =
    raw.replace('\\', '/').split('/').filter { it.isNotEmpty() && it != "." }.joinToString("/")

private sealed interface ArchiveLoadState {
    data object Loading : ArchiveLoadState

    data class Failed(val reason: String) : ArchiveLoadState

    class Ready(val listing: ArchiveListing, val root: ArchiveNode) : ArchiveLoadState
}

@Composable
internal fun ArchivePreviewPage(target: ArchivePreviewTarget, onBack: () -> Unit) {
    val context = LocalContext.current
    val hub = LocalHubBridge.current
    val entryPreview = rememberFilePreviewHost(target.backend, target)
    val exporter = entryPreview.exporter
    val coroutineScope = rememberCoroutineScope()

    var retryKey by remember(target.backend, target.path, target.mtime) { mutableIntStateOf(0) }
    var expandedDirs by remember(target.backend, target.path) { mutableStateOf(emptySet<String>()) }
    var extractingEntry by remember { mutableStateOf<String?>(null) }
    var oversizedEntry by
        remember(target.backend, target.path, target.mtime) {
            mutableStateOf<ArchiveNode?>(null)
        }

    val state by
        produceState<ArchiveLoadState>(
            ArchiveLoadState.Loading,
            target.backend,
            target.path,
            target.mtime,
            retryKey,
        ) {
            value = ArchiveLoadState.Loading
            value = withContext(Dispatchers.IO) { loadArchiveListing(hub, target) }
        }

    val ready = state as? ArchiveLoadState.Ready
    val visibleNodes =
        remember(ready, expandedDirs) {
            ready?.let { visibleArchiveNodes(it.root, expandedDirs) }.orEmpty()
        }
    val listState = rememberLazyListState()
    val scrolled by
        remember(ready, listState) {
            derivedStateOf { ready != null && listState.canScrollBackward }
        }
    val pageTitle = target.title.ifBlank { Strings.filePreviewFallbackTitle() }
    val downloadName = FileExport.safeDownloadName(target.path.ifBlank { pageTitle }, "archive.zip")
    val downloadMime = FileExport.normalizeMimeType(target.mime, downloadName)
    val subtitle =
        ready?.listing?.let { listing ->
            listOfNotNull(
                    Strings.filePreviewArchiveCount(listing.total),
                    target.size.takeIf { it > 0L }?.let(::formatBytes),
                )
                .joinToString(" · ")
        } ?: ""

    fun saveArchive() {
        exporter?.saveRemoteFile(target.backend, target.path, downloadName, downloadMime)
    }

    fun openArchiveEntry(node: ArchiveNode) {
        val entry = node.entry ?: return
        if (extractingEntry != null) return
        val action = classifyFileClickAction(entry.kind, entry.size)
        if (entry.size > MAX_PREVIEW_FILE_BYTES) {
            oversizedEntry = node
            return
        }
        extractingEntry = node.fullPath
        coroutineScope.launch {
            val extracted =
                withContext(Dispatchers.IO) {
                    extractEntryToCache(context, hub, target.backend, target.path, entry)
                }
            extractingEntry = null
            extracted
                .onFailure { err ->
                    context.showToast(
                        Strings.filePreviewLoadFailed(errorReason(err)),
                        long = true,
                    )
                }
                .onSuccess { localFile ->
                    val entryMime = FileExport.normalizeMimeType(entry.mime, node.name)
                    when (action) {
                        FileOpenAction.Image -> {
                            val encoded =
                                withContext(Dispatchers.IO) {
                                    runCatching {
                                        Base64.getEncoder().encodeToString(localFile.readBytes())
                                    }
                                        .getOrNull()
                                }
                            if (encoded != null) {
                                entryPreview.openImage(
                                    InlineImage(
                                        key = "arc:${target.path}:${entry.path}",
                                        base64 = encoded,
                                    ),
                                )
                            }
                        }
                        FileOpenAction.Document,
                        FileOpenAction.Csv,
                        FileOpenAction.Html,
                        FileOpenAction.Pdf,
                        FileOpenAction.Audio,
                        FileOpenAction.Video ->
                            entryPreview.openPreview(
                                action,
                                PreviewSource(
                                    title = node.name,
                                    path = "",
                                    size = entry.size,
                                    kind = entry.kind,
                                    mime = entryMime,
                                    localFile = localFile,
                                ),
                            )
                        // 压缩包里的压缩包与其他文件没有应用内预览，交给其他应用。
                        else -> {
                            if (FileExport.isApk(node.name, entryMime)) {
                                exporter?.saveLocalFile(localFile, node.name, entryMime)
                            } else {
                                exporter?.openLocalWithOtherApp(localFile, entryMime, node.name)
                            }
                        }
                    }
                }
        }
    }

    MiuixPageScaffold(
        title = pageTitle,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            IconActionButton(
                icon = MiuixSymbolIcons.Download,
                contentDescription = Strings.filePreviewArchiveDownloadAll(),
                onClick = ::saveArchive,
            )
            FilePreviewMenu {
                copyPath(target.path)
                if (exporter != null) {
                    export(
                        openIcon = MiuixSymbolIcons.Compress,
                        onSaveLocal = ::saveArchive,
                        onOpenOther = {
                            exporter.openRemoteWithOtherApp(
                                backend = target.backend,
                                remotePath = target.path,
                                fileName = downloadName,
                                mime = downloadMime,
                                mtime = target.mtime,
                                size = target.size,
                            )
                        },
                        onShare = {
                            exporter.withDocumentFile(
                                target.backend,
                                target.path,
                                downloadName,
                                "",
                            ) {
                                exporter.shareLocalFile(it, downloadMime, pageTitle)
                            }
                        },
                    )
                }
            }
        },
    ) { scope ->
        when (val current = state) {
            ArchiveLoadState.Loading ->
                LoadingPlaceholder(Modifier.padding(scope.contentPadding), fill = true)
            is ArchiveLoadState.Failed ->
                FilePreviewFailure(
                    message = current.reason,
                    modifier = Modifier.padding(scope.contentPadding),
                    onRetry = { retryKey += 1 },
                )
            is ArchiveLoadState.Ready -> {
                if (visibleNodes.isEmpty()) {
                    PageMessage(
                        message = Strings.filePreviewArchiveEmpty(),
                        modifier = Modifier.padding(scope.contentPadding),
                    )
                } else {
                    LazyColumn(
                        state = listState,
                        modifier = Modifier.miuixPageScroll(),
                        contentPadding = scope.contentPadding,
                    ) {
                        if (current.listing.truncated) {
                            item(key = "truncated") {
                                val shown = current.listing.entries.size
                                val total = current.listing.total
                                SmallNote(
                                    if (total > shown)
                                        Strings.filePreviewArchiveTruncated(shown, total)
                                    else Strings.filePreviewArchivePartial(shown),
                                    modifier =
                                        Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                                )
                            }
                        }
                        cardListGroup(key = "archive-entries") {
                            items(
                                visibleNodes,
                                key = { _, node ->
                                    "${if (node.isDir) "d" else "f"}:${node.fullPath}"
                                },
                            ) { _, node ->
                                ArchiveTreeRow(
                                    node = node,
                                    expanded = node.fullPath in expandedDirs,
                                    busy = extractingEntry == node.fullPath,
                                    onClick = {
                                        if (node.isDir) {
                                            expandedDirs =
                                                if (node.fullPath in expandedDirs) {
                                                    expandedDirs - node.fullPath
                                                } else {
                                                    expandedDirs + node.fullPath
                                                }
                                        } else {
                                            openArchiveEntry(node)
                                        }
                                    },
                                )
                            }
                        }
                    }
                }
            }
        }
        if (!entryPreview.hasOverlayOpen) {
            FilePreviewDialogs(entryPreview)
            ConfirmDialog(
                show = oversizedEntry != null,
                title = Strings.filePreviewArchiveDownloadAll(),
                summary =
                    oversizedEntry?.let { node ->
                        Strings.filePreviewArchiveEntryTooLargeSummary(
                            node.name,
                            formatBytes(node.entry?.size ?: 0L),
                        )
                    },
                confirmText = Strings.filePreviewArchiveDownloadAll(),
                onConfirm = {
                    oversizedEntry = null
                    if (target.path.isNotBlank()) saveArchive()
                },
                onDismissRequest = { oversizedEntry = null },
            )
        }
    }

    ProvideFilePreviewMarkdownLocals(
        filePreview = entryPreview,
        linkBase = LocalFileLinkBase.current,
    ) {
        FilePreviewOverlays(entryPreview)
    }
}

@Composable
private fun ArchiveTreeRow(
    node: ArchiveNode,
    expanded: Boolean,
    busy: Boolean,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val indent = (node.depth.coerceAtMost(6) * 16).dp
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .clickable(enabled = !busy, onClick = onClick)
                .padding(CardRowPadding)
                .padding(start = indent),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Icon(
            imageVector =
                when {
                    node.isDir && expanded -> ZetaIcons.FolderOpen
                    node.isDir -> MiuixSymbolIcons.Folder
                    else -> fileIconFor(node.name)
                },
            contentDescription = null,
            modifier = Modifier.size(18.dp),
            tint = if (node.isDir) colors.primary else colors.onSurfaceVariantSummary,
        )
        Text(
            text = node.name,
            style = styles.body2,
            fontWeight = if (node.isDir) ZetaFontWeight.ItemTitle else ZetaFontWeight.Body,
            color = colors.onSurface,
            maxLines = 1,
            overflow = TextOverflow.MiddleEllipsis,
            modifier = Modifier.weight(1f),
        )
        if (!node.isDir) {
            Text(
                text = formatBytes(node.size),
                style = styles.footnote1,
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
            )
        } else {
            Icon(
                imageVector =
                    if (expanded) ZetaIcons.ChevronDown else MiuixSymbolIcons.ChevronForward,
                contentDescription = null,
                modifier = Modifier.size(14.dp),
                tint = colors.onSurfaceVariantSummary,
            )
        }
    }
}

private fun loadArchiveListing(hub: HubBridge?, target: ArchivePreviewTarget): ArchiveLoadState {
    val files = hub?.files ?: return ArchiveLoadState.Failed(Strings.sshNoResponse())
    return files
        .archiveList(target.backend, target.path)
        .fold(
            onSuccess = { ArchiveLoadState.Ready(it, buildArchiveTree(it.entries)) },
            onFailure = { err ->
                ArchiveLoadState.Failed(Strings.filePreviewLoadFailed(errorReason(err)))
            },
        )
}

private fun extractEntryToCache(
    context: Context,
    hub: HubBridge?,
    backend: String,
    archivePath: String,
    entry: ArchiveEntry,
): Result<File> {
    val files = hub?.files ?: return Result.failure(HubException(Strings.sshNoResponse()))
    val safeName = FileExport.safeDownloadName(entry.path.substringAfterLast('/'), "entry")
    return PreviewFileCache.newFile(PreviewFileCache.cacheDir(context), "arc-", "-$safeName") {
        files
            .archiveExtractEntry(
                backend = backend,
                archivePath = archivePath,
                entryPath = entry.path,
                localFile = it,
                limitBytes = MAX_PREVIEW_FILE_BYTES,
            )
            .getOrThrow()
    }
}
