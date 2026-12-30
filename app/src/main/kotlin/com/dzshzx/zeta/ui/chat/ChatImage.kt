package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.ImageOriginal
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.RemoteImage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.Thumbnail
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.fileIconFor
import com.dzshzx.zeta.ui.components.rememberAutoLoadRemoteImages
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 图片的载入结果：bitmap 为 null 表示取不到。 */
internal class Loaded(val bitmap: ImageBitmap?, val original: ImageOriginal?)

val ChatImageShape = RoundedCornerShape(ZetaCorner.Nested.dp)

val LocalBackend = staticCompositionLocalOf { "" }

data class ImageLoadContext(
    val conversation: Conversation? = null,
    val subagentId: String = "",
) {
    internal fun cacheKey(
        ref: ImageRef,
        backend: String,
        convId: String = conversation?.hubConvId.orEmpty(),
    ) = ImageStore.cacheKey(ref, backend, convId, subagentId, conversation?.key.orEmpty())
}

val LocalImageContext = staticCompositionLocalOf { ImageLoadContext() }

/**
 * 统一挂载一次会话渲染所需的三个只读渲染上下文：[LocalBackend]、[LocalImageContext]、[LocalToolDetailContext]。
 * 主对话页、产物页与子代理页均复用此入口，避免任一入口漏挂导致取图或工具详情回落默认值。
 */
@Composable
fun ProvideConversationRenderContext(
    backend: String,
    conversation: Conversation?,
    subagentId: String = "",
    content: @Composable () -> Unit,
) {
    val imageContext =
        remember(conversation, subagentId) { ImageLoadContext(conversation, subagentId) }
    val toolContext =
        remember(conversation, subagentId) { ToolDetailContext(conversation, subagentId) }
    CompositionLocalProvider(
        LocalBackend provides backend,
        LocalImageContext provides imageContext,
        LocalToolDetailContext provides toolContext,
        content = content,
    )
}

@Composable
internal fun rememberChatImage(
    ref: ImageRef,
    cropPx: Int = 0,
    keepOriginal: Boolean = false,
): Loaded? {
    val bridge = LocalHubBridge.current
    val backend = LocalBackend.current
    val imageContext = LocalImageContext.current
    val convId = imageContext.conversation?.hubConvId.orEmpty()
    val cacheKey = imageContext.cacheKey(ref, backend, convId)
    fun loaded(picture: ImageStore.Picture?) =
        Loaded(picture?.bitmap, if (keepOriginal) picture?.original else null)
    return key(cacheKey, cropPx, keepOriginal) {
        produceState(initialValue = ImageStore.cached(cacheKey, cropPx)?.let(::loaded)) {
                if (value == null) {
                    value =
                        loaded(
                            ImageStore.load(
                                bridge,
                                ref,
                                backend,
                                convId,
                                imageContext.subagentId,
                                imageContext.conversation?.key.orEmpty(),
                                cropPx,
                            ),
                        )
                }
            }
            .value
    }
}

@Composable
fun waitsForTap(ref: ImageRef): Boolean {
    if (ref !is RemoteImage) return false
    val autoLoad = rememberAutoLoadRemoteImages()
    return !autoLoad &&
        !ImageStore.isAllowed(ref) &&
        ImageStore.cached(ImageStore.cacheKey(ref, LocalBackend.current)) == null
}

@Composable
fun RemoteImagePrompt(ref: RemoteImage, modifier: Modifier = Modifier) {
    ActionPill(
        text = Strings.chatLoadImage(ref.url.substringAfter("://").substringBefore('/')),
        onClick = { ImageStore.allow(ref) },
        modifier = modifier,
        icon = MiuixSymbolIcons.Image,
    )
}

internal fun thumbnailRefFor(ref: ImageRef, sizePx: Int): ImageRef {
    if (sizePx <= 0) return ref
    val maxEdge = maxOf(sizePx * 3, 512)
    return if (ref is FileImage && ref.minEdge == 0 && ref.maxEdge == 0) {
        ref.copy(minEdge = sizePx, maxEdge = maxEdge)
    } else {
        ref
    }
}

