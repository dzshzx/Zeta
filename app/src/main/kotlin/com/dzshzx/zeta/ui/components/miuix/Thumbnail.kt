package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val ThumbnailCorner = ZetaCorner.Nested

/**
 * 固定大小、裁切填满的方形小图（用户消息里的图、输入栏里待发的图与视频）：[ThumbnailCorner] 的超椭圆，底下垫一层正文色的淡底（[tonalFill]）。[image] 为
 * null 时只有淡底（还在取），[failed] 时淡底中间放一个「图片坏了」的图标。[onClick] 一般是看大图或播放预览；[onRemove] 不为空时右上角有移除键；[overlay]
 * 可叠加播放角标等元素。
 */
@Composable
fun Thumbnail(
    image: ImageBitmap?,
    contentDescription: String,
    size: Dp,
    modifier: Modifier = Modifier,
    failed: Boolean = false,
    onClick: (() -> Unit)? = null,
    onClickLabel: String? = null,
    onRemove: (() -> Unit)? = null,
    overlay: (@Composable BoxScope.() -> Unit)? = null,
) {
    val colors = MiuixTheme.colorScheme
    Box(modifier) {
        Box(
            modifier =
                Modifier.size(size)
                    .clip(rememberSquircleShape(ThumbnailCorner))
                    .background(colors.tonalFill)
                    .then(
                        if (onClick != null) {
                            Modifier.clickable(
                                role = Role.Button,
                                onClickLabel = onClickLabel,
                                onClick = onClick,
                            )
                        } else {
                            Modifier
                        },
                    )
                    .then(
                        if (image == null && !failed && onClick != null) {
                            Modifier.semantics { this.contentDescription = contentDescription }
                        } else {
                            Modifier
                        },
                    ),
            contentAlignment = Alignment.Center,
        ) {
            when {
                image != null ->
                    Image(
                        bitmap = image,
                        contentDescription = contentDescription,
                        contentScale = ContentScale.Crop,
                        modifier = Modifier.fillMaxSize(),
                    )
                failed ->
                    Icon(
                        ZetaIcons.ImageOff,
                        contentDescription = Strings.chatImageUnavailable(),
                        modifier = Modifier.size(22.dp),
                        tint = colors.onBackgroundVariant,
                    )
            }
            overlay?.invoke(this)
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
