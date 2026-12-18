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
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.FileOpenAction
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.SessionImage
import com.dzshzx.zeta.core.classifyFileClickAction
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubFileOps
import com.dzshzx.zeta.core.readFileTextBounded
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.codeLineHighlight
import com.dzshzx.zeta.ui.components.codeLineHighlightBar
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.markdown.FileLinkBase
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.LocalArtifactImageVersions
import com.dzshzx.zeta.ui.markdown.LocalFileLinkBase
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import com.dzshzx.zeta.ui.markdown.highlightCodeLines
import com.dzshzx.zeta.ui.markdown.inferCodeLanguage
import com.dzshzx.zeta.ui.markdown.rememberSyntaxPalette
import java.io.File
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
    val deviceSettings = LocalDeviceSettings.current
    val conversation = conversations.liveConversations.firstOrNull { it.key == conversationKey }
    val backend = conversation?.backend.orEmpty()
    val hostHome = deviceSettings.home(backend).orEmpty()
    val linkBase =
        remember(conversation?.cwd, hostHome) {
            FileLinkBase(conversation?.cwd.orEmpty(), hostHome)
        }
    androidx.compose.runtime.key(conversationKey) {
        CompositionLocalProvider(
            LocalBackend provides backend,
            LocalFileLinkBase provides linkBase,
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
    val linkBase = LocalFileLinkBase.current
    val filePreview = rememberFilePreviewHost(backend)
    val groups = remember(artifacts, imageOf) { groupArtifacts(artifacts, imageOf) }
    var viewingImage by remember { mutableStateOf<Int?>(null) }
    var openDocument by remember { mutableStateOf<ArtifactInfo?>(null) }

    fun openArtifactEntry(file: ArtifactInfo) {
        when (val action = classifyFileClickAction(file.kind, file.size)) {
            FileOpenAction.Html ->
                filePreview.openHtml(
                    HtmlPreviewTarget(
                        title = file.preview.ifBlank { file.name },
                        backend = backend,
                        path = file.path,
                        size = file.size,
                        fallbackReadText = {
                            read(file.name)?.takeUnless { it.truncated }?.content
                        },
                    ),
                )
            FileOpenAction.Pdf ->
                filePreview.openPdf(
                    PdfPreviewTarget(
                        title = file.name,
                        backend = backend,
                        path = file.path,
                        size = file.size,
                    ),
                )
            FileOpenAction.Csv ->
                filePreview.openCsv(
                    CsvPreviewTarget(
                        title = file.name,
                        backend = backend,
                        path = file.path,
                        size = file.size,
                        mime = FileExport.normalizeMimeType(null, file.name),
                        fallbackReadText = { read(file.name)?.content },
                    ),
                )
            FileOpenAction.Archive ->
                filePreview.openArchive(
                    ArchivePreviewTarget(
                        title = file.name,
                        backend = backend,
                        path = file.path,
                        size = file.size,
                        mime = FileExport.normalizeMimeType(null, file.name),
                    ),
                )
            FileOpenAction.Audio,
            FileOpenAction.Video ->
                filePreview.openMedia(
                    MediaPreviewTarget(
                        title = file.name,
                        backend = backend,
                        path = file.path,
                        isVideo = action == FileOpenAction.Video,
                        size = file.size,
                        mime = FileExport.normalizeMimeType(null, file.name),
                    ),
                )
            is FileOpenAction.ConfirmDownload ->
                filePreview.promptDownload(
                    backend = backend,
                    path = file.path,
                    name = file.name,
                    size = file.size,
                    mime = FileExport.normalizeMimeType(null, file.name),
                    tooLargeForPreview = action.tooLargeForPreview,
                )
            else -> openDocument = file
        }
    }

    ProvideFilePreviewMarkdownLocals(filePreview = filePreview, linkBase = linkBase) {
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
                ArtifactDocumentCard(doc, onOpen = { openArtifactEntry(doc) })
            }
            if (groups.others.isNotEmpty()) {
                item(key = "others") {
                    ArtifactOtherFiles(groups.others, onDownload = ::openArtifactEntry)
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
                    ArtifactKind.CSV -> Strings.filePreviewCsvBadge()
                    ArtifactKind.ARCHIVE -> Strings.filePreviewArchiveBadge()
                    ArtifactKind.AUDIO -> Strings.filePreviewAudioBadge()
                    ArtifactKind.VIDEO -> Strings.filePreviewVideoBadge()
                    else -> null
                }
            Row(
                modifier = Modifier.fillMaxWidth().padding(CardRowPadding),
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
    Column(
        modifier =
            Modifier.fillMaxWidth().padding(horizontal = PageInset + 16.dp).padding(top = 4.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        SmallNote(Strings.chatArtifactsOther())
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
    val startLine: Int? = null,
    val endLine: Int? = null,
    val localFile: File? = null,
) {
    val highlightLines: IntRange?
        get() = startLine?.let { s -> s..(endLine?.coerceAtLeast(s) ?: s) }
}

private sealed interface DocumentState {
    data object Loading : DocumentState

    data class Failed(val message: String) : DocumentState

    data class Binary(val size: Long) : DocumentState

    /** [lines] 是纯文字按行切分的列表；Markdown 用 [content] 整篇交给渲染器。 */
    class Ready(
        val content: ArtifactContent,
        val lines: List<String>,
        val fromRemoteFile: Boolean = false,
    ) : DocumentState
}

private fun loadDocument(read: (String) -> ArtifactContent?, name: String): DocumentState {
    val content =
        runCatching { read(name) }.getOrNull()
            ?: return DocumentState.Failed(Strings.chatArtifactLoadFailed())
    val lines = if (content.kind == ArtifactKind.MARKDOWN) emptyList() else content.content.lines()
    return DocumentState.Ready(content, lines, fromRemoteFile = false)
}

private fun loadRemoteDocument(
    hub: com.dzshzx.zeta.core.hub.HubBridge?,
    target: RemoteDocumentTarget,
): DocumentState {
    target.localFile
        ?.takeIf { it.isFile }
        ?.let { local ->
            val read = runCatching {
                readFileTextBounded(local)
            }
                .getOrElse { err ->
                    return DocumentState.Failed(Strings.filePreviewLoadFailed(errorReason(err)))
                }
            val resolvedKind =
                if (target.kind == ArtifactKind.MARKDOWN) ArtifactKind.MARKDOWN
                else ArtifactKind.TEXT
            val content =
                ArtifactContent(
                    name = target.title,
                    path = target.path,
                    content = read.text,
                    truncated = read.truncated,
                    size = read.totalBytes,
                    kind = resolvedKind,
                )
            val lines =
                if (resolvedKind == ArtifactKind.MARKDOWN && target.highlightLines == null) {
                    emptyList()
                } else {
                    read.text.lines()
                }
            return DocumentState.Ready(content, lines, fromRemoteFile = true)
        }
    val files =
        hub?.files
            ?: return DocumentState.Failed(Strings.filePreviewLoadFailed(Strings.sshNoResponse()))
    val remote =
        files.read(target.backend, target.path, HubFileOps.DEFAULT_TEXT_READ_BYTES).getOrElse { err
            ->
            return DocumentState.Failed(Strings.filePreviewLoadFailed(errorReason(err)))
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
        if (resolvedKind == ArtifactKind.MARKDOWN && target.highlightLines == null) {
            emptyList()
        } else {
            content.content.lines()
        }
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
    var retryKey by
        remember(target.backend, target.path, target.localFile, target.kind, target.size) {
            mutableIntStateOf(0)
        }
    val state by
        produceState<DocumentState>(
            DocumentState.Loading,
            target.backend,
            target.path,
            target.localFile,
            target.kind,
            target.size,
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
        highlightLines = target.highlightLines,
        localFile = target.localFile,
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
    highlightLines: IntRange? = null,
    localFile: File? = null,
    onRetry: () -> Unit,
    onBack: () -> Unit,
) {
    val backend = LocalBackend.current
    val exporter =
        rememberOptionalFileExporter()?.takeUnless {
            docPath.isEmpty() &&
                localFile == null &&
                (state as? DocumentState.Ready)?.content?.truncated == true
        }
    val filePreview = LocalFilePreviewHost.current
    val ready = state as? DocumentState.Ready
    val wrapLines = LocalWrapLines.current
    val setWrapLines = LocalSetWrapLines.current
    val listState = rememberLazyListState()
    val horizontalScrollState = rememberScrollState()
    val scrolled by
        remember(ready, listState) {
            derivedStateOf { ready != null && listState.canScrollBackward }
        }
    val subtitle =
        remember(highlightLines) {
            when {
                highlightLines == null -> ""
                highlightLines.first == highlightLines.last ->
                    Strings.filePreviewLineSingle(highlightLines.first)
                else -> Strings.filePreviewLineRange(highlightLines.first, highlightLines.last)
            }
        }
    MiuixPageScaffold(
        title = title,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            val exportName = FileExport.safeDownloadName(docPath.ifBlank { title }, "document.txt")
            val exportMime = FileExport.normalizeMimeType(defaultMime, exportName)
            FilePreviewMenu {
                val text = ready?.content?.content
                if (text != null) copyAll("document", text)
                copyPath(docPath)
                if (text != null) wrapToggle(wrapLines) { setWrapLines(!wrapLines) }
                if (text != null && exporter != null) {
                    exportDocument(
                        exporter = exporter,
                        backend = backend,
                        path = docPath,
                        fileName = exportName,
                        mime = exportMime,
                        title = title,
                        text = text,
                        localFile = localFile,
                    )
                }
            }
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
                FilePreviewFailure(
                    message = state.message,
                    modifier = Modifier.padding(scope.contentPadding),
                    onRetry = onRetry,
                )
            is DocumentState.Ready ->
                ArtifactDocumentBody(
                    state = state,
                    scope = scope,
                    wrapLines = wrapLines,
                    listState = listState,
                    horizontalScrollState = horizontalScrollState,
                    languageHint = docPath.ifBlank { title },
                    highlightLines = highlightLines,
                )
        }
        if (filePreview != null && filePreview.pendingDownload != null) {
            FilePreviewDialogs(filePreview)
        }
    }
}

@Composable
private fun ArtifactDocumentBody(
    state: DocumentState.Ready,
    scope: MiuixPageContentScope,
    wrapLines: Boolean,
    listState: LazyListState,
    horizontalScrollState: ScrollState,
    languageHint: String,
    highlightLines: IntRange?,
) {
    val padding = documentPadding(scope.contentPadding)
    val truncated =
        if (!state.content.truncated) null
        else if (state.fromRemoteFile) Strings.fileReadTruncated(formatBytes(state.content.size))
        else Strings.chatArtifactTruncated(formatBytes(state.content.size))
    if (state.content.kind == ArtifactKind.MARKDOWN && highlightLines == null) {
        val outerBase = LocalFileLinkBase.current
        val docDir =
            remember(state.content.path, outerBase.cwd) {
                val p = state.content.path.replace('\\', '/')
                val slash = p.lastIndexOf('/')
                if (slash > 0) p.substring(0, slash) else outerBase.cwd
            }
        val mdBase = remember(docDir, outerBase.home) { FileLinkBase(docDir, outerBase.home) }
        val body =
            remember(state.content.content, truncated) {
                if (truncated == null) state.content.content
                else "${state.content.content}\n\n---\n\n*$truncated*"
            }
        CompositionLocalProvider(
            LocalArtifactImageVersions provides state.content.imageVersions,
            LocalFileLinkBase provides mdBase,
        ) {
            LazyStaticMarkdown(
                content = body,
                tone = MarkdownTone.Answer,
                modifier = Modifier.miuixPageScroll(),
                contentPadding = padding,
                listState = listState,
            )
        }
        return
    }
    val lines =
        if (state.lines.isNotEmpty() || state.content.content.isEmpty()) {
            state.lines
        } else {
            remember(state.content.content) { state.content.content.lines() }
        }
    val resolvedLanguageHint =
        if (
            state.content.kind == ArtifactKind.MARKDOWN && inferCodeLanguage(languageHint) == null
        ) {
            "markdown"
        } else {
            languageHint
        }
    ArtifactPlainTextBody(
        lines = lines,
        truncated = truncated,
        scope = scope,
        padding = padding,
        wrapLines = wrapLines,
        listState = listState,
        horizontalScrollState = horizontalScrollState,
        languageHint = resolvedLanguageHint,
        highlightLines = highlightLines,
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
    horizontalScrollState: ScrollState,
    languageHint: String? = null,
    highlightLines: IntRange? = null,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val mono = styles.footnote1.mono()
    val palette = rememberSyntaxPalette()
    val plainLines = remember(lines) { lines.map(::AnnotatedString) }
    var highlighted by remember(lines, languageHint, palette) { mutableStateOf(plainLines) }
    LaunchedEffect(lines, languageHint, palette) {
        if (lines.isEmpty() || inferCodeLanguage(languageHint) == null) {
            highlighted = plainLines
        } else {
            highlighted =
                withContext(Dispatchers.Default) {
                    highlightCodeLines(lines, languageHint, palette)
                }
        }
    }
    val gutterDigits = remember(lines.size) { maxOf(lines.size.toString().length, 2) }
    val gutterWidth = remember(gutterDigits) { (gutterDigits * 8 + 18).dp }
    val highlightBg = colors.codeLineHighlight
    val highlightBar = colors.codeLineHighlightBar
    val dividerColor = colors.fill8
    val density = LocalDensity.current
    val textMeasurer = rememberTextMeasurer()
    val noWrapContentWidth =
        remember(lines, mono, density, wrapLines) {
            if (wrapLines || lines.isEmpty()) {
                0.dp
            } else {
                val charWidthPx =
                    textMeasurer
                        .measure("M", style = mono, maxLines = 1)
                        .size
                        .width
                        .coerceAtLeast(1)
                var maxCols = 0
                var widestByCols = ""
                var longestByLength = ""
                for (line in lines) {
                    val cols = estimateVisualColumns(line)
                    if (cols > maxCols) {
                        maxCols = cols
                        widestByCols = line
                    }
                    if (line.length > longestByLength.length) {
                        longestByLength = line
                    }
                }
                var maxPx = (maxCols * charWidthPx * 1.05f).toInt()
                if (widestByCols.isNotEmpty()) {
                    val measured =
                        textMeasurer
                            .measure(widestByCols, style = mono, softWrap = false, maxLines = 1)
                            .size
                            .width
                    if (measured > maxPx) maxPx = measured
                }
                if (longestByLength.isNotEmpty() && longestByLength != widestByCols) {
                    val measured =
                        textMeasurer
                            .measure(longestByLength, style = mono, softWrap = false, maxLines = 1)
                            .size
                            .width
                    if (measured > maxPx) maxPx = measured
                }
                with(density) { maxPx.toDp() } + 32.dp
            }
        }

    var viewportHeightPx by remember { mutableIntStateOf(0) }
    LaunchedEffect(highlightLines, lines.size, viewportHeightPx) {
        val targetLine = highlightLines?.first ?: return@LaunchedEffect
        if (lines.isEmpty()) return@LaunchedEffect
        val index = (targetLine - 1).coerceIn(0, lines.lastIndex)
        val centerOffset =
            if (viewportHeightPx > 0) -(viewportHeightPx / 3)
            else -with(density) { 120.dp.roundToPx() }
        listState.scrollToItem(index = index, scrollOffset = centerOffset)
    }

    @Composable
    fun Document(contentPadding: PaddingValues) {
        ProvideSelectionScrollViewport(
            scrollable = listState,
            contentPadding = contentPadding,
            modifier = Modifier.fillMaxSize().onSizeChanged { viewportHeightPx = it.height },
        ) {
            TextSelectionContainer(Modifier.fillMaxSize(), scrollsInternally = true) {
                LazyColumn(
                    state = listState,
                    modifier = Modifier.fillMaxSize().miuixPageScroll(),
                    contentPadding = contentPadding,
                ) {
                    itemsIndexed(highlighted, key = { idx, _ -> idx }) { idx, annotatedLine ->
                        val lineNo = idx + 1
                        val isTarget = highlightLines != null && lineNo in highlightLines
                        Row(
                            modifier =
                                Modifier.fillMaxWidth()
                                    .then(
                                        if (isTarget) {
                                            Modifier.background(highlightBg).drawBehind {
                                                drawRect(
                                                    color = highlightBar,
                                                    topLeft = Offset.Zero,
                                                    size = Size(3.dp.toPx(), size.height),
                                                )
                                            }
                                        } else {
                                            Modifier
                                        },
                                    )
                                    .padding(vertical = 1.dp),
                            verticalAlignment = Alignment.Top,
                        ) {
                            DisableSelection {
                                Text(
                                    text = lineNo.toString(),
                                    style = mono,
                                    color =
                                        if (isTarget) colors.primary
                                        else colors.onBackgroundVariant,
                                    textAlign = TextAlign.End,
                                    maxLines = 1,
                                    modifier =
                                        Modifier.width(gutterWidth)
                                            .drawBehind {
                                                val x = size.width - 0.5.dp.toPx()
                                                drawLine(
                                                    color = dividerColor,
                                                    start = Offset(x, 0f),
                                                    end = Offset(x, size.height),
                                                    strokeWidth = 0.5.dp.toPx(),
                                                )
                                            }
                                            .padding(end = 8.dp),
                                )
                            }
                            if (wrapLines) {
                                SelectableText(
                                    text = annotatedLine,
                                    style = mono,
                                    color = colors.onBackground,
                                    softWrap = true,
                                    modifier =
                                        Modifier.weight(1f).padding(start = 10.dp, end = 8.dp),
                                )
                            } else {
                                // 每行共享相同内容宽度，避免短行覆写 horizontalScrollState.maxValue 导致横向滚动回弹归零。
                                Box(
                                    modifier =
                                        Modifier.weight(1f).horizontalScroll(horizontalScrollState),
                                ) {
                                    SelectableText(
                                        text = annotatedLine,
                                        style = mono,
                                        color = colors.onBackground,
                                        softWrap = false,
                                        modifier =
                                            Modifier.width(noWrapContentWidth)
                                                .padding(start = 10.dp, end = 12.dp),
                                    )
                                }
                            }
                        }
                    }
                    if (truncated != null) {
                        item(key = "truncated") {
                            SelectableText(
                                text = truncated,
                                style = styles.footnote1,
                                color = colors.onSurfaceVariantSummary,
                                modifier =
                                    Modifier.fillMaxWidth()
                                        .padding(horizontal = 16.dp, vertical = 12.dp),
                            )
                        }
                    }
                }
            }
        }
    }

    if (wrapLines) {
        val edgePadding =
            PaddingValues(
                top = padding.calculateTopPadding(),
                bottom = padding.calculateBottomPadding(),
            )
        Document(edgePadding)
    } else {
        NoWrapDocumentFrame(scope) {
            Document(PaddingValues(vertical = 10.dp))
        }
    }
}

private fun estimateVisualColumns(line: String): Int {
    var cols = 0
    for (ch in line) {
        cols +=
            when {
                ch == '\t' -> 8
                ch.code > 0x7F -> 2
                else -> 1
            }
    }
    return cols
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
internal fun documentPadding(page: PaddingValues): PaddingValues {
    val direction = LocalLayoutDirection.current
    return PaddingValues(
        start = page.calculateStartPadding(direction) + 16.dp,
        top = page.calculateTopPadding() + 14.dp,
        end = page.calculateEndPadding(direction) + 16.dp,
        bottom = page.calculateBottomPadding() + 14.dp,
    )
}
