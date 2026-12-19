package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerImages
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import java.util.UUID
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

class ChatCoreImagesTest : ComposeUiTest() {
    private val tag = UUID.randomUUID().toString().take(8)

    private fun show(runtime: ZetaRuntime) = compose.setContent {
        ProvideAppModules(runtime) {
            ZetaTheme {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                )
            }
        }
    }

    private fun InMemoryHubTransport.servesImagesFor(method: String) =
        onCore(method) { Json.parseToJsonElement("""{"media_type":"image/png","data":"$PNG"}""") }

    private fun awaitPicture() {
        awaitMain(20_000) {
            compose
                .onAllNodesWithContentDescription(Strings.chatImage())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onAllNodesWithText(Strings.chatImageUnavailable()).assertCountEquals(0)
        compose
            .onAllNodesWithContentDescription(Strings.chatImageUnavailable())
            .assertCountEquals(0)
    }

    @Test
    fun linkedImagePreviewKeepsTheSourceConversation() {
        val path = "/workspace/preview-$tag.png"
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("files.stat") {
                    Json.parseToJsonElement(
                        """{"path":"$path","size":82,"mtime":1,"kind":"image","mime":"image/png"}""",
                    )
                }
                .onCall("image") {
                    Json.parseToJsonElement("""{"media_type":"image/png","data":"$PNG"}""")
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        transport.pushChat(conv, full = true) {
            put(
                "items",
                fullItemsChange(
                    """[{"kind":"user","id":"u","text":"看图"},{"kind":"answer","id":"a","text":"[查看样图](file://$path)"}]""",
                ),
            )
        }
        awaitCore { conversation.items.size == 2 }
        compose.mainClock.autoAdvance = false
        show(runtime)
        awaitNodes(hasText("查看样图"))
        advanceUi(400)
        compose.onNodeWithText("查看样图").performTouchInput { click(Offset(28f, 16f)) }
        awaitUi { transport.calls("files.stat").isNotEmpty() }
        awaitUi {
            transport.calls("image").isNotEmpty() ||
                transport.calls("files.download").isNotEmpty() ||
                compose
                    .onAllNodesWithText(
                        Strings.chatImageUnavailableFile(path.substringAfterLast('/')),
                    )
                    .fetchSemanticsNodes()
                    .isNotEmpty()
        }
        assertEquals(conv, transport.calls("image").singleOrNull()?.params?.str("conv_id"))
        assertEquals(path, transport.calls("image").single().params.str("path"))
        awaitNodes(hasContentDescription(Strings.chatImage()))
    }

    @Test
    fun keyOnlyImageIsFetchedThroughConvImage() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().servesImagesFor("conv.image")
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        val key = "a:$tag:0"
        transport.pushChat(conv, full = true) {
            put(
                "items",
                fullItemsChange(
                    """[{"kind":"user","id":"u1","text":"look","images":[{"kind":"inline","key":"$key"}]},""" +
                        """{"kind":"answer","id":"a1","text":"看到了。"}]""",
                ),
            )
        }
        awaitCore { conversation.items.size == 2 }
        show(runtime)
        awaitPicture()
        val fetched = transport.coreCalls("conv.image").single()
        assertEquals(conv, fetched.str("key"))
        assertEquals(key, fetched.str("image"))
    }

    @Test
    fun agyToolImageIsFetchedThroughSessionsImage() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().servesImagesFor("sessions.image")
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        val transcript =
            "/home/zeta/.gemini/antigravity-cli/brain/$tag/.system_generated/logs/transcript.jsonl"
        val ref = "agy-media:step_2_media_0.png"
        transport.pushChat(conv, full = true, harness = Harnesses.AGY) {
            put("title", "Artifacts Walk")
            put(
                "items",
                fullItemsChange(
                    """[{"kind":"user","id":"u1","text":"make artifacts"},""" +
                        """{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"call-shot","name":"read_file",""" +
                        """"status":"success","input":{"Path":"/w/shot.png"},""" +
                        """"result":"Showing binary file of type image/png","title":"读取 shot.png",""" +
                        """"images":[{"kind":"session","file":"$transcript","ref":"$ref","read_from":"/w/shot.png"}]}]},""" +
                        """{"kind":"answer","id":"a1","text":"Artifacts ready."}]""",
                ),
            )
        }
        awaitCore { conversation.items.size == 3 }
        show(runtime)
        compose.onNodeWithText(CoreStrings.chatSummaryTools(1)).performClick()
        compose.onNodeWithText("读取 shot.png").performClick()
        awaitPicture()
        val fetched = transport.coreCalls("sessions.image").single()
        assertEquals(transcript, fetched.str("file"))
        assertEquals(ref, fetched.str("ref"))
    }

    @Test fun chatShowsOnlyAnswerImageUntilStepOpens() = checkStepImages(expandedByDefault = false)

    @Test
    fun subagentShowsOnlyAnswerImageUntilStepOpens() = checkStepImages(expandedByDefault = true)

    @Test
    fun launchStepKeepsImagesAndSubagentNavigation() =
        checkStepImages(expandedByDefault = false, launch = true)

    private fun checkStepImages(expandedByDefault: Boolean, launch: Boolean = false) {
        val runtime = Fixtures.readyRuntime(app)
        var opened: String? = null
        val step =
            ToolStep(
                id = "s1",
                name = if (launch) "invoke_subagent" else "view_image",
                input = null,
                status = ToolStatus.Success,
                result = if (launch) "校对记录" else null,
                subagent = launch,
                images = listOf(InlineImage("check:$tag", PNG)),
                look = ToolLook("image", "校对图片"),
            )
        val answer =
            AnswerItem(
                "a1",
                "核对完成\n\n![原图](report.png)",
                streaming = false,
                answerImages =
                    AnswerImages("核对完成", listOf(listOf(InlineImage("report:$tag", PNG)))),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Column(Modifier.width(220.dp)) {
                        WorkGroup(
                            WorkItem("w1", listOf(step)),
                            expandedByDefault = expandedByDefault,
                            onOpenSubagent = { opened = it },
                        )
                        AnswerBlock(answer, remember { StreamingMarkdownStateCache() })
                    }
                }
            }
        }
        val images = compose.onAllNodesWithContentDescription(Strings.chatImage())
        awaitPicture()
        images.assertCountEquals(1)
        if (!expandedByDefault) {
            compose.onNodeWithText(CoreStrings.chatSummaryTools(1)).performClick()
            images.assertCountEquals(1)
        }
        compose.onNodeWithText("校对记录").assertDoesNotExist()
        compose.onNodeWithText("校对图片").performClick()
        assertEquals(null, opened)
        awaitUi { images.fetchSemanticsNodes().size == 2 }
        if (launch) {
            compose.onNodeWithText("校对记录").assertExists()
            compose.onNodeWithText(Strings.chatViewSubagentSteps()).performClick()
            assertEquals(step.id, opened)
        }
        compose.onNodeWithText("校对图片").performClick()
        compose.onNodeWithText("校对记录").assertDoesNotExist()
        images.assertCountEquals(1)
    }

    @Test fun editImagesStayInsideStep() = checkEditImages(false)

    @Test fun editImagesStayInsideFilePreview() = checkEditImages(true)

    private fun checkEditImages(preview: Boolean) {
        val runtime = Fixtures.readyRuntime(app)
        val step =
            ToolStep(
                "edit1",
                "Edit",
                null,
                ToolStatus.Success,
                "edited",
                diff = FileDiff(true, emptyList(), "/w/a.png"),
                images = listOf(InlineImage("edit:$tag", PNG)),
                look = ToolLook("edit", "编辑图片"),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    if (preview) {
                        FileChangeCard(
                            diff = step.diff!!,
                            header = true,
                            images = step.images,
                            stepId = step.id,
                        )
                    } else {
                        WorkStepRow(step, null)
                    }
                }
            }
        }
        val images = compose.onAllNodesWithContentDescription(Strings.chatImage())
        val header = compose.onNodeWithText(if (preview) "a.png" else "编辑图片")
        images.assertCountEquals(0)
        header.performClick()
        awaitPicture()
        images.assertCountEquals(1)
        header.performClick()
        images.assertCountEquals(0)
    }

    private companion object {
        const val PNG =
            "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"
    }
}
