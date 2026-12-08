package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.RemoteImage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalAutoLoadRemoteImages
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalOptionalPlatform
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.Thumbnail
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.fileIconFor
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 图片的载入结果：bitmap 为 null 表示取不到。 */
class Loaded(val bitmap: ImageBitmap?)

/** 聊天里图片的圆角。 */
val ChatImageShape = SquircleShape(ZetaCorner.Nested)

/** 聊天页正显示的对话在哪台主机上（[Backends]）：会话记录、文件里的图片从那台取。由聊天页提供。 */
val LocalBackend = staticCompositionLocalOf { Backends.LOCAL }

/** 聊天页与子代理页提供给 [rememberChatImage] 的来源上下文：用于 `FileImage` 经中枢 `image` RPC 定位对话与子代理的 ReadFrom 回退。 */
data class ImageLoadContext(
    val conversation: Conversation? = null,
    val subagentId: String = "",
)

val LocalImageContext = staticCompositionLocalOf { ImageLoadContext() }

/** 取一张图：null 表示还在取。回答里写的图片文件缺失时由中枢统一回退到对话或子代理里的 ReadFrom 工具图。 */
@Composable
fun rememberChatImage(ref: ImageRef): Loaded? {
    val bridge = LocalHubBridge.current
    val platform = LocalOptionalPlatform.current
    val backend = LocalBackend.current
    val imageContext = LocalImageContext.current
    return produceState(
            initialValue = ImageStore.cached(ref, backend)?.let(::Loaded),
            ref.key,
            backend,
            imageContext,
        ) {
            if (value == null) {
                val convId = imageContext.conversation?.hubConvId.orEmpty()
                value =
                    Loaded(
                        ImageStore.load(
                            bridge = bridge,
                            platform = platform,
                            ref = ref,
                            backend = backend,
                            convId = convId,
                            subagentId = imageContext.subagentId,
                        ),
                    )
            }
        }
        .value
}

/** 网络图片要不要等用户点一下：访问图片地址会把你的 IP 暴露给对方服务器，默认先问。 */
@Composable
fun waitsForTap(ref: ImageRef): Boolean {
    if (ref !is RemoteImage) return false
    val autoLoad = LocalAutoLoadRemoteImages.current
    return !autoLoad &&
        !ImageStore.isAllowed(ref) &&
        ImageStore.cached(ref, LocalBackend.current) == null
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

/** 取 [ref] 那张图画成 [Thumbnail]（用户消息里的图、输入栏里从主机上取的附件），点一下看大图。 */
@Composable
fun ChatThumbnail(
    ref: ImageRef,
    size: Dp,
    modifier: Modifier = Modifier,
    onRemove: (() -> Unit)? = null,
) {
    val loaded = rememberChatImage(ref)
    var viewing by remember { mutableStateOf(false) }
    Thumbnail(
        image = loaded?.bitmap,
        contentDescription = Strings.chatImage(),
        size = size,
        modifier = modifier,
        failed = loaded != null && loaded.bitmap == null,
        onClick = { viewing = true },
        onRemove = onRemove,
    )
    if (viewing) ImageViewer(listOf(ref), 0) { viewing = false }
}

/** 按原比例铺开的图片（回答里、工具结果里）。很高的图限制高度，免得一张图占满几屏。 */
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
                        .clickable { viewing = true },
            )
        }
        loaded == null -> ImageLoading(modifier.fillMaxWidth().height(120.dp))
        else -> ImageUnavailable(ref, modifier)
    }
    if (viewing) ImageViewer(listOf(ref), 0) { viewing = false }
}

/** 还在取的图片：浅灰的占位块，大小由 [modifier] 定。 */
@Composable
fun ImageLoading(modifier: Modifier) {
    Box(
        modifier
            .clip(ChatImageShape)
            .background(MiuixTheme.colorScheme.onBackground.copy(alpha = 0.05f)),
    )
}

/** 取不到的图片：一行「图片无法显示」，文件里的图带上文件名。 */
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
    trailing: (@Composable () -> Unit)? = null,
) {
    LabelPill(
        text = name,
        modifier = modifier,
        icon = if (folder) MiuixSymbolIcons.Folder else fileIconFor(iconName),
        overflow = TextOverflow.MiddleEllipsis,
        trailing = trailing?.let { { it() } },
    )
}
