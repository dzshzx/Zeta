package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.Image
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.FileOpenAction
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.SessionImage
import com.dzshzx.zeta.core.classifyFileClickAction
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubFileOps
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.ScrollableBlurPositionKey
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.invalidateBackdropOnLayoutChange
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.miuix.scrollableBlurBlocked
import com.dzshzx.zeta.ui.components.miuix.scrollableBlurPositionKey
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
fun ArtifactsScreen(conversationKey: String, onBack: () -> Unit) {
    val conversations = LocalConversations.current
    val conversation = conversations.liveConversations.firstOrNull { it.key == conversationKey }
    androidx.compose.runtime.key(conversationKey) {
        CompositionLocalProvider(
            LocalBackend provides (conversation?.backend ?: Backends.LOCAL),
            LocalImageContext provides remember(conversation) { ImageLoadContext(conversation) },
        ) {
            ArtifactsPage(
                artifacts = conversation?.artifacts.orEmpty(),
                read = { name -> conversation?.readArtifact(name) },
                onBack = onBack,
            )
        }
    }
}

@Composable
internal fun ArtifactsPage(
    artifacts: List<ArtifactInfo>,
    read: (String) -> ArtifactContent?,
    onBack: () -> Unit,
    imageOf: (ArtifactInfo) -> ImageRef? = { it.image },
) {
    val backend = LocalBackend.current
    val filePreview = rememberFilePreviewHost(backend)
    val groups = remember(artifacts, imageOf) { groupArtifacts(artifacts, imageOf) }
    var viewingImage by remember { mutableStateOf<Int?>(null) }
    var openDocument by remember { mutableStateOf<ArtifactInfo?>(null) }

    CompositionLocalProvider(
        LocalFilePreviewHost provides filePreview,
        LocalOpenFileLink provides filePreview::openFileLink,
    ) {
        MiuixPage(
            title = Strings.chatArtifactsTitle(),
            onBack = onBack,
            dialogs = {
                if (openDocument == null && !filePreview.hasOverlayOpen) {
                    FilePreviewDialogs(filePreview)
                }
            },
        ) {
            if (artifacts.isEmpty()) {
                item(key = "empty") {
                    PageMessage(
                        Modifier.fillParentMaxHeight(0.8f),
                        message = Strings.chatArtifactsEmpty(),
                    )
                }
            }
            if (groups.images.isNotEmpty()) {
                item(key = "images") {
                    ArtifactImageRow(groups.images, onOpen = { viewingImage = it })
                }
            }
            items(groups.documents, key = { doc -> "doc:${doc.name}" }) { doc ->
                ArtifactDocumentCard(
                    doc,
                    onOpen = {
                        when (val action = classifyFileClickAction(doc.kind, doc.size)) {
                            FileOpenAction.Html ->
                                filePreview.openHtml(
                                    HtmlPreviewTarget(
                                        title = doc.preview.ifBlank { doc.name },
                                        backend = backend,
                                        path = doc.path,
                                        size = doc.size,
                                        fallbackReadText = {
                                            read(doc.name)?.takeUnless { it.truncated }?.content
                                        },
                                    ),
                                )
                            FileOpenAction.Pdf ->
                                filePreview.openPdf(
                                    PdfPreviewTarget(
                                        title = doc.name,
                                        backend = backend,
                                        path = doc.path,
                                        size = doc.size,
                                    ),
                                )
                            is FileOpenAction.ConfirmDownload ->
                                filePreview.promptDownload(
                                    backend = backend,
                                    path = doc.path,
                                    name = doc.name,
                                    size = doc.size,
                                    mime =
                                        if (doc.kind == ArtifactKind.HTML) "text/html"
                                        else "application/pdf",
                                    tooLargeForPreview = action.tooLargeForPreview,
                                )
                            else -> openDocument = doc
                        }
                    },
                )
            }
            if (groups.others.isNotEmpty()) {
                item(key = "others") {
                    ArtifactOtherFiles(
                        groups.others,
                        onDownload = { file ->
                            filePreview.promptDownload(
                                backend = backend,
                                path = file.path,
                                name = file.name,
                                size = file.size,
                                mime = FileExport.normalizeMimeType(null, file.name),
                                tooLargeForPreview = false,
                            )
                        },
                    )
                }
            }
        }

        viewingImage?.let { start ->
            ImageViewer(groups.images.map { it.ref }, start) { viewingImage = null }
        }
        SlideInPage(openDocument, onBack = { openDocument = null }) { doc ->
            ArtifactDocumentPage(doc, read, onBack = { openDocument = null })
        }
        FilePreviewOverlays(filePreview)
    }
}

