package com.dzshzx.zeta.shots

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.isEnabled
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import com.dzshzx.zeta.core.AnswerImages
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.AnswerBlock
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import java.io.ByteArrayOutputStream
import java.util.Base64
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 一张纯色、中间写着 [label] 的 PNG，写成回答里能直接引用的 data: 地址（截图测试里没有 Linux 环境可取文件）。 */
internal fun testPicture(width: Int, height: Int, color: Int, label: String): String {
    val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
    val paint =
        Paint().apply {
            this.color = android.graphics.Color.WHITE
            textSize = minOf(width, height) / 3f
            textAlign = Paint.Align.CENTER
            isAntiAlias = true
        }
    Canvas(bitmap).apply {
        drawColor(color)
        drawText(label, width / 2f, height / 2f + paint.textSize / 3, paint)
    }
    val out = ByteArrayOutputStream()
    bitmap.compress(Bitmap.CompressFormat.PNG, 100, out)
    return "data:image/png;base64," + Base64.getEncoder().encodeToString(out.toByteArray())
}

/** 三张比例不同的图（横、竖、方）连在一起的一段回答。 */
internal fun galleryAnswerItem(): AnswerItem {
    val images =
        listOf(
            InlineImage(
                "shot:1",
                testPicture(1600, 900, 0xFF3D7BF7.toInt(), "1").substringAfter(";base64,"),
            ),
            InlineImage(
                "shot:2",
                testPicture(600, 1400, 0xFFF08A24.toInt(), "2").substringAfter(";base64,"),
            ),
            InlineImage(
                "shot:3",
                testPicture(1000, 1000, 0xFF2EAD6B.toInt(), "3").substringAfter(";base64,"),
            ),
        )
    val body = "截了三张图：\n\n第一张是首页，第二张是设置页。"
    return AnswerItem(
        id = "a1",
        text = body,
        streaming = false,
        answerImages = AnswerImages(text = body, groups = listOf(images)),
    )
}

/** 等回答里的图取出来（在后台线程上解码）：每轮时钟走一帧，5 秒内等不到就失败。 */
internal fun AndroidComposeTestRule<*, *>.awaitImages() =
    awaitMain(5_000) {
        mainClock.advanceTimeByFrame()
        waitForIdle()
        onAllNodesWithContentDescription(Strings.chatImage()).fetchSemanticsNodes().isNotEmpty()
    }

/** 回答里连着的几张图合成的图片组：展开（默认）、收起、翻到第二张、点开全屏看。 */
class ImageGalleryShots : ShotTest() {
    @Composable
    private fun Answer(item: AnswerItem) {
        Scaffold(containerColor = MiuixTheme.colorScheme.surface) { padding ->
            Column(Modifier.fillMaxSize().padding(padding)) {
                AnswerBlock(item, cache = remember { StreamingMarkdownStateCache() })
            }
        }
    }

    @Test
    fun expanded() {
        Fixtures.readyRuntime(app)
        val item = galleryAnswerItem()
        shoot("chat-image-gallery", prepare = { awaitImages() }) { Answer(item) }
    }

    @Test
    fun collapsed() {
        Fixtures.readyRuntime(app)
        val item = galleryAnswerItem()
        shoot(
            "chat-image-gallery-collapsed",
            prepare = {
                awaitImages()
                tap(Strings.chatImageCount(3))
            },
        ) {
            Answer(item)
        }
    }

    @Test
    fun secondPage() {
        Fixtures.readyRuntime(app)
        val item = galleryAnswerItem()
        shoot(
            "chat-image-gallery-second",
            prepare = { swipeToSecond() },
        ) {
            Answer(item)
        }
    }

    /** 翻到第二张再点开：全屏看图带着顶栏（返回、2 / 3）、底部的圆点页码和保存到相册、分享两个按钮。 */
    @Test
    fun viewer() {
        Fixtures.readyRuntime(app)
        val item = galleryAnswerItem()
        shoot("chat-image-viewer", prepare = { openSecondInViewer() }) { Answer(item) }
    }

    /** 纯白浅色竖图下的全屏看图：核对深色玻璃顶栏返回钮与底栏胶囊在纯白背景上的压暗与白色图标可读性。 */
    @Test
    fun viewerOnWhiteImage() {
        Fixtures.readyRuntime(app)
        val whiteImage =
            InlineImage(
                "shot:white",
                testPicture(600, 1400, 0xFFF8F9FA.toInt(), "").substringAfter(";base64,"),
            )
        val body = "纯白图："
        val item =
            AnswerItem(
                id = "a-white",
                text = body,
                streaming = false,
                answerImages = AnswerImages(text = body, groups = listOf(listOf(whiteImage))),
            )
        shoot(
            "chat-image-viewer-white",
            prepare = {
                awaitImages()
                onAllNodesWithContentDescription(Strings.chatImage()).onLast().performClick()
                awaitMain(5_000) {
                    mainClock.advanceTimeByFrame()
                    onAllNodesWithContentDescription(Strings.chatBack())
                        .fetchSemanticsNodes()
                        .isNotEmpty() &&
                        listOf("保存到相册", "分享").all {
                            onAllNodes(hasContentDescription(it) and isEnabled())
                                .fetchSemanticsNodes()
                                .isNotEmpty()
                        }
                }
            },
        ) {
            Answer(item)
        }
    }

    /** 全屏看图时点一下图：顶栏、页码和保存、分享一起收起，只剩图。 */
    @Test
    fun viewerImmersive() {
        Fixtures.readyRuntime(app)
        val item = galleryAnswerItem()
        shoot(
            "chat-image-viewer-immersive",
            prepare = {
                openSecondInViewer()
                onAllNodesWithContentDescription(Strings.chatImage()).onLast().performClick()
                awaitMain(5_000) {
                    mainClock.advanceTimeByFrame()
                    onAllNodesWithContentDescription(Strings.chatBack())
                        .fetchSemanticsNodes()
                        .isEmpty() &&
                        onAllNodesWithContentDescription(Strings.chatShare())
                            .fetchSemanticsNodes()
                            .isEmpty()
                }
            },
        ) {
            Answer(item)
        }
    }

    /** 等图都取到，在图片组里左滑一页，等角上标出「2 / 3」。 */
    private fun AndroidComposeTestRule<*, *>.swipeToSecond() {
        awaitImages()
        onAllNodesWithContentDescription(Strings.chatImage()).onFirst().performTouchInput {
            swipeLeft()
        }
        mainClock.advanceTimeBy(1_000)
        awaitMain(5_000) {
            mainClock.advanceTimeByFrame()
            onAllNodesWithText("2 / 3").fetchSemanticsNodes().isNotEmpty()
        }
    }

    /** 在图片组里翻到第二张，点开全屏看，等顶栏的返回钮出来、保存和分享拿到这张图的字节可以点。 */
    private fun AndroidComposeTestRule<*, *>.openSecondInViewer() {
        swipeToSecond()
        onAllNodesWithContentDescription(Strings.chatImage()).onLast().performClick()
        awaitMain(5_000) {
            mainClock.advanceTimeByFrame()
            onAllNodesWithContentDescription(Strings.chatBack())
                .fetchSemanticsNodes()
                .isNotEmpty() &&
                listOf("保存到相册", "分享").all {
                    onAllNodes(hasContentDescription(it) and isEnabled())
                        .fetchSemanticsNodes()
                        .isNotEmpty()
                }
        }
    }
}
