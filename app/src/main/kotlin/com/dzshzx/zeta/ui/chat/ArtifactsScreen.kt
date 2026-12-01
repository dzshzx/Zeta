package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHub
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.GroupFrame
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixTopBarStyle
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.InfiniteProgressIndicator
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.icon.MiuixIcons
import top.yukonga.miuix.kmp.icon.extended.File
import top.yukonga.miuix.kmp.icon.extended.Notes
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 会话产物页（Antigravity 对话写进会话目录的文件），从聊天页「更多」菜单打开。图片排成两列的缩略图，点开用聊天里看图的那一页； 文档和文字各占一行，点开是另一页，按 Markdown
 * 或等宽文字显示；认不出的文件只列名字。
 */
@Composable
fun ArtifactsScreen(hub: ConversationHub, conversationKey: String, onBack: () -> Unit) {
    val conversation = hub.liveConversations.firstOrNull { it.key == conversationKey }
    CompositionLocalProvider(
        LocalHub provides hub,
        LocalBackend provides (conversation?.backend ?: Backends.LOCAL),
    ) {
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
                PreferenceGroup {
                    item { BasicComponent(title = Strings.chatArtifactsEmpty(), enabled = false) }
                }
            }
        }
        if (groups.images.isNotEmpty()) {
            item(key = "images") {
                GroupFrame(title = Strings.chatArtifactsImages(), footer = null) {
                    ArtifactImageGrid(groups.images, onOpen = { viewingImage = it })
                }
            }
        }
        if (groups.documents.isNotEmpty()) {
            item(key = "documents") {
                PreferenceGroup(title = Strings.chatArtifactsDocuments()) {
                    groups.documents.forEach { doc ->
                        item(key = doc.name) {
                            ArrowPreference(
                                title = doc.name,
                                summary = documentSummary(doc),
                                startAction = { SettingsIcon(MiuixIcons.Notes) },
                                endActions = { PreferenceValue(formatBytes(doc.size)) },
                                onClick = { openDocument = doc },
                            )
                        }
                    }
                }
            }
        }
        if (groups.others.isNotEmpty()) {
            item(key = "others") {
                PreferenceGroup(
                    title = Strings.chatArtifactsOther(),
                    footer = Strings.chatArtifactNoPreview(),
                ) {
                    groups.others.forEach { file ->
                        item(key = file.name) {
                            BasicComponent(
                                title = file.name,
                                summary = artifactMeta(file),
                                startAction = { SettingsIcon(MiuixIcons.File, enabled = false) },
                            )
                        }
                    }
                }
            }
        }
    }

    viewingImage?.let { start ->
        ImageViewer(groups.images.map { it.ref }, start) { viewingImage = null }
    }
    SlideInPage(openDocument, onBack = { openDocument = null }) { doc ->
        ArtifactDocumentPage(doc, read, onBack = { openDocument = null })
    }
}

@Immutable private class ArtifactImage(val info: ArtifactInfo, val ref: ImageRef)

@Immutable
private class ArtifactGroups(
    val images: List<ArtifactImage>,
    val documents: List<ArtifactInfo>,
    val others: List<ArtifactInfo>,
)

