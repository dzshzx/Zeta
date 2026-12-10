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
import androidx.compose.runtime.saveable.rememberSaveable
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
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.SessionImage
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.BlurInteractionTracker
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
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.invalidateBackdropOnLayoutChange
import com.dzshzx.zeta.ui.components.miuix.layoutGeometryFingerprint
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.miuix.rememberCopiedFeedback
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.components.miuix.rememberStaticBlurFrozen
import com.dzshzx.zeta.ui.components.miuix.trackBlurInteraction
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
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

/**
 * 对话产物页（Antigravity 对话写进会话目录的文件），从聊天页「更多」菜单打开。页面不分组、不列图标行，直接露出内容：图片是一排能横着滑的大图，
 * 点开用聊天里看图的那一页；文档和文字各是一张卡片，上面是正文开头的样子，点开是另一页；认不出的文件缩成末尾的一排小标签。
 */
@Composable
fun ArtifactsScreen(conversationKey: String, onBack: () -> Unit) {
    val conversations = LocalConversations.current
    val conversation = conversations.liveConversations.firstOrNull { it.key == conversationKey }
    CompositionLocalProvider(LocalBackend provides (conversation?.backend ?: Backends.LOCAL)) {
        ArtifactsPage(
            artifacts = conversation?.artifacts.orEmpty(),
            read = { name -> conversation?.readArtifact(name) },
            onBack = onBack,
        )
    }
}

/** [ArtifactsScreen] 的页面本身：[read] 取一份产物的正文（在后台线程上调），[imageOf] 给出图片产物从哪里取。 */
@Composable
internal fun ArtifactsPage(
    artifacts: List<ArtifactInfo>,
    read: (String) -> ArtifactContent?,
    onBack: () -> Unit,
    imageOf: (ArtifactInfo) -> ImageRef? = { it.image },
) {
    val groups = remember(artifacts, imageOf) { groupArtifacts(artifacts, imageOf) }
    var viewingImage by remember { mutableStateOf<Int?>(null) }
    var openDocument by remember { mutableStateOf<ArtifactInfo?>(null) }

    MiuixPage(title = Strings.chatArtifactsTitle(), onBack = onBack) {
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
            ArtifactDocumentCard(doc, onOpen = { openDocument = doc })
        }
        if (groups.others.isNotEmpty()) {
            item(key = "others") { ArtifactOtherFiles(groups.others) }
        }
    }

    viewingImage?.let { start ->
        ImageViewer(groups.images.map { it.ref }, start) { viewingImage = null }
    }
    SlideInPage(openDocument, onBack = { openDocument = null }) { doc ->
        ArtifactDocumentPage(doc, read, onBack = { openDocument = null })
    }
}

@Immutable internal class ArtifactImage(val info: ArtifactInfo, val ref: ImageRef)

@Immutable
internal class ArtifactGroups(
    val images: List<ArtifactImage>,
    val documents: List<ArtifactInfo>,
    val others: List<ArtifactInfo>,
)

/** 按核心给的 [ArtifactInfo.group] 分块，组内保持核心给的顺序；认不出的分组、取不到图的图片放进其余。 */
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

/** 「大小 · 改动时间」；时间认不出时只有大小。 */
private fun artifactMeta(item: ArtifactInfo): String {
    val time = runCatching {
        ArtifactClock.format(Instant.parse(item.updatedAt).atZone(ZoneId.systemDefault()))
    }
        .getOrNull()
    return listOfNotNull(formatBytes(item.size), time).joinToString(" · ")
}

/** 页面两侧的留白，和设置页的卡片对齐。 */
private val PageInset = 12.dp

/** 图片卡片的高；宽按图的比例定，限在 [ImageMinRatio]、[ImageMaxRatio] 之间，超出的裁掉（竖长的图露出顶上那一段）。 */
private val ImageCardHeight = 232.dp
private const val ImageMinRatio = 0.62f
private const val ImageMaxRatio = 1.5f
private const val ThumbnailMaxAspect = 3

/** 图还没取到时卡片先按这个比例占位。 */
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

