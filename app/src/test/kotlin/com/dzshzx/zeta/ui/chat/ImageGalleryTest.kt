package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import androidx.compose.ui.test.swipeRight
import com.dzshzx.zeta.core.AnswerImages
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testPicture
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertTrue
import org.junit.Test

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
                ZetaTheme {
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

    @Test
    fun userBubbleShowsUpToFourThumbnailsDeduplicatesAllImagesAndSwipesFullGroup() {
        val pic = testPicture(240, 240, 0xFF3D7BF7.toInt(), "F").substringAfter(";base64,")
        val transport =
            InMemoryHubTransport().onCore("images.file") {
                Json.parseToJsonElement("""{"media_type":"image/jpeg","data":"$pic"}""")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val imagePaths = (1..5).map { "/home/zeta/.cache/zeta/files/1/img$it.png" }
        val userItem =
            UserItem(
                id = "u-gallery",
                text = "五张图加说明",
                images = imagePaths.map { FileImage(path = it, original = it) },
                files = imagePaths + "/home/zeta/.cache/zeta/files/1/notes.txt",
            )
        ImageStore.clearMemory()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ProvideConversationRenderContext(backend = "b1", conversation = null) {
                        UserBubble(userItem)
                    }
                }
            }
        }
        awaitMain(5_000) {
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
            compose
                .onAllNodesWithContentDescription(Strings.chatImage())
                .fetchSemanticsNodes()
                .size == 4
        }
        compose.onNodeWithText("notes.txt").assertExists()
        compose.onAllNodesWithText("img5.png").assertCountEquals(0)
        val thumbCalls = transport.coreCalls("images.file")
        assertTrue(
            "气泡缩略图应按 min_edge/max_edge 请求缩放图",
            thumbCalls.isNotEmpty() &&
                thumbCalls.all {
                    (it["min_edge"]?.jsonPrimitive?.intOrNull ?: 0) > 0 &&
                        (it["max_edge"]?.jsonPrimitive?.intOrNull ?: 0) > 0
                },
        )

        compose.onAllNodesWithContentDescription(Strings.chatImage())[3].performClick()
        compose.mainClock.advanceTimeBy(500)
        awaitPage("4 / 5")

        compose.onNode(isDialog()).performTouchInput { swipeLeft() }
        compose.mainClock.advanceTimeBy(1_000)
        awaitPage("5 / 5")

        compose.onNode(isDialog()).performTouchInput { swipeRight() }
        compose.mainClock.advanceTimeBy(1_000)
        awaitPage("4 / 5")
    }

    private fun awaitPage(text: String) =
        awaitMain(5_000) {
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
            compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()
        }

    private fun androidx.compose.ui.test.junit4.AndroidComposeTestRule<*, *>.awaitImages() =
        awaitMain(5_000) {
            mainClock.advanceTimeByFrame()
            waitForIdle()
            onAllNodesWithContentDescription(Strings.chatImage()).fetchSemanticsNodes().isNotEmpty()
        }
}
