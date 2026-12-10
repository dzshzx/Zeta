package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import com.dzshzx.zeta.core.AnswerImages
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.testPicture
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import org.junit.Test

/** 流式输出时图片组里多了图：翻到的那一页留着，页码跟着变成新的总数。 */
class ImageGalleryTest : ComposeUiTest() {
    @Test
    fun growingGroupKeepsCurrentPage() {
        val runtime = Fixtures.readyRuntime(app)
        val img1 =
            InlineImage(
                "g:1",
                testPicture(800, 600, 0xFF3D7BF7.toInt(), "1").substringAfter(";base64,"),
            )
        val img2 =
            InlineImage(
                "g:2",
                testPicture(800, 600, 0xFFF08A24.toInt(), "2").substringAfter(";base64,"),
            )
        val img3 =
            InlineImage(
                "g:3",
                testPicture(800, 600, 0xFF2EAD6B.toInt(), "3").substringAfter(";base64,"),
            )
        var item by
            mutableStateOf(
                AnswerItem(
                    id = "a1",
                    text = "",
                    streaming = true,
                    answerImages = AnswerImages(text = "", groups = listOf(listOf(img1, img2))),
                ),
            )
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    AnswerBlock(item, remember { StreamingMarkdownStateCache() })
                }
            }
        }
        compose.awaitImages()
        compose.onNodeWithText("1 / 2").assertExists()
        compose.onAllNodesWithContentDescription("图片").onFirst().performTouchInput { swipeLeft() }
        compose.mainClock.advanceTimeBy(1_000)
        awaitPage("2 / 2")

        compose.runOnUiThread {
            item =
                item.copy(
                    answerImages =
                        AnswerImages(text = "", groups = listOf(listOf(img1, img2, img3))),
                )
        }
        awaitPage("2 / 3")
        compose.onNodeWithText("3 张图片").assertExists()
    }

    private fun awaitPage(text: String) =
        awaitMain(5_000) {
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
            compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()
        }

    /** 等回答里的图取出来（在后台线程上解码）：每轮时钟走一帧，5 秒内等不到就失败。 */
    private fun androidx.compose.ui.test.junit4.AndroidComposeTestRule<*, *>.awaitImages() =
        awaitMain(5_000) {
            mainClock.advanceTimeByFrame()
            waitForIdle()
            onAllNodesWithContentDescription(Strings.chatImage()).fetchSemanticsNodes().isNotEmpty()
        }
}