@Immutable internal class ArtifactImage(val info: ArtifactInfo, val ref: ImageRef)

@Immutable
internal class ArtifactGroups(
    val images: List<ArtifactImage>,
    val documents: List<ArtifactInfo>,
    val others: List<ArtifactInfo>,
)

internal fun groupArtifacts(
    artifacts: List<ArtifactInfo>,
    imageOf: (ArtifactInfo) -> ImageRef?,
): ArtifactGroups {
    val images = ArrayList<ArtifactImage>()
    val documents = ArrayList<ArtifactInfo>()
    val others = ArrayList<ArtifactInfo>()
    for (item in artifacts) {
        val ref = if (item.group == ArtifactGroup.IMAGE) imageOf(item) else null
        when {
            ref != null -> images += ArtifactImage(item, ref)
            item.group == ArtifactGroup.DOCUMENT -> documents += item
            else -> others += item
        }
    }
    return ArtifactGroups(images, documents, others)
}

private val ArtifactClock = DateTimeFormatter.ofPattern("MM-dd HH:mm", Locale.ROOT)

private fun artifactMeta(item: ArtifactInfo): String {
    val time = runCatching {
        ArtifactClock.format(Instant.parse(item.updatedAt).atZone(ZoneId.systemDefault()))
    }
        .getOrNull()
    return listOfNotNull(formatBytes(item.size), time).joinToString(" · ")
}

private val PageInset = 12.dp

private val ImageCardHeight = 232.dp
private const val ImageMinRatio = 0.62f
private const val ImageMaxRatio = 1.5f
private const val ThumbnailMaxAspect = 3

private const val ImagePendingRatio = 0.75f

internal fun artifactThumbnailEdges(
    count: Int,
    containerWidthPx: Int,
    horizontalInsetPx: Int,
    cardHeightPx: Int,
): Pair<Int, Int> {
    val minEdge =
        if (count == 1) {
            maxOf(containerWidthPx - horizontalInsetPx, cardHeightPx)
        } else {
            cardHeightPx
        }
    return minEdge to minEdge * ThumbnailMaxAspect
}

@Composable
private fun ArtifactImageRow(images: List<ArtifactImage>, onOpen: (Int) -> Unit) {
    val density = LocalDensity.current
    val heightPx = with(density) { ImageCardHeight.roundToPx() }
    val insetPx = with(density) { (PageInset * 2).roundToPx() }
    if (images.size == 1) {
        BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
            val (minEdge, maxEdge) =
                artifactThumbnailEdges(images.size, constraints.maxWidth, insetPx, heightPx)
            ArtifactImageList(images, minEdge, maxEdge, onOpen)
        }
    } else {
        val (minEdge, maxEdge) = artifactThumbnailEdges(images.size, 0, insetPx, heightPx)
        ArtifactImageList(images, minEdge, maxEdge, onOpen)
    }
}

