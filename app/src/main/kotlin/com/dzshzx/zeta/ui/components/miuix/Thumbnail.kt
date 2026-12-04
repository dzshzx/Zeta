package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.fill16
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.isDark
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.squircle.squircleSurface
import top.yukonga.miuix.kmp.theme.Colors
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 缩略图的圆角：和输入栏里的文件标签同一档。 */
private val ThumbnailCorner = ZetaCorner.M

/**
 * 固定大小、裁切填满的方形小图（用户消息里的图、输入栏里待发的图）：[ThumbnailCorner] 的超椭圆，底下垫一层正文色的淡底（[placeholderFill]）。[image] 为
 * null 时只有淡底（还在取），[failed] 时淡底中间放一个「图片坏了」的图标。[onClick] 一般是看大图；[onRemove] 不为空时右上角有移除键。
 */
@Composable
fun Thumbnail(
    image: ImageBitmap?,
    contentDescription: String,
    size: Dp,
    modifier: Modifier = Modifier,
    failed: Boolean = false,
    onClick: (() -> Unit)? = null,
    onRemove: (() -> Unit)? = null,
) {
    val colors = MiuixTheme.colorScheme
    Box(modifier) {
        Box(
            modifier =
                Modifier.size(size).squircleSurface(placeholderFill(colors), ThumbnailCorner),
            contentAlignment = Alignment.Center,
        ) {
            when {
                image != null ->
                    Image(
                        bitmap = image,
                        contentDescription = contentDescription,
                        contentScale = ContentScale.Crop,
                        modifier =
                            Modifier.fillMaxSize()
                                .then(
                                    if (onClick != null) Modifier.clickable(onClick = onClick)
                                    else Modifier,
                                ),
                    )
                failed ->
                    Icon(
                        ZetaIcons.ImageOff,
                        contentDescription = Strings.chatImageUnavailable(),
                        modifier = Modifier.size(22.dp),
                        tint = colors.onBackgroundVariant,
                    )
            }
        }
        if (onRemove != null) {
            FlatIconButton(
                icon = MiuixSymbolIcons.Close1,
                contentDescription = Strings.composerRemove(),
                size = IconButtonSize.Mini,
                modifier = Modifier.align(Alignment.TopEnd).padding(3.dp),
                backgroundColor = colors.windowDimming,
                tint = colors.onPrimary,
                onClick = onRemove,
            )
        }
    }
}

/**
 * 缩略图下面垫的淡底，图还在取时就是一整块它。浅色下 8% 的正文色就看得出；深色下页面是纯黑，同样的比例只比底亮一丝，认不出那里有一张图，所以提到
 * 16%。移除键的圆底（压暗色）叠在这层上也因此分得出来。产物页的图片卡片还没出图时也垫它。
 */
internal fun placeholderFill(colors: Colors): Color =
    if (colors.isDark) colors.fill16 else colors.fill8