/** 图片产物：一排能横着滑的大图卡片；只有一张时铺满整行。卡片里画的是按格子短边要求的缩略图，点开看大图时才取原图。 */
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

/** 一张图片产物：整张卡片就是图，文件名和大小压在底下一条由透明渐到深色的带子上；长按可复制路径。 */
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
                    // 图还没出来时的占位底，和缩略图的淡底同色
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
                    fontWeight = FontWeight.Medium,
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

/** 图片卡片底下那条带子最深处的颜色：深浅两套主题下都压得住白字。 */
private val ImageScrim = Color.Black.copy(alpha = 0.62f)

/** 文档卡片里正文预览最高多少；再长的裁掉，底下渐隐到卡片的底色。 */
private val PreviewMaxHeight = 136.dp

/** 预览里的字按这个比例缩小：像一页纸的缩略图，同样的高度里多露出几行。 */
private const val PREVIEW_SCALE = 0.86f

/** 一份文档产物的卡片：上面是正文开头的样子（Markdown 照回答的样式排，别的文字用等宽字），下面一行小字是文件名、大小和改动时间；长按可复制路径。 */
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
            Row(
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = item.name,
                    style = styles.footnote1,
                    fontWeight = FontWeight.Medium,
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

/**
 * 文档卡片上半截的正文预览：按 [PREVIEW_SCALE] 缩小了排，超过 [PreviewMaxHeight] 的裁掉并渐隐到
 * [fade]；里面的链接、代码块都点不到，点哪里都是打开这份文档。
 */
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
                if (item.kind == ArtifactKind.MARKDOWN) {
                    StaticMarkdown(content = item.preview, tone = MarkdownTone.Answer)
                } else {
                    Text(
                        text = item.preview,
                        style = MiuixTheme.textStyles.footnote1.copy(fontFamily = MonoFont),
                        color = MiuixTheme.colorScheme.onSurface,
                    )
                }
            }
        }
        // 盖住预览的一层：挡掉里面链接与代码块的点击，点预览区照样打开整份文档，正文超出时在底下渐隐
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

/** 不能在这里看的文件（不是图片也不是文字）：一行说明，下面一排只写文件名和大小的小标签。 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ArtifactOtherFiles(files: List<ArtifactInfo>) {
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
            files.forEach { file -> ArtifactOtherChip(file) }
        }
    }
}

/** 不可预览产物的小标签：有路径时点按或长按复制完整路径，末尾小图标短暂变为对勾反馈。 */
@Composable
private fun ArtifactOtherChip(file: ArtifactInfo) {
    val context = LocalContext.current
    val hasPath = file.path.isNotBlank()
    val (copied, markCopied) = rememberCopiedFeedback(file.path)
    CopyPathMenu(path = file.path) {
        ArtifactOtherChipRow(
            file = file,
            hasPath = hasPath,
            copied = copied,
            onCopy = {
                copyText(context, "path", file.path)
                markCopied()
            },
        )
    }
}

@Composable
private fun ArtifactOtherChipRow(
    file: ArtifactInfo,
    hasPath: Boolean,
    copied: Boolean,
    onCopy: () -> Unit,
) {
    LabelPill(
        text = file.name,
        overflow = TextOverflow.MiddleEllipsis,
        onClick = if (hasPath) onCopy else null,
        onClickLabel = Strings.chatCopyFilePath(),
        trailing = {
            Text(
                text = formatBytes(file.size),
                style = MiuixTheme.textStyles.footnote1,
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                maxLines = 1,
            )
            if (hasPath) CopyStatusIcon(copied)
        },
    )
}

@Composable
private fun CopyStatusIcon(copied: Boolean) {
    val colors = MiuixTheme.colorScheme
    Icon(
        imageVector = if (copied) MiuixSymbolIcons.Ok else MiuixSymbolIcons.Copy,
        contentDescription =
            if (copied) Strings.chatFilePathCopied() else Strings.chatCopyFilePath(),
        modifier = Modifier.size(13.dp),
        tint = if (copied) colors.primary else colors.onSurfaceVariantSummary,
    )
}