/** 按怎么看分三组：能取到图的图片、能读成文字的、其余（认不出的文件，和没带位置的图片）。组内保持核心给的顺序。 */
private fun groupArtifacts(
    artifacts: List<ArtifactInfo>,
    imageOf: (ArtifactInfo) -> ImageRef?,
): ArtifactGroups {
    val images = ArrayList<ArtifactImage>()
    val documents = ArrayList<ArtifactInfo>()
    val others = ArrayList<ArtifactInfo>()
    for (item in artifacts) {
        val ref = if (item.kind == ArtifactKind.IMAGE) imageOf(item) else null
        when {
            ref != null -> images += ArtifactImage(item, ref)
            item.kind == ArtifactKind.MARKDOWN || item.kind == ArtifactKind.TEXT ->
                documents += item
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

/** 文档一行的说明：Antigravity 写的摘要（只留开头一段）在上，改动时间在下。 */
private fun documentSummary(item: ArtifactInfo): String {
    val summary = item.summary.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() }
    val time = artifactMeta(item).substringAfter(" · ", "")
    return listOfNotNull(summary?.let(::clipSummary), time.ifEmpty { null }).joinToString("\n")
}

private const val SUMMARY_MAX = 80

private fun clipSummary(text: String): String =
    if (text.length <= SUMMARY_MAX) text else text.take(SUMMARY_MAX).trimEnd() + "…"

/** 图片产物的缩略图，两列。 */
@Composable
private fun ArtifactImageGrid(images: List<ArtifactImage>, onOpen: (Int) -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        images.indices.chunked(2).forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                row.forEach { index ->
                    ArtifactImageTile(
                        image = images[index],
                        onOpen = { onOpen(index) },
                        modifier = Modifier.weight(1f),
                    )
                }
                if (row.size == 1) Spacer(Modifier.weight(1f))
            }
        }
    }
}

/** 一张图片产物：上面是裁成 4:3 的缩略图（竖长的图露出顶上那一段），下面是文件名和大小、时间。 */
@Composable
private fun ArtifactImageTile(image: ArtifactImage, onOpen: () -> Unit, modifier: Modifier) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val loaded = rememberChatImage(image.ref)
    Card(modifier = modifier.clickable(onClick = onOpen)) {
        Box(
            modifier =
                Modifier.fillMaxWidth()
                    .aspectRatio(4f / 3f)
                    .background(colors.onBackground.copy(alpha = 0.06f)),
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
        }
        Column(Modifier.padding(horizontal = 12.dp, vertical = 10.dp)) {
            Text(
                text = image.info.name,
                style = styles.body2,
                color = colors.onSurface,
                maxLines = 1,
                overflow = TextOverflow.MiddleEllipsis,
            )
            Text(
                text = artifactMeta(image.info),
                style = styles.footnote1,
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
            )
        }
    }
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
private fun ArtifactDocumentPage(
    item: ArtifactInfo,
    read: (String) -> ArtifactContent?,
    onBack: () -> Unit,
) {
    val state by
        produceState<DocumentState>(DocumentState.Loading, item.name, item.updatedAt) {
            value = withContext(Dispatchers.IO) { loadDocument(read, item.name) }
        }
    MiuixPageScaffold(
        title = item.name,
        onBack = onBack,
        topBarStyle = MiuixTopBarStyle.Small,
    ) { scope ->
        when (val current = state) {
            DocumentState.Loading ->
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    InfiniteProgressIndicator(size = 24.dp)
                }
            DocumentState.Failed ->
                Box(Modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
                    Text(
                        text = Strings.chatArtifactLoadFailed(),
                        style = MiuixTheme.textStyles.body2,
                        color = MiuixTheme.colorScheme.onBackgroundVariant,
                    )
                }
            is DocumentState.Ready -> ArtifactDocumentBody(current, scope)
        }
    }
}

@Composable
private fun ArtifactDocumentBody(state: DocumentState.Ready, scope: MiuixPageContentScope) {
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
            modifier = Modifier.miuixPageScroll(scope),
            contentPadding = padding,
        )
        return
    }
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    LazyColumn(modifier = Modifier.miuixPageScroll(scope), contentPadding = padding) {
        itemsIndexed(state.lines) { _, chunk ->
            Text(
                text = chunk,
                style = styles.footnote1.copy(fontFamily = MonoFont),
                color = colors.onBackground,
            )
        }
        if (truncated != null) {
            item(key = "truncated") {
                Text(
                    text = truncated,
                    style = styles.footnote1,
                    color = colors.onBackgroundVariant,
                    modifier = Modifier.padding(top = 12.dp),
                )
            }
        }
    }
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
