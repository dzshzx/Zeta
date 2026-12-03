package com.dzshzx.zeta.ui.chat

import androidx.activity.ComponentDialog
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.conv.artifactInfoOf
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.ZetaApp
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.util.UUID
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.shadows.ShadowDialog

/**
 * Antigravity 会话产物从聊天页到产物页再回来：「更多」菜单里的「产物 (4)」、产物页的图片卡片、文档卡片和不能预览的文件，
 * 点文档整篇打开（看得到预览里没有的末行），点图片看大图，返回键一层层退回产物页、聊天页。页面切换用应用最外层的 [ZetaApp]。
 * 产物清单、正文和图照核心的应答摆（`chat.artifact_read`、`sessions.image`）。借截图测试的 Robolectric 环境，不出图；样子见
 * ArtifactsShots。
 */
class ArtifactsFlowTest : ShotTest() {
    /** 图片缓存是全进程共用的：用自己的会话目录，不吃别的用例取过的图。 */
    private val brain = "/home/zeta/.gemini/antigravity-cli/brain/" + UUID.randomUUID()

    private fun artifact(json: String) = artifactInfoOf(Json.parseToJsonElement(json).jsonObject)

    private val artifacts =
        listOf(
            artifact(
                """{"name":"mockup.png","path":"$brain/mockup.png","kind":"image","group":"image","size":72,""" +
                    """"image":{"file":"$brain/.system_generated/logs/transcript.jsonl","ref":"agy-artifact:mockup.png"}}""",
            ),
            artifact(
                """{"name":"implementation_plan.md","path":"$brain/implementation_plan.md","kind":"markdown",""" +
                    """"group":"document","size":900,"preview":"# Walkthrough plan\n\nFirst paragraph of the plan."}""",
            ),
            artifact(
                """{"name":"build.log","path":"$brain/build.log","kind":"text","group":"document",""" +
                    """"size":700,"preview":"build log line 1"}""",
            ),
            artifact(
                """{"name":"trace.bin","path":"$brain/trace.bin","kind":"binary","size":2048}""",
            ),
        )

    /** 整篇文档：预览只有开头，末行要整篇打开、滚到底才看得到。 */
    private val plan = buildString {
        append("# Walkthrough plan\n\nFirst paragraph of the plan.\n\n")
        for (i in 1..30) append("- step $i of the plan\n")
        append("\nLast line marker ZETA-END\n")
    }

    @Test
    fun menuEntryOpensArtifactsAndBackReturnsToChat() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        core.respond = { call ->
            when (call.method) {
                "chat.artifact_read" ->
                    if (call.str("name") == "implementation_plan.md")
                        """{"name":"implementation_plan.md","kind":"markdown",""" +
                            """"size":${plan.length},"content":${Json.encodeToString(plan)}}"""
                    else null
                "sessions.image" -> """{"media_type":"image/png","data":"$PNG"}"""
                else -> core.defaultReply(call)
            }
        }
        val conversation = hub.current
        conversation.prepare()
        val conv = core.next("conv.open").conv
        core.push(
            """{"type":"conv.items","conv":"$conv","full":true,"items":[""" +
                """{"kind":"user","id":"u1","text":"make artifacts"},""" +
                """{"kind":"answer","id":"a1","text":"Artifacts ready."}]}""",
        )
        core.state(conv) {
            it.copy(harness = Harnesses.AGY, title = "Artifacts Walk", artifacts = artifacts)
        }
        awaitCore { conversation.artifacts.size == 4 && conversation.items.size == 2 }
        compose.setContent { ZetaTheme(windowBackdrop = false) { ZetaApp(hub, 0) } }

        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        compose.onNodeWithText(Strings.chatArtifactsCount(4)).performClick()
        assertTrue(shown(Strings.chatArtifactsTitle(), 1))
        compose.onNodeWithText("mockup.png").assertExists()
        compose.onNodeWithText("implementation_plan.md").assertExists()
        compose.onNodeWithText("build.log").assertExists()
        pageList().performScrollToNode(hasText("trace.bin"))
        compose.onNodeWithText("trace.bin").assertExists()
        pageList().performScrollToNode(hasText("implementation_plan.md"))

        // 文档：整篇打开，滚到底看得到末行；返回回到产物页
        compose.onNodeWithText("implementation_plan.md").performClick()
        compose.waitUntil(10_000) { shown("step 1 of the plan", 1, substring = true) }
        compose
            .onNode(
                hasScrollToNodeAction() and
                    hasAnyDescendant(hasText("step 1 of the plan", substring = true)),
            )
            .performScrollToNode(hasText("ZETA-END", substring = true))
        compose.onNodeWithText("ZETA-END", substring = true).assertExists()
        assertEquals("implementation_plan.md", core.next("chat.artifact_read").str("name"))
        back()
        compose.waitUntil(10_000) { !shown("ZETA-END", 1, substring = true) }
        assertTrue(shown(Strings.chatArtifactsTitle(), 1))

        // 图片：经 sessions.image 取到，点开看大图；返回回到产物页，再返回回到聊天页
        compose.waitUntil(10_000) {
            compose
                .onAllNodesWithContentDescription(Strings.chatImage())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText("mockup.png").performClick()
        compose.waitUntil(10_000) { viewerOpen() }
        back()
        compose.waitUntil(10_000) { !viewerOpen() }
        assertTrue(shown(Strings.chatArtifactsTitle(), 1))
        back()
        compose.waitUntil(10_000) { !shown(Strings.chatArtifactsTitle(), 1) }
        compose.onAllNodesWithText("trace.bin").assertCountEquals(0)
        compose.onNodeWithText("Artifacts ready.").assertExists()
    }

    /** 按返回键：看大图开着时交给它的窗口（Compose 的 Dialog），否则交给页面。 */
    private fun back() = compose.runOnUiThread {
        val dialog = ShadowDialog.getLatestDialog() as? ComponentDialog
        if (dialog?.isShowing == true) dialog.onBackPressedDispatcher.onBackPressed()
        else compose.activity.onBackPressedDispatcher.onBackPressed()
    }

    /** 产物页那一整页的列表（含文档卡片的那个能滚的节点；那排图片自己也能横着滚）。 */
    private fun pageList() =
        compose.onNode(
            hasScrollToNodeAction() and hasAnyDescendant(hasText("build.log")),
        )

    /** 看大图开着：底栏有「保存到相册」。 */
    private fun viewerOpen() =
        compose
            .onAllNodesWithContentDescription(Strings.chatSaveToGallery())
            .fetchSemanticsNodes()
            .isNotEmpty()

    private fun shown(text: String, atLeast: Int, substring: Boolean = false) =
        compose.onAllNodesWithText(text, substring = substring).fetchSemanticsNodes().size >=
            atLeast

    private companion object {
        /** 8×8 的纯色 PNG。 */
        const val PNG =
            "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"
    }
}