@Composable
private fun ArtifactImageList(
    images: List<ArtifactImage>,
    minEdge: Int,
    maxEdge: Int,
    onOpen: (Int) -> Unit,
) {
    LazyRow(
        modifier = Modifier.fillMaxWidth().padding(bottom = 12.dp),
        contentPadding = PaddingValues(horizontal = PageInset),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        itemsIndexed(images, key = { _, image -> image.info.name }) { index, image ->
            val loaded = rememberChatImage(thumbnailOf(image.ref, minEdge, maxEdge))
            val width =
                if (images.size == 1) Modifier.fillParentMaxWidth()
                else Modifier.width(imageCardWidth(loaded?.bitmap))
            ArtifactImageCard(
                image = image,
                loaded = loaded,
                onOpen = { onOpen(index) },
                modifier = width.height(ImageCardHeight),
            )
        }
    }
}

/** 会话记录里的图 [ref] 短边不低于 [minEdge]、最长边不超过 [maxEdge] 像素的缩略图；别的种类原样。 */
private fun thumbnailOf(ref: ImageRef, minEdge: Int, maxEdge: Int): ImageRef =
    if (ref is SessionImage) ref.copy(maxEdge = maxEdge, minEdge = minEdge) else ref

private fun imageCardWidth(bitmap: ImageBitmap?): Dp {
    val ratio =
        if (bitmap == null || bitmap.height == 0) ImagePendingRatio
        else bitmap.width.toFloat() / bitmap.height
    return ImageCardHeight * ratio.coerceIn(ImageMinRatio, ImageMaxRatio)
}

@Composable
private fun ArtifactImageCard(
    image: ArtifactImage,
    loaded: Loaded?,
    onOpen: () -> Unit,
    modifier: Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    CopyPathMenu(path = image.info.path, modifier = modifier) {
        Box(
            modifier =
                Modifier.fillMaxSize()
                    .clip(SquircleShape(ZetaCorner.Card))
                    .background(colors.tonalFill)
                    .clickable(onClick = onOpen),
            contentAlignment = Alignment.Center,
        ) {
            val bitmap = loaded?.bitmap
            when {
                bitmap != null ->
                    Image(
                        bitmap = bitmap,
                        contentDescription = Strings.chatImage(),
                        contentScale = ContentScale.Crop,
                        alignment = Alignment.TopCenter,
                        modifier = Modifier.fillMaxSize(),
                    )
                loaded != null ->
                    Icon(
                        ZetaIcons.ImageOff,
                        contentDescription = Strings.chatImageUnavailable(),
                        modifier = Modifier.size(22.dp),
                        tint = colors.onBackgroundVariant,
                    )
            }
            Column(
                modifier =
                    Modifier.align(Alignment.BottomStart)
                        .fillMaxWidth()
                        .background(Brush.verticalGradient(listOf(Color.Transparent, ImageScrim)))
                        .padding(start = 12.dp, end = 12.dp, top = 28.dp, bottom = 10.dp),
            ) {
                Text(
                    text = image.info.name,
                    style = styles.body2,
                    fontWeight = ZetaFontWeight.ItemTitle,
                    color = Color.White,
                    maxLines = 1,
                    overflow = TextOverflow.MiddleEllipsis,
                )
                Text(
                    text = formatBytes(image.info.size),
                    style = styles.footnote1,
                    color = Color.White.copy(alpha = 0.78f),
                    maxLines = 1,
                )
            }
        }
    }
}

private val ImageScrim = Color.Black.copy(alpha = 0.62f)

private val PreviewMaxHeight = 136.dp

private const val PREVIEW_SCALE = 0.86f