private sealed interface DocumentState {
    data object Loading : DocumentState

    data object Failed : DocumentState

    /** [lines] 是纯文字时按块切好的正文；Markdown 用 [content] 整篇交给渲染器。 */
    class Ready(val content: ArtifactContent, val lines: List<String>) : DocumentState
}

/** 纯文字每块多少行：一块是列表里的一项，只排进了视口的那几块。 */
private const val TEXT_CHUNK_LINES = 40

private fun loadDocument(read: (String) -> ArtifactContent?, name: String): DocumentState {
    val content = runCatching { read(name) }.getOrNull() ?: return DocumentState.Failed
    val lines =
        if (content.kind == ArtifactKind.MARKDOWN) emptyList()
        else content.content.lines().chunked(TEXT_CHUNK_LINES) { it.joinToString("\n") }
    return DocumentState.Ready(content, lines)
}

/** 一份文档产物：Markdown 按回答的样式渲染，别的文字用等宽字；都按视口惰性排版，长文不卡页面。 */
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
    val ready = state as? DocumentState.Ready
    val docPath = item.path.ifEmpty { ready?.content?.path.orEmpty() }
    var wrapLines by
        rememberSaveable(item.name, item.kind) {
            mutableStateOf(item.kind != ArtifactKind.MARKDOWN)
        }
    val listState = rememberLazyListState()
    val verticalScrollState = rememberScrollState()
    val horizontalScrollState = rememberScrollState()
    val pageBackdrop = rememberPageBackdrop()
    val interaction = remember { BlurInteractionTracker() }
    val usesLazyList = ready?.content?.kind == ArtifactKind.MARKDOWN || wrapLines
    val blurFrozen =
        rememberArtifactDocumentBlurFrozen(
            backdrop = pageBackdrop,
            interaction = interaction,
            state = state,
            wrapLines = wrapLines,
            usesLazyList = usesLazyList,
            listState = listState,
            verticalScrollState = verticalScrollState,
            horizontalScrollState = horizontalScrollState,
        )
    val scrolled by
        remember(ready, wrapLines, listState, verticalScrollState) {
            derivedStateOf {
                when {
                    ready == null -> false
                    ready.content.kind == ArtifactKind.MARKDOWN || wrapLines ->
                        listState.canScrollBackward
                    else -> verticalScrollState.value > 0
                }
            }
        }
    MiuixPageScaffold(
        title = item.name,
        modifier = Modifier.trackBlurInteraction(interaction),
        onBack = onBack,
        isContentScrolled = scrolled,
        pageBackdrop = pageBackdrop,
        blurFrozen = blurFrozen,
        actions = {
            ArtifactDocumentTopBarMenu(
                content = ready?.content?.content,
                docPath = docPath,
                wrapLines = wrapLines,
                onToggleWrap = { wrapLines = !wrapLines },
            )
        },
    ) { scope ->
        when (val current = state) {
            DocumentState.Loading ->
                LoadingPlaceholder(Modifier.padding(scope.contentPadding), fill = true)
            DocumentState.Failed ->
                PageMessage(
                    message = Strings.chatArtifactLoadFailed(),
                    modifier = Modifier.padding(scope.contentPadding),
                ) {
                    ButtonBar(
                        ButtonBarAction(Strings.commonRetry(), role = ButtonRole.Primary) {
                            retryKey += 1
                        },
                    )
                }
            is DocumentState.Ready ->
                ArtifactDocumentBody(
                    state = current,
                    scope = scope,
                    wrapLines = wrapLines,
                    listState = listState,
                    verticalScrollState = verticalScrollState,
                    horizontalScrollState = horizontalScrollState,
                    pageBackdrop = pageBackdrop,
                )
        }
    }
}

private data class ArtifactDocumentBlurKey(
    val windowFocused: Boolean,
    val state: DocumentState,
    val wrapLines: Boolean,
    val layoutFingerprint: Long,
    val scrollX: Int,
    val scrollY: Int,
)

