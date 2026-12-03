package com.dzshzx.zeta.shots

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.Shader
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.MonoBlock
import com.dzshzx.zeta.ui.components.miuix.Thumbnail
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Card
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 文字和小图零件的样板：等宽块（MonoBlock.kt）、缩略图（Thumbnail.kt）。 */
class TextPartsShots : ShotTest() {
    @Test
    fun monoBlocks() {
        shoot("parts-mono-block") {
            Page {
                Label("短的：一行命令")
                Card(Modifier.fillMaxWidth()) {
                    MonoBlock("git status --short", Modifier.padding(16.dp))
                }
                Label("宽的：右边渐隐，左右滚")
                Card(Modifier.fillMaxWidth()) {
                    MonoBlock(
                        """{"command": "find . -name '*.kt' -not -path './build/*' | xargs grep -n MonoBlock", "timeout": 120000}""",
                        Modifier.padding(16.dp),
                    )
                }
                Label("高的：最高 260dp，底下渐隐，上下滚")
                MonoBlock(
                    (1..30).joinToString("\n") { "line $it: val answer = compute($it) * 42" },
                )
            }
        }
    }

    @Test
    fun thumbnails() {
        val image = sampleImage()
        shoot("parts-thumbnail") {
            Page {
                Label("加载好、还在取、取不到")
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Thumbnail(image, "", 76.dp)
                    Thumbnail(null, "", 76.dp)
                    Thumbnail(null, "", 76.dp, failed = true)
                }
                Label("输入栏里待发的图：带移除键")
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Thumbnail(image, "", 64.dp, onRemove = {})
                    Thumbnail(null, "", 64.dp, onRemove = {})
                }
                Label("用户消息里的单张大图")
                Thumbnail(image, "", 148.dp)
            }
        }
    }
}

@Composable
private fun Page(content: @Composable () -> Unit) {
    Column(
        Modifier.fillMaxSize().background(baseSurfaceColor()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        content()
    }
}

@Composable
private fun Label(text: String) {
    Text(
        text,
        style = MiuixTheme.textStyles.footnote1,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    )
}

/** 一张斜向渐变的示例图，代替照片。 */
private fun sampleImage(): ImageBitmap {
    val bitmap = Bitmap.createBitmap(240, 180, Bitmap.Config.ARGB_8888)
    val paint =
        Paint().apply {
            shader =
                LinearGradient(
                    0f,
                    0f,
                    240f,
                    180f,
                    0xFF3482FF.toInt(),
                    0xFFFFB13D.toInt(),
                    Shader.TileMode.CLAMP,
                )
        }
    Canvas(bitmap).drawRect(0f, 0f, 240f, 180f, paint)
    return bitmap.asImageBitmap()
}