/** 取 [ref] 那张图画成 [Thumbnail]（用户消息里的图、输入栏里从主机上取的附件），点一下看大图（或交由 [onOpen] 打开同组大图）。 */
@Composable
fun ChatThumbnail(
    ref: ImageRef,
    size: Dp,
    modifier: Modifier = Modifier,
    onOpen: (() -> Unit)? = null,
    onRemove: (() -> Unit)? = null,
) {
    val sizePx = with(LocalDensity.current) { size.roundToPx() }
    val thumbRef = remember(ref, sizePx) { thumbnailRefFor(ref, sizePx) }
    val loaded = rememberChatImage(thumbRef, cropPx = sizePx)
    var viewing by remember { mutableStateOf(false) }
    val bitmap = loaded?.bitmap
    Thumbnail(
        image = bitmap,
        contentDescription = Strings.chatImage(),
        size = size,
        modifier = modifier,
        failed = loaded != null && bitmap == null,
        onClick = if (bitmap != null) (onOpen ?: { viewing = true }) else null,
        onRemove = onRemove,
    )
    if (viewing) ImageViewer(listOf(ref), 0) { viewing = false }
}

@Composable
fun ChatImage(ref: ImageRef, modifier: Modifier = Modifier) {
    if (ref is RemoteImage && waitsForTap(ref)) {
        RemoteImagePrompt(ref, modifier)
        return
    }
    val loaded = rememberChatImage(ref)
    var viewing by remember { mutableStateOf(false) }
    val bitmap = loaded?.bitmap
    when {
        bitmap != null -> {
            val ratio = bitmap.width.toFloat() / bitmap.height.coerceAtLeast(1)
            Image(
                bitmap = bitmap,
                contentDescription = Strings.chatImage(),
                contentScale = ContentScale.Fit,
                modifier =
                    modifier
                        .then(
                            if (ratio >= 0.8f) Modifier.fillMaxWidth().aspectRatio(ratio)
                            else Modifier.height(340.dp).aspectRatio(ratio),
                        )
                        .clip(ChatImageShape)
                        .clickable(role = Role.Button, onClickLabel = Strings.chatImage()) {
                            viewing = true
                        },
            )
        }
        loaded == null -> ImageLoading(modifier.fillMaxWidth().height(120.dp))
        else -> ImageUnavailable(ref, modifier)
    }
    if (viewing) ImageViewer(listOf(ref), 0) { viewing = false }
}

@Composable
fun ImageLoading(modifier: Modifier) {
    Box(
        modifier
            .clip(ChatImageShape)
            .background(MiuixTheme.colorScheme.onBackground.copy(alpha = 0.05f)),
    )
}

@Composable
fun ImageUnavailable(ref: ImageRef, modifier: Modifier = Modifier) {
    LabelPill(
        text =
            (ref as? FileImage)?.let {
                Strings.chatImageUnavailableFile(it.path.substringAfterLast('/'))
            } ?: Strings.chatImageUnavailable(),
        modifier = modifier,
        icon = ZetaIcons.ImageOff,
    )
}

/** 附件文件的小标签：图标加文件名。[iconName] 为用于判断图标的原始文件名，默认与展示文字 [name] 相同。 */
@Composable
fun FileChip(
    name: String,
    modifier: Modifier = Modifier,
    folder: Boolean = false,
    iconName: String = name,
    onClick: (() -> Unit)? = null,
    onClickLabel: String? = null,
    trailing: (@Composable () -> Unit)? = null,
) {
    LabelPill(
        text = name,
        modifier = modifier,
        icon = if (folder) MiuixSymbolIcons.Folder else fileIconFor(iconName),
        overflow = TextOverflow.MiddleEllipsis,
        onClick = onClick,
        onClickLabel = onClickLabel,
        trailing = trailing?.let { { it() } },
    )
}
