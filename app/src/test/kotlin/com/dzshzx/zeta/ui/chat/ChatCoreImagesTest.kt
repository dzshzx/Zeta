package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.UUID
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 核心推来的条目里只带位置、不带数据的图，聊天页经核心取回再画出来：实时图只带键（经 `conv.image`），Antigravity 的 read_file 读到的图只带会话记录里的位置（经
 * `sessions.image`）。取到了是一张「图片」，没有「图片无法显示」。借截图测试的 Robolectric 环境，不出图。
 */
class ChatCoreImagesTest : ComposeUiTest() {
    /** 图片缓存是全进程共用的：每个用例用自己的键，不吃别的用例取过的图。 */
    private val tag = UUID.randomUUID().toString().take(8)

    private fun show(runtime: ZetaRuntime) = compose.setContent {
        ProvideAppModules(runtime) {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 内存传输对内层核心方法 [method] 答一张 8×8 的 PNG。 */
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

    /** 声明了 image_refs 的对话：用户发的图在条目里只有键，经核心的 conv.image 按对话在核心里的标识和图的键取回。 */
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

    /** Antigravity 的 read_file 读了一张图：结果里只带会话记录里的位置，展开工作卡和这一步后经核心的 sessions.image 取回画出来。 */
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
        compose.onNodeWithText(Strings.chatStepsDone(1)).performClick()
        compose.onNodeWithText("读取 shot.png").performClick()
        awaitPicture()
        val fetched = transport.coreCalls("sessions.image").single()
        assertEquals(transcript, fetched.str("file"))
        assertEquals(ref, fetched.str("ref"))
    }

    private companion object {
        /** 8×8 的纯色 PNG。 */
        const val PNG =
            "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"
    }
}