@Composable
private fun rememberArtifactDocumentBlurFrozen(
    backdrop: PageLayerBackdrop?,
    interaction: BlurInteractionTracker,
    state: DocumentState,
    wrapLines: Boolean,
    usesLazyList: Boolean,
    listState: LazyListState,
    verticalScrollState: ScrollState,
    horizontalScrollState: ScrollState,
): Boolean {
    val windowFocused = LocalWindowInfo.current.isWindowFocused
    return rememberStaticBlurFrozen(
        backdrop = backdrop,
        interaction = interaction,
        blocked = {
            if (usesLazyList) listState.isScrollInProgress
            else verticalScrollState.isScrollInProgress || horizontalScrollState.isScrollInProgress
        },
        extraKey = {
            ArtifactDocumentBlurKey(
                windowFocused = windowFocused,
                state = state,
                wrapLines = wrapLines,
                layoutFingerprint =
                    if (usesLazyList) layoutGeometryFingerprint(listState.layoutInfo) else 0L,
                scrollX = if (usesLazyList) 0 else horizontalScrollState.value,
                scrollY = if (usesLazyList) 0 else verticalScrollState.value,
            )
        },
    )
}

@Composable
private fun ArtifactDocumentBody(
    state: DocumentState.Ready,
    scope: MiuixPageContentScope,
    wrapLines: Boolean,
    listState: LazyListState,
    verticalScrollState: ScrollState,
    horizontalScrollState: ScrollState,
    pageBackdrop: PageLayerBackdrop?,
) {
    val padding = documentPadding(scope.contentPadding)
    val truncated =
        if (state.content.truncated) Strings.chatArtifactTruncated(formatBytes(state.content.size))
        else null
    if (state.content.kind == ArtifactKind.MARKDOWN) {
        val body =
            remember(state.content.content, truncated) {
                if (truncated == null) state.content.content
                else "${state.content.content}\n\n---\n\n*$truncated*"
            }
        LazyStaticMarkdown(
            content = body,
            tone = MarkdownTone.Answer,
            modifier =
                Modifier.miuixPageScroll()
                    .invalidateBackdropOnLayoutChange(pageBackdrop, listState),
            contentPadding = padding,
            wrapCode = wrapLines,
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
        pageBackdrop = pageBackdrop,
    )
}

@Composable
private fun ArtifactPlainTextBody(
    lines: List<String>,
    truncated: String?,
    scope: MiuixPageContentScope,
    padding: PaddingValues,
    wrapLines: Boolean,
    listState: LazyListState,
    verticalScrollState: ScrollState,
    horizontalScrollState: ScrollState,
    pageBackdrop: PageLayerBackdrop?,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val mono = styles.footnote1.copy(fontFamily = MonoFont)
    if (wrapLines) {
        LazyColumn(
            state = listState,
            modifier =
                Modifier.miuixPageScroll()
                    .invalidateBackdropOnLayoutChange(pageBackdrop, listState),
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

/** 取消折行时的文档视口：保留页面边距与圆角卡片边界，内容在卡片内部横竖滚动，不超出屏幕边缘。 */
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

/** 文档产物详情页顶栏的「更多」菜单：按可用状态提供复制全文、复制路径与自动折行。 */
@Composable
private fun ArtifactDocumentTopBarMenu(
    content: String?,
    docPath: String,
    wrapLines: Boolean,
    onToggleWrap: () -> Unit,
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
        }
    }
    if (items.isNotEmpty()) TopBarMoreMenu(listOf(MenuEntry(items = items)))
}

/** 文档正文四周的留白：页面给的（让出顶栏和导航栏）之外，左右再各留 16dp、上下各留 14dp。 */
@Composable
private fun documentPadding(page: PaddingValues): PaddingValues {
    val direction = LocalLayoutDirection.current
    return PaddingValues(
        start = page.calculateStartPadding(direction) + 16.dp,
        top = page.calculateTopPadding() + 14.dp,
        end = page.calculateEndPadding(direction) + 16.dp,
        bottom = page.calculateBottomPadding() + 14.dp,
    )
}