@Composable
private fun ArtifactDocumentCard(item: ArtifactInfo, onOpen: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val interaction = remember { MutableInteractionSource() }
    CopyPathMenu(
        path = item.path,
        modifier = Modifier.fillMaxWidth().padding(horizontal = PageInset).padding(bottom = 12.dp),
    ) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .cardSurface()
                    .clickable(
                        interactionSource = interaction,
                        indication = LocalIndication.current,
                        onClick = onOpen,
                    ),
        ) {
            if (item.preview.isNotBlank()) {
                ArtifactPreview(
                    item,
                    fade = cardSurfaceColor(),
                    interactionSource = interaction,
                    onOpen = onOpen,
                )
            }
            val kindBadge =
                when (item.kind) {
                    ArtifactKind.HTML -> Strings.filePreviewHtmlBadge()
                    ArtifactKind.PDF -> Strings.filePreviewPdfBadge()
                    else -> null
                }
            Row(
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (kindBadge != null) {
                    TextTag(kindBadge)
                }
                Text(
                    text = item.name,
                    style = styles.footnote1,
                    fontWeight = ZetaFontWeight.ItemTitle,
                    color = colors.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.MiddleEllipsis,
                    modifier = Modifier.weight(1f),
                )
                Text(
                    text = artifactMeta(item),
                    style = styles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
private fun ArtifactPreview(
    item: ArtifactInfo,
    fade: Color,
    interactionSource: MutableInteractionSource,
    onOpen: () -> Unit,
) {
    val density = LocalDensity.current
    val limit = with(density) { PreviewMaxHeight.roundToPx() }
    var overflows by remember(item.preview) { mutableStateOf(false) }
    Box(Modifier.fillMaxWidth().heightIn(max = PreviewMaxHeight).clipToBounds()) {
        CompositionLocalProvider(
            LocalDensity provides Density(density.density * PREVIEW_SCALE, density.fontScale),
        ) {
            Box(
                Modifier.fillMaxWidth()
                    .wrapContentHeight(align = Alignment.Top, unbounded = true)
                    .onSizeChanged { overflows = it.height > limit }
                    .padding(start = 18.dp, end = 18.dp, top = 16.dp),
            ) {
                when (item.kind) {
                    ArtifactKind.MARKDOWN ->
                        StaticMarkdown(
                            content = item.preview,
                            tone = MarkdownTone.Answer,
                        )
                    ArtifactKind.HTML ->
                        Text(
                            text = item.preview,
                            style = MiuixTheme.textStyles.body2,
                            color = MiuixTheme.colorScheme.onSurface,
                            maxLines = 3,
                            overflow = TextOverflow.Ellipsis,
                        )
                    else ->
                        Text(
                            text = item.preview,
                            style = MiuixTheme.textStyles.footnote1.mono(),
                            color = MiuixTheme.colorScheme.onSurface,
                        )
                }
            }
        }
        Box(
            Modifier.matchParentSize()
                .clearAndSetSemantics {}
                .clickable(
                    interactionSource = interactionSource,
                    indication = null,
                    onClick = onOpen,
                )
                .then(
                    if (overflows) {
                        Modifier.background(
                            Brush.verticalGradient(0.6f to Color.Transparent, 1f to fade),
                        )
                    } else {
                        Modifier
                    },
                ),
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ArtifactOtherFiles(
    files: List<ArtifactInfo>,
    onDownload: (ArtifactInfo) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    Column(
        modifier =
            Modifier.fillMaxWidth().padding(horizontal = PageInset + 16.dp).padding(top = 4.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = Strings.chatArtifactsOther(),
            style = styles.footnote1,
            color = colors.onSurfaceVariantSummary,
        )
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            files.forEach { file -> ArtifactOtherChip(file, onDownload = { onDownload(file) }) }
        }
    }
}

@Composable
private fun ArtifactOtherChip(file: ArtifactInfo, onDownload: () -> Unit) {
    val hasPath = file.path.isNotBlank()
    CopyPathMenu(path = file.path) {
        ArtifactOtherChipRow(
            file = file,
            hasPath = hasPath,
            onDownload = onDownload,
        )
    }
}

@Composable
private fun ArtifactOtherChipRow(
    file: ArtifactInfo,
    hasPath: Boolean,
    onDownload: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    LabelPill(
        text = file.name,
        overflow = TextOverflow.MiddleEllipsis,
        onClick = if (hasPath) onDownload else null,
        onClickLabel = Strings.fileDownloadAction(),
        trailing = {
            Text(
                text = formatBytes(file.size),
                style = MiuixTheme.textStyles.footnote1,
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
            )
            if (hasPath) {
                Icon(
                    imageVector = MiuixSymbolIcons.Download,
                    contentDescription = Strings.fileDownloadAction(),
                    modifier = Modifier.size(13.dp),
                    tint = colors.onSurfaceVariantSummary,
                )
            }
        },
    )
}

@Immutable
internal data class RemoteDocumentTarget(
    val title: String,
    val backend: String,
    val path: String,
    val size: Long = 0L,
    val kind: String = ArtifactKind.TEXT,
    val mime: String = "",
)

private sealed interface DocumentState {
    data object Loading : DocumentState

    data class Failed(val message: String) : DocumentState

    data class Binary(val size: Long) : DocumentState

    /** [lines] 是纯文字时按块切好的正文；Markdown 用 [content] 整篇交给渲染器。 */
    class Ready(
        val content: ArtifactContent,
        val lines: List<String>,
        val fromRemoteFile: Boolean = false,
    ) : DocumentState
}

private const val TEXT_CHUNK_LINES = 40

internal fun textChunks(text: String): List<String> =
    text.lineSequence().chunked(TEXT_CHUNK_LINES) { it.joinToString("\n") }.toList()

private fun loadDocument(read: (String) -> ArtifactContent?, name: String): DocumentState {
    val content =
        runCatching { read(name) }.getOrNull()
            ?: return DocumentState.Failed(Strings.chatArtifactLoadFailed())
    val lines =
        if (content.kind == ArtifactKind.MARKDOWN) emptyList() else textChunks(content.content)
    return DocumentState.Ready(content, lines, fromRemoteFile = false)
}

private fun loadRemoteDocument(
    hub: com.dzshzx.zeta.core.hub.HubBridge?,
    target: RemoteDocumentTarget,
): DocumentState {
    val files =
        hub?.files
            ?: return DocumentState.Failed(Strings.filePreviewLoadFailed(Strings.sshNoResponse()))
    val remote =
        files.read(target.backend, target.path, HubFileOps.DEFAULT_TEXT_READ_BYTES).getOrElse { err
            ->
            val reason = err.message?.takeIf { it.isNotBlank() } ?: err.javaClass.simpleName
            return DocumentState.Failed(Strings.filePreviewLoadFailed(reason))
        }
    if (remote.isBinary) return DocumentState.Binary(remote.size)
    val resolvedKind =
        if (target.kind == ArtifactKind.MARKDOWN) ArtifactKind.MARKDOWN else ArtifactKind.TEXT
    val content =
        ArtifactContent(
            name = target.title,
            path = target.path,
            content = remote.text,
            truncated = remote.truncated,
            size = if (remote.size > 0L) remote.size else target.size,
            kind = resolvedKind,
        )
    val lines =
        if (resolvedKind == ArtifactKind.MARKDOWN) emptyList() else textChunks(content.content)
    return DocumentState.Ready(content, lines, fromRemoteFile = true)
}

@Composable
internal fun ArtifactDocumentPage(
    item: ArtifactInfo,
    read: (String) -> ArtifactContent?,
    onBack: () -> Unit,
) {
    var retryKey by remember(item.name, item.updatedAt) { mutableIntStateOf(0) }
    val state by
        produceState<DocumentState>(DocumentState.Loading, item.name, item.updatedAt, retryKey) {
            value = DocumentState.Loading
            value = withContext(Dispatchers.IO) { loadDocument(read, item.name) }
        }
    val docPath = item.path.ifEmpty { (state as? DocumentState.Ready)?.content?.path.orEmpty() }
    val defaultMime =
        if (item.kind == ArtifactKind.MARKDOWN) "text/markdown"
        else FileExport.normalizeMimeType(null, item.name)
    ArtifactDocumentPageContent(
        title = item.name,
        docPath = docPath,
        defaultMime = defaultMime,
        state = state,
        onRetry = { retryKey += 1 },
        onBack = onBack,
    )
}

@Composable
internal fun ArtifactDocumentPage(
    target: RemoteDocumentTarget,
    onBack: () -> Unit,
) {
    val hub = LocalHubBridge.current
    var retryKey by remember(target.backend, target.path) { mutableIntStateOf(0) }
    val state by
        produceState<DocumentState>(
            DocumentState.Loading,
            target.backend,
            target.path,
            hub,
            retryKey,
        ) {
            value = DocumentState.Loading
            value = withContext(Dispatchers.IO) { loadRemoteDocument(hub, target) }
        }
    val preview = LocalFilePreviewHost.current
    val binary = state as? DocumentState.Binary
    if (binary != null && preview != null) {
        androidx.compose.runtime.LaunchedEffect(target, binary) {
            onBack()
            preview.promptDownload(
                target.backend,
                target.path,
                target.title,
                binary.size,
                target.mime,
                false,
            )
        }
        return
    }
    val defaultMime =
        target.mime.ifBlank {
            if (target.kind == ArtifactKind.MARKDOWN) "text/markdown" else "text/plain"
        }
    ArtifactDocumentPageContent(
        title = target.title.ifBlank { Strings.filePreviewFallbackTitle() },
        docPath = target.path,
        defaultMime = defaultMime,
        state = state,
        onRetry = { retryKey += 1 },
        onBack = onBack,
    )
}

@Composable
private fun ArtifactDocumentPageContent(
    title: String,
    docPath: String,
    defaultMime: String,
    state: DocumentState,
    onRetry: () -> Unit,
    onBack: () -> Unit,
) {
    val backend = LocalBackend.current
    val exporter =
        rememberOptionalFileExporter()?.takeUnless {
            docPath.isEmpty() && (state as? DocumentState.Ready)?.content?.truncated == true
        }
    val filePreview = LocalFilePreviewHost.current
    val ready = state as? DocumentState.Ready
    val wrapLines = LocalWrapLines.current
    val setWrapLines = LocalSetWrapLines.current
    val listState = rememberLazyListState()
    val verticalScrollState = rememberScrollState()
    val horizontalScrollState = rememberScrollState()
    val usesLazyList = ready?.content?.kind == ArtifactKind.MARKDOWN || wrapLines
    val scrolled by
        remember(ready, usesLazyList, listState, verticalScrollState) {
            derivedStateOf {
                when {
                    ready == null -> false
                    usesLazyList -> listState.canScrollBackward
                    else -> verticalScrollState.value > 0
                }
            }
        }
    MiuixPageScaffold(
        title = title,
        onBack = onBack,
        isContentScrolled = scrolled,
        blurBlocked = {
            scrollableBlurBlocked(
                usesLazyList = usesLazyList,
                listState = listState,
                verticalScroll = verticalScrollState,
                horizontalScroll = horizontalScrollState,
            )
        },
        blurExtraKey = {
            ArtifactDocumentBlurKey(
                state = state,
                wrapLines = wrapLines,
                position =
                    scrollableBlurPositionKey(
                        usesLazyList = usesLazyList,
                        listState = listState,
                        verticalScroll = verticalScrollState,
                        horizontalScroll = horizontalScrollState,
                    ),
            )
        },
        actions = {
            val exportName = FileExport.safeDownloadName(docPath.ifBlank { title }, "document.txt")
            val exportMime = FileExport.normalizeMimeType(defaultMime, exportName)
            ArtifactDocumentTopBarMenu(
                content = ready?.content?.content,
                docPath = docPath,
                wrapLines = wrapLines,
                onToggleWrap = { setWrapLines(!wrapLines) },
                onSaveLocal =
                    exporter?.let { exp ->
                        { text ->
                            if (docPath.isNotEmpty())
                                exp.saveRemoteFile(backend, docPath, exportName, exportMime)
                            else
                                exp.withDocumentFile(backend, docPath, exportName, text) {
                                    exp.saveLocalFile(it, exportName, exportMime)
                                }
                        }
                    },
                onOpenOther =
                    exporter?.let { exp ->
                        { text ->
                            exp.withDocumentFile(backend, docPath, exportName, text) {
                                exp.openLocalWithOtherApp(it, exportMime)
                            }
                        }
                    },
                onShare =
                    exporter?.let { exp ->
                        { text ->
                            exp.withDocumentFile(backend, docPath, exportName, text) {
                                exp.shareLocalFile(it, exportMime, title)
                            }
                        }
                    },
            )
        },
    ) { scope ->
        when (state) {
            is DocumentState.Binary ->
                PageMessage(
                    message = Strings.chatArtifactLoadFailed(),
                    modifier = Modifier.padding(scope.contentPadding),
                )
            DocumentState.Loading ->
                LoadingPlaceholder(Modifier.padding(scope.contentPadding), fill = true)
            is DocumentState.Failed ->
                PageMessage(
                    message = state.message,
                    modifier = Modifier.padding(scope.contentPadding),
                ) {
                    ButtonBar(
                        ButtonBarAction(Strings.commonRetry(), role = ButtonRole.Primary) {
                            onRetry()
                        },
                    )
                }
            is DocumentState.Ready ->
                ArtifactDocumentBody(
                    state = state,
                    scope = scope,
                    wrapLines = wrapLines,
                    listState = listState,
                    verticalScrollState = verticalScrollState,
                    horizontalScrollState = horizontalScrollState,
                )
        }
        if (filePreview != null && filePreview.pendingDownload != null) {
            FilePreviewDialogs(filePreview)
        }
    }
}

private data class ArtifactDocumentBlurKey(
    val state: DocumentState,
    val wrapLines: Boolean,
    val position: ScrollableBlurPositionKey,
)

@Composable
private fun ArtifactDocumentBody(
    state: DocumentState.Ready,
    scope: MiuixPageContentScope,
    wrapLines: Boolean,
    listState: LazyListState,
    verticalScrollState: ScrollState,
    horizontalScrollState: ScrollState,
) {
    val padding = documentPadding(scope.contentPadding)
    val truncated =
        if (!state.content.truncated) null
        else if (state.fromRemoteFile) Strings.fileReadTruncated(formatBytes(state.content.size))
        else Strings.chatArtifactTruncated(formatBytes(state.content.size))
    if (state.content.kind == ArtifactKind.MARKDOWN) {
        val body =
            remember(state.content.content, truncated) {
                if (truncated == null) state.content.content
                else "${state.content.content}\n\n---\n\n*$truncated*"
            }
        LazyStaticMarkdown(
            content = body,
            tone = MarkdownTone.Answer,
            modifier = Modifier.miuixPageScroll().invalidateBackdropOnLayoutChange(listState),
            contentPadding = padding,
            listState = listState,
        )
        return
    }
    ArtifactPlainTextBody(
        lines = state.lines,
        truncated = truncated,
        scope = scope,
        padding = padding,
        wrapLines = wrapLines,
        listState = listState,
        verticalScrollState = verticalScrollState,
        horizontalScrollState = horizontalScrollState,
    )
}

@Composable
internal fun ArtifactPlainTextBody(
    lines: List<String>,
    truncated: String?,
    scope: MiuixPageContentScope,
    padding: PaddingValues,
    wrapLines: Boolean,
    listState: LazyListState,
    verticalScrollState: ScrollState,
    horizontalScrollState: ScrollState,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val mono = styles.footnote1.mono()
    if (wrapLines) {
        LazyColumn(
            state = listState,
            modifier = Modifier.miuixPageScroll().invalidateBackdropOnLayoutChange(listState),
            contentPadding = padding,
        ) {
            items(lines) { chunk -> Text(text = chunk, style = mono, color = colors.onBackground) }
            if (truncated != null) {
                item(key = "truncated") {
                    Text(
                        text = truncated,
                        style = styles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        modifier = Modifier.padding(top = 12.dp),
                    )
                }
            }
        }
        return
    }
    NoWrapDocumentFrame(scope) {
        Box(
            modifier =
                Modifier.fillMaxSize()
                    .verticalScroll(verticalScrollState)
                    .horizontalScroll(horizontalScrollState),
        ) {
            Column(modifier = Modifier.padding(horizontal = 16.dp, vertical = 14.dp)) {
                lines.forEach { chunk ->
                    Text(text = chunk, style = mono, color = colors.onBackground, softWrap = false)
                }
                if (truncated != null) {
                    Text(
                        text = truncated,
                        style = styles.footnote1,
                        color = colors.onSurfaceVariantSummary,
                        softWrap = false,
                        modifier = Modifier.padding(top = 12.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun NoWrapDocumentFrame(scope: MiuixPageContentScope, content: @Composable () -> Unit) {
    val direction = LocalLayoutDirection.current
    val page = scope.contentPadding
    Box(
        modifier =
            Modifier.fillMaxSize()
                .padding(
                    start = page.calculateStartPadding(direction) + PageInset,
                    top = page.calculateTopPadding(),
                    end = page.calculateEndPadding(direction) + PageInset,
                    bottom = page.calculateBottomPadding() + 12.dp,
                ),
    ) {
        Card(modifier = Modifier.fillMaxSize()) { content() }
    }
}

@Composable
private fun ArtifactDocumentTopBarMenu(
    content: String?,
    docPath: String,
    wrapLines: Boolean,
    onToggleWrap: () -> Unit,
    onSaveLocal: ((String) -> Unit)? = null,
    onOpenOther: ((String) -> Unit)? = null,
    onShare: ((String) -> Unit)? = null,
) {
    val context = LocalContext.current
    val items = buildList {
        if (content != null) {
            add(
                MenuItem(
                    text = Strings.markdownCopyAll(),
                    icon = MiuixSymbolIcons.Copy,
                    onClick = { copyText(context, "document", content) },
                ),
            )
        }
        if (docPath.isNotBlank()) {
            add(
                MenuItem(
                    text = Strings.chatCopyFilePath(),
                    icon = MiuixSymbolIcons.Copy,
                    onClick = { copyText(context, "path", docPath) },
                ),
            )
        }
        if (content != null) {
            add(
                MenuItem(
                    text = Strings.markdownWrapLines(),
                    icon = ZetaIcons.WrapText,
                    selected = wrapLines,
                    onClick = onToggleWrap,
                ),
            )
            if (onSaveLocal != null) {
                add(
                    MenuItem(
                        text = Strings.fileSaveToDevice(),
                        icon = MiuixSymbolIcons.Download,
                        onClick = { onSaveLocal(content) },
                    ),
                )
            }
            if (onOpenOther != null) {
                add(
                    MenuItem(
                        text = Strings.fileOpenWithOtherApp(),
                        icon = MiuixSymbolIcons.File,
                        onClick = { onOpenOther(content) },
                    ),
                )
            }
            if (onShare != null) {
                add(
                    MenuItem(
                        text = Strings.chatShare(),
                        icon = MiuixSymbolIcons.Share,
                        onClick = { onShare(content) },
                    ),
                )
            }
        }
    }
    if (items.isNotEmpty()) TopBarMoreMenu(listOf(MenuEntry(items = items)))
}

@Composable
internal fun documentPadding(page: PaddingValues): PaddingValues {
    val direction = LocalLayoutDirection.current
    return PaddingValues(
        start = page.calculateStartPadding(direction) + 16.dp,
        top = page.calculateTopPadding() + 14.dp,
        end = page.calculateEndPadding(direction) + 16.dp,
        bottom = page.calculateBottomPadding() + 14.dp,
    )
}
