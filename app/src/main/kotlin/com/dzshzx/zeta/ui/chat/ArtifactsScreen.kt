package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.MutableTransitionState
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
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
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
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.BoundedTextRead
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
import com.dzshzx.zeta.core.readFileTextBounded
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.rememberOptionalFileExporter
import com.dzshzx.zeta.ui.components.DisableTextSelection
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.codeLineHighlight
import com.dzshzx.zeta.ui.components.codeLineHighlightBar
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.mediaScrim
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.ZetaCard
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.fileIconFor
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleShape
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.onMediaScrim
import com.dzshzx.zeta.ui.components.rememberRetainedWhile
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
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
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
fun ArtifactsScreen(conversationKey: String, onBack: () -> Unit) {
    val conversations = LocalConversations.current
    val conversation = conversations.liveConversations.firstOrNull { it.key == conversationKey }
    val backend = conversation?.backend.orEmpty()
    val linkBase = rememberFileLinkBase(conversation)
    androidx.compose.runtime.key(conversationKey) {
        ProvideConversationRenderContext(backend = backend, conversation = conversation) {
            CompositionLocalProvider(LocalFileLinkBase provides linkBase) {
                ArtifactsPage(
                    artifacts = conversation?.artifacts.orEmpty(),
                    read = { name -> conversation?.readArtifact(name) },
                    onBack = onBack,
                )
            }
        }
    }
}

@Composable
internal fun ArtifactsPage(
    artifacts: List<ArtifactInfo>,
    read: (String) -> ArtifactContent?,
    onBack: () -> Unit,
    imageOf: (ArtifactInfo) -> ImageRef? = { it.image },
    documentContent: @Composable (ArtifactInfo, () -> Unit) -> Unit = { doc, close ->
        ArtifactDocumentPage(doc, read, onBack = close)
    },
) {
    val backend = LocalBackend.current
    val linkBase = LocalFileLinkBase.current
    val filePreview = rememberFilePreviewHost(backend)
    val groups = remember(artifacts, imageOf) { groupArtifacts(artifacts, imageOf) }
    var viewingImage by remember { mutableStateOf<Int?>(null) }
    var openDocument by remember { mutableStateOf<ArtifactInfo?>(null) }
    val openDocTransition = remember { MutableTransitionState(false) }
    openDocTransition.targetState = openDocument != null
    val openDocScrubbing = remember { mutableStateOf(false) }
    val openDocVisible =
        remember(openDocTransition) {
            derivedStateOf { openDocument != null || openDocTransition.isVisibleOrTransitioning }
        }

    fun openArtifactEntry(file: ArtifactInfo) {
        when (val action = classifyFileClickAction(file.kind, file.size)) {
            is FileOpenAction.ConfirmDownload ->
                filePreview.promptDownload(
                    path = file.path,
                    name = file.name,
                    size = file.size,
                    mime = "",
                    tooLargeForPreview = action.tooLargeForPreview,
                )
            FileOpenAction.Document,
            FileOpenAction.Image -> openDocument = file
            else -> {
                val html = action == FileOpenAction.Html
                filePreview.openPreview(
                    action,
                    PreviewSource(
                        title = if (html) file.preview.ifBlank { file.name } else file.name,
                        path = file.path,
                        size = file.size,
                        // 半截网页渲染出来是错的，宁可报读取失败；表格截断了仍然有用。
                        fallbackReadText = {
                            read(file.name)
                                ?.takeUnless { html && it.truncated }
                                ?.let { BoundedTextRead(it.content, it.truncated, it.size) }
                        },
                    ),
                )
            }
        }
    }

    ProvideFilePreviewMarkdownLocals(filePreview = filePreview, linkBase = linkBase) {
        Box(Modifier.fillMaxSize()) {
            ProvidePageOcclusion(
                occluded = {
                    (openDocument != null &&
                        openDocTransition.isSettledVisible &&
                        !openDocScrubbing.value) || filePreview.occludesUnderlying
                },
                isolateNavigation = {
                    openDocVisible.value || filePreview.hasVisibleOverlay || viewingImage != null
                },
            ) {
                MiuixPage(
                    title = Strings.chatArtifactsTitle(),
                    onBack = onBack,
                    dialogs = {
                        if (!openDocVisible.value && !filePreview.hasVisibleOverlay) {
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
                        item(key = "images", contentType = "artifact_images") {
                            ArtifactImageRow(groups.images, onOpen = { viewingImage = it })
                        }
                    }
                    items(
                        groups.documents,
                        key = { doc -> "doc:${doc.name}" },
                        contentType = { "artifact_doc" },
                    ) { doc ->
                        ArtifactDocumentCard(doc, onOpen = { openArtifactEntry(doc) })
                    }
                    if (groups.others.isNotEmpty()) {
                        item(key = "others", contentType = "artifact_others") {
                            ArtifactOtherFiles(groups.others, onDownload = ::openArtifactEntry)
                        }
                    }
                }
            }

            viewingImage?.let { start ->
                ImageViewer(groups.images.map { it.ref }, start) { viewingImage = null }
            }

            ProvidePageOcclusion(
                occluded = { filePreview.occludesUnderlying },
                isolateNavigation = { filePreview.hasVisibleOverlay || viewingImage != null },
            ) {
                SlideInPage(
                    state = openDocTransition,
                    onBack = { openDocument = null },
                    onBackScrubChange = { openDocScrubbing.value = it },
                ) {
                    ProvideFilePreviewScaffoldDialogs(filePreview = filePreview) {
                        val retainedDocument =
                            rememberRetainedWhile(openDocument, keepWhenNull = openDocVisible.value)
                        retainedDocument?.let { doc ->
                            documentContent(doc) { openDocument = null }
                        }
                    }
                }
            }

            FilePreviewOverlays(filePreview)
        }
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
        modifier = Modifier.fillMaxWidth().padding(bottom = ZetaSpacing.Md),
        contentPadding = PaddingValues(horizontal = PageInset),
        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.SmPlus),
    ) {
        itemsIndexed(
            images,
            key = { _, image -> image.info.name },
            contentType = { _, _ -> "artifact_image" },
        ) { index, image ->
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
                    .clip(rememberSquircleShape(ZetaCorner.Card))
                    .background(colors.tonalFill)
                    .clickable(role = Role.Button, onClick = onOpen),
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
                        .background(
                            Brush.verticalGradient(
                                listOf(
                                    Color.Transparent,
                                    colors.mediaScrim.copy(alpha = ImageScrimAlpha),
                                ),
                            ),
                        )
                        .padding(
                            start = ZetaSpacing.Md,
                            end = ZetaSpacing.Md,
                            top = 28.dp,
                            bottom = ZetaSpacing.SmPlus,
                        ),
            ) {
                Text(
                    text = image.info.name,
                    style = styles.body2,
                    fontWeight = ZetaFontWeight.ItemTitle,
                    color = colors.onMediaScrim,
                    maxLines = 1,
                    overflow = TextOverflow.MiddleEllipsis,
                )
                Text(
                    text = formatBytes(image.info.size),
                    style = styles.footnote1,
                    color = colors.onMediaScrim.copy(alpha = 0.78f),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

private const val ImageScrimAlpha = 0.62f

private val PreviewMaxHeight = 136.dp

private const val PREVIEW_SCALE = 0.86f

@Composable
private fun ArtifactDocumentCard(item: ArtifactInfo, onOpen: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val interaction = remember { MutableInteractionSource() }
    CopyPathMenu(
        path = item.path,
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = PageInset)
                .padding(bottom = ZetaSpacing.Md),
    ) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .cardSurface()
                    .clickable(
                        interactionSource = interaction,
                        indication = LocalIndication.current,
                        role = Role.Button,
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
                    else -> null
                }
            Row(
                modifier = Modifier.fillMaxWidth().padding(CardRowPadding),
                horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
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
                    overflow = TextOverflow.Ellipsis,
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
                    .padding(start = 18.dp, end = 18.dp, top = ZetaSpacing.Lg),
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
                    role = Role.Button,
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
            Modifier.fillMaxWidth()
                .padding(horizontal = PageInset + 16.dp)
                .padding(top = ZetaSpacing.Xs),
        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
    ) {
        SmallNote(Strings.chatArtifactsOther())
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
            verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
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
    // 音视频和压缩包点开是应用内预览，其余的先问要不要下载
    val downloads = classifyFileClickAction(file.kind, file.size) is FileOpenAction.ConfirmDownload
    LabelPill(
        text = file.name,
        overflow = TextOverflow.MiddleEllipsis,
        onClick = if (hasPath) onDownload else null,
        onClickLabel =
            if (downloads) Strings.fileDownloadAction() else Strings.filePreviewOpenAction(),
        trailing = {
            Text(
                text = formatBytes(file.size),
                style = MiuixTheme.textStyles.footnote1,
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (hasPath) {
                Icon(
                    imageVector =
                        if (downloads) MiuixSymbolIcons.Download else fileIconFor(file.name),
                    contentDescription = if (downloads) Strings.fileDownloadAction() else null,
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

/** [lines] 是纯文字按行切分的列表；Markdown 用 [content] 整篇交给渲染器。 */
private class LoadedDocument(
    val content: ArtifactContent,
    val lines: List<String>,
    val fromRemoteFile: Boolean = false,
)

private fun loadDocument(
    read: (String) -> ArtifactContent?,
    name: String,
): PreviewState<LoadedDocument> {
    val content =
        runCatching { read(name) }.getOrNull()
            ?: return PreviewState.Failed(Strings.chatArtifactLoadFailed())
    val lines = if (content.kind == ArtifactKind.MARKDOWN) emptyList() else content.content.lines()
    return PreviewState.Ready(LoadedDocument(content, lines))
}

private fun loadRemoteDocument(
    hub: com.dzshzx.zeta.core.hub.HubBridge?,
    target: RemoteDocumentTarget,
): PreviewState<LoadedDocument> {
    target.localFile
        ?.takeIf { it.isFile }
        ?.let { local ->
            val read = readFileTextBounded(local)
            if (read.binary) return PreviewState.Failed(Strings.filePreviewNotText())
            return readyRemote(target, read.text, read.truncated, read.totalBytes)
        }
    val files = hub?.files ?: return previewLoadFailed()
    val remote =
        files.read(target.backend, target.path, HubFileOps.DEFAULT_TEXT_READ_BYTES).getOrElse {
            return previewLoadFailed(it)
        }
    if (remote.isBinary) return PreviewState.NotText(remote.size)
    return readyRemote(
        target,
        remote.text,
        remote.truncated,
        if (remote.size > 0L) remote.size else target.size,
    )
}

private fun readyRemote(
    target: RemoteDocumentTarget,
    text: String,
    truncated: Boolean,
    size: Long,
): PreviewState.Ready<LoadedDocument> {
    val markdown = target.kind == ArtifactKind.MARKDOWN
    val content =
        ArtifactContent(
            name = target.title,
            path = target.path,
            content = text,
            truncated = truncated,
            size = size,
            kind = if (markdown) ArtifactKind.MARKDOWN else ArtifactKind.TEXT,
        )
    val lines = if (markdown && target.highlightLines == null) emptyList() else text.lines()
    return PreviewState.Ready(LoadedDocument(content, lines, fromRemoteFile = true))
}

@Composable
internal fun ArtifactDocumentPage(
    item: ArtifactInfo,
    read: (String) -> ArtifactContent?,
    onBack: () -> Unit,
) {
    val load = rememberPreviewLoad(item.name, item.updatedAt) { loadDocument(read, item.name) }
    val docPath = item.path.ifEmpty { load.ready?.content?.path.orEmpty() }
    val defaultMime =
        if (item.kind == ArtifactKind.MARKDOWN) "text/markdown"
        else FileExport.normalizeMimeType(null, item.name)
    ArtifactDocumentPageContent(
        title = item.name,
        docPath = docPath,
        defaultMime = defaultMime,
        load = load,
        onBack = onBack,
    )
}

@Composable
internal fun ArtifactDocumentPage(
    target: RemoteDocumentTarget,
    onBack: () -> Unit,
) {
    val hub = LocalHubBridge.current
    // 行号只管高亮：同一份文件换个行号打开，不重新取内容
    val source = target.copy(startLine = null, endLine = null)
    val load = rememberPreviewLoad(source, hub) { loadRemoteDocument(hub, target) }
    if (load.handedOverAsDownload(target.path, target.title, target.mime, onBack)) return
    val defaultMime =
        target.mime.ifBlank {
            if (target.kind == ArtifactKind.MARKDOWN) "text/markdown" else "text/plain"
        }
    ArtifactDocumentPageContent(
        title = target.title.ifBlank { Strings.filePreviewFallbackTitle() },
        docPath = target.path,
        defaultMime = defaultMime,
        load = load,
        highlightLines = target.highlightLines,
        localFile = target.localFile,
        onBack = onBack,
    )
}

@Composable
private fun ArtifactDocumentPageContent(
    title: String,
    docPath: String,
    defaultMime: String,
    load: PreviewLoad<LoadedDocument>,
    highlightLines: IntRange? = null,
    localFile: File? = null,
    onBack: () -> Unit,
) {
    val backend = LocalBackend.current
    val exporter =
        rememberOptionalFileExporter()?.takeUnless {
            docPath.isEmpty() && localFile == null && load.ready?.content?.truncated == true
        }
    val ready = load.ready
    val wrapLines = rememberWrapLines()
    val setWrapLines = rememberSetWrapLines()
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
        PreviewLoadBody(load, scope.contentPadding) { document ->
            ArtifactDocumentBody(
                document = document,
                scope = scope,
                wrapLines = wrapLines,
                listState = listState,
                horizontalScrollState = horizontalScrollState,
                languageHint = docPath.ifBlank { title },
                highlightLines = highlightLines,
            )
        }
    }
}

@Composable
private fun ArtifactDocumentBody(
    document: LoadedDocument,
    scope: MiuixPageContentScope,
    wrapLines: Boolean,
    listState: LazyListState,
    horizontalScrollState: ScrollState,
    languageHint: String,
    highlightLines: IntRange?,
) {
    val padding = documentPadding(scope.contentPadding)
    val truncated =
        if (!document.content.truncated) null
        else if (document.fromRemoteFile)
            Strings.fileReadTruncated(formatBytes(document.content.size))
        else Strings.chatArtifactTruncated(formatBytes(document.content.size))
    if (document.content.kind == ArtifactKind.MARKDOWN && highlightLines == null) {
        val outerBase = LocalFileLinkBase.current
        val docDir =
            remember(document.content.path, outerBase.cwd) {
                val p = document.content.path.replace('\\', '/')
                val slash = p.lastIndexOf('/')
                if (slash > 0) p.substring(0, slash) else outerBase.cwd
            }
        val mdBase = remember(docDir, outerBase.home) { FileLinkBase(docDir, outerBase.home) }
        val body =
            remember(document.content.content, truncated) {
                // 解析器只认 \n：带 \r 的代码围栏收不了口，后面全文都会被当成代码
                val text = document.content.content.replace("\r\n", "\n")
                if (truncated == null) text else "$text\n\n---\n\n*$truncated*"
            }
        CompositionLocalProvider(
            LocalArtifactImageVersions provides document.content.imageVersions,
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
        if (document.lines.isNotEmpty() || document.content.content.isEmpty()) {
            document.lines
        } else {
            remember(document.content.content) { document.content.content.lines() }
        }
    val resolvedLanguageHint =
        if (
            document.content.kind == ArtifactKind.MARKDOWN &&
                inferCodeLanguage(languageHint) == null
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
    val noWrapLayout = rememberNoWrapLayout(lines = lines, style = mono, wrapLines = wrapLines)

    var viewportHeightPx by remember { mutableIntStateOf(0) }
    // 只在打开时跳一次：旋转屏幕或切换折行会改变高度，不能把滚走的用户拉回来
    LaunchedEffect(highlightLines, lines) {
        val targetLine = highlightLines?.first ?: return@LaunchedEffect
        if (lines.isEmpty()) return@LaunchedEffect
        val height = snapshotFlow { viewportHeightPx }.first { it > 0 }
        val index = (targetLine - 1).coerceIn(0, lines.lastIndex)
        listState.scrollToItem(index = index, scrollOffset = -(height / 3))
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
                    itemsIndexed(
                        highlighted,
                        key = { idx, _ -> idx },
                        contentType = { _, _ -> "artifact_code_line" },
                    ) { idx, annotatedLine ->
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
                            DisableTextSelection {
                                Text(
                                    text = lineNo.toString(),
                                    style = mono,
                                    color =
                                        if (isTarget) colors.primary
                                        else colors.onBackgroundVariant,
                                    textAlign = TextAlign.End,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier =
                                        Modifier.width(gutterWidth)
                                            .drawBehind {
                                                val stroke = ZetaStroke.Hairline.dp.toPx()
                                                val x = size.width - stroke
                                                drawLine(
                                                    color = dividerColor,
                                                    start = Offset(x, 0f),
                                                    end = Offset(x, size.height),
                                                    strokeWidth = stroke,
                                                )
                                            }
                                            .padding(end = ZetaSpacing.Sm),
                                )
                            }
                            if (wrapLines) {
                                SelectableText(
                                    text = annotatedLine,
                                    style = mono,
                                    color = colors.onBackground,
                                    softWrap = true,
                                    modifier =
                                        Modifier.weight(1f)
                                            .padding(
                                                start = ZetaSpacing.SmPlus,
                                                end = ZetaSpacing.Sm,
                                            ),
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
                                        softWrap =
                                            noWrapLayout.hasOverflow &&
                                                estimateVisualColumns(annotatedLine.text) >
                                                    noWrapLayout.maxColumns,
                                        modifier =
                                            Modifier.width(noWrapLayout.width)
                                                .padding(
                                                    start = ZetaSpacing.SmPlus,
                                                    end = ZetaSpacing.Md,
                                                ),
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
                                        .padding(
                                            horizontal = ZetaSpacing.Lg,
                                            vertical = ZetaSpacing.Md,
                                        ),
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
            Document(PaddingValues(vertical = ZetaSpacing.SmPlus))
        }
    }
}

/** 不折行时的排版：每行共用的宽度 [width]，超过 [maxColumns] 列的行仍然折行。 */
internal class NoWrapLayout(val width: Dp, val maxColumns: Int, val hasOverflow: Boolean)

/** Compose 的固定宽度到 262143 px 会直接抛异常，留足余量。 */
internal const val MAX_NO_WRAP_WIDTH_PX = 100_000

@Composable
internal fun rememberNoWrapLayout(
    lines: List<String>,
    style: androidx.compose.ui.text.TextStyle,
    wrapLines: Boolean,
): NoWrapLayout {
    val density = LocalDensity.current
    val textMeasurer = rememberTextMeasurer()
    return remember(lines, style, density, wrapLines) {
        if (wrapLines || lines.isEmpty()) {
            NoWrapLayout(0.dp, Int.MAX_VALUE, hasOverflow = false)
        } else {
            val charWidthPx =
                textMeasurer.measure("M", style = style, maxLines = 1).size.width.coerceAtLeast(1)
            // 压缩过的代码一行能有几十万字，超过的行按最大宽度折行，也不拿去量
            val maxColumns = (MAX_NO_WRAP_WIDTH_PX / (charWidthPx * 1.1f)).toInt()
            var widest = ""
            var widestCols = -1
            var longest = ""
            var hasOverflow = false
            for (line in lines) {
                val cols = estimateVisualColumns(line)
                if (cols > maxColumns) {
                    hasOverflow = true
                    continue
                }
                if (cols > widestCols) {
                    widestCols = cols
                    widest = line
                }
                if (line.length > longest.length) {
                    longest = line
                }
            }
            val measuredPx =
                setOf(widest, longest).maxOf {
                    textMeasurer
                        .measure(it, style = style, softWrap = false, maxLines = 1)
                        .size
                        .width
                }
            val estimatedPx = (widestCols.coerceAtLeast(0) * charWidthPx * 1.05f).toInt()
            val maxPx =
                if (hasOverflow) MAX_NO_WRAP_WIDTH_PX
                else maxOf(estimatedPx, measuredPx).coerceAtMost(MAX_NO_WRAP_WIDTH_PX)
            NoWrapLayout(with(density) { maxPx.toDp() } + 32.dp, maxColumns, hasOverflow)
        }
    }
}

internal fun estimateVisualColumns(line: String, maxChars: Int = line.length): Int {
    val limit = minOf(line.length, maxChars)
    var cols = 0
    for (i in 0 until limit) {
        val ch = line[i]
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
        ZetaCard(modifier = Modifier.fillMaxSize()) { content() }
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
