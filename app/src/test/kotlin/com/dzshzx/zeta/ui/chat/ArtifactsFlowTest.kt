package com.dzshzx.zeta.ui.chat

import androidx.activity.ComponentDialog
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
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
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SessionImage
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.ZetaApp
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPageNavigationIsolated
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.LocalScaffoldExtraDialogs
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import java.util.UUID
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.shadows.ShadowDialog

class ArtifactsFlowTest : ComposeUiTest() {
    private val bridges = mutableListOf<HubBridge>()
    private val transports = mutableListOf<InMemoryHubTransport>()

    @After
    fun tearDownResources() {
        bridges.forEach { it.close() }
        bridges.clear()
        transports.forEach { it.shutdown() }
        transports.clear()
    }

    private val brain = "/home/zeta/.gemini/antigravity-cli/brain/" + UUID.randomUUID()

    private val artifactsJson =
        JsonArray(
            listOf(
                Json.parseToJsonElement(
                        """{"name":"mockup.png","path":"$brain/mockup.png","kind":"image","group":"image","size":72,""" +
                            """"image":{"file":"$brain/.system_generated/logs/transcript.jsonl","ref":"agy-artifact:mockup.png"}}""",
                    )
                    .jsonObject,
                Json.parseToJsonElement(
                        """{"name":"implementation_plan.md","path":"$brain/implementation_plan.md","kind":"markdown",""" +
                            """"group":"document","size":900,"preview":"# Walkthrough plan\n\nFirst paragraph of the plan."}""",
                    )
                    .jsonObject,
                Json.parseToJsonElement(
                        """{"name":"build.log","path":"$brain/build.log","kind":"text","group":"document",""" +
                            """"size":700,"preview":"build log line 1"}""",
                    )
                    .jsonObject,
                Json.parseToJsonElement(
                        """{"name":"trace.bin","path":"$brain/trace.bin","kind":"binary","size":2048}""",
                    )
                    .jsonObject,
            ),
        )

    private val plan = buildString {
        append("# Walkthrough plan\n\nFirst paragraph of the plan.\n\n")
        for (i in 1..30) append("- step $i of the plan\n")
        append("\nLast line marker ZETA-END\n")
    }

    @Test
    fun menuEntryOpensArtifactsAndBackReturnsToChat() {
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("chat.artifact_read") { params ->
                    if (params.str("name") == "implementation_plan.md") {
                        Json.parseToJsonElement(
                            """{"name":"implementation_plan.md","kind":"markdown",""" +
                                """"size":${plan.length},"content":${Json.encodeToString(plan)}}""",
                        )
                    } else {
                        JsonNull
                    }
                }
                .onCore("sessions.image") {
                    Json.parseToJsonElement("""{"media_type":"image/png","data":"$PNG"}""")
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        transport.pushChat(conv, full = true, harness = Harnesses.AGY) {
            put("title", "Artifacts Walk")
            put(
                "items",
                fullItemsChange(
                    """[{"kind":"user","id":"u1","text":"make artifacts"},""" +
                        """{"kind":"answer","id":"a1","text":"Artifacts ready."}]""",
                ),
            )
            put("artifacts", artifactsJson)
        }
        awaitCore { conversation.artifacts.size == 4 && conversation.items.size == 2 }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { ZetaApp(0) }
            }
        }

        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        compose.onNodeWithText(Strings.chatArtifactsCount(4)).performClick()
        assertTrue(shown(Strings.chatArtifactsTitle(), 1))
        compose.onNodeWithText("mockup.png").assertExists()
        compose.onNodeWithText("implementation_plan.md").assertExists()
        compose.onNodeWithText("build.log").assertExists()
        pageList().performScrollToNode(hasText("trace.bin"))
        compose.onNodeWithText("trace.bin").assertExists()
        pageList().performScrollToNode(hasText("implementation_plan.md"))

        compose.onNodeWithText("implementation_plan.md").performClick()
        awaitMain(10_000) { shown("step 1 of the plan", 1, substring = true) }
        compose
            .onNode(
                hasScrollToNodeAction() and
                    hasAnyDescendant(hasText("step 1 of the plan", substring = true)),
            )
            .performScrollToNode(hasText("ZETA-END", substring = true))
        compose.onNodeWithText("ZETA-END", substring = true).assertExists()
        assertEquals(
            "implementation_plan.md",
            transport.calls("chat.artifact_read").single().params.str("name"),
        )
        back()
        awaitMain(10_000) { !shown("ZETA-END", 1, substring = true) }
        assertTrue(shown(Strings.chatArtifactsTitle(), 1))

        awaitMain(10_000) {
            compose
                .onAllNodesWithContentDescription(Strings.chatImage())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText("mockup.png").performClick()
        awaitMain(10_000) { viewerOpen() }
        back()
        awaitMain(10_000) { !viewerOpen() }
        assertTrue(shown(Strings.chatArtifactsTitle(), 1))
        back()
        awaitMain(10_000) { !shown(Strings.chatArtifactsTitle(), 1) }
        compose.onAllNodesWithText("trace.bin").assertCountEquals(0)
        compose.onNodeWithText("Artifacts ready.").assertExists()
    }

    @Test
    fun localOpenDocumentPromptsDownloadSingleMountedAndTransfersToTopOverlay() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.stat") { params ->
            when (val path = params["path"]?.jsonPrimitive?.content.orEmpty()) {
                "/srv/archive.bin" ->
                    buildJsonObject {
                        put("path", path)
                        put("name", "archive.bin")
                        put("dir", false)
                        put("size", 4096L)
                        put("mtime", 10L)
                        put("kind", ArtifactKind.BINARY)
                        put("mime", "application/octet-stream")
                    }
                "/srv/nested.bin" ->
                    buildJsonObject {
                        put("path", path)
                        put("name", "nested.bin")
                        put("dir", false)
                        put("size", 8192L)
                        put("mtime", 11L)
                        put("kind", ArtifactKind.BINARY)
                        put("mime", "application/octet-stream")
                    }
                "/srv/remote.md" ->
                    buildJsonObject {
                        put("path", path)
                        put("name", "remote.md")
                        put("dir", false)
                        put("size", 64L)
                        put("mtime", 12L)
                        put("kind", ArtifactKind.MARKDOWN)
                        put("mime", "text/markdown")
                    }
                else -> error("unexpected stat path: $path")
            }
        }
        transport.onCall("files.read") {
            buildJsonObject {
                put("size", 32L)
                put("truncated", false)
                put("text", "# Remote Doc\n\nRemote Doc Body")
                put("binary", false)
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        val localDoc =
            ArtifactInfo(
                name = "plan.md",
                path = "/srv/plan.md",
                kind = ArtifactKind.MARKDOWN,
                group = ArtifactGroup.DOCUMENT,
                size = 128L,
                preview = "Local Plan Preview",
            )
        val otherBin =
            ArtifactInfo(
                name = "trace.bin",
                path = "/srv/trace.bin",
                kind = ArtifactKind.BINARY,
                group = ArtifactGroup.OTHER,
                size = 2048L,
            )
        var docOpenFileLink: ((FileLinkTarget) -> Unit)? = null

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(
                    LocalHubBridge provides bridge,
                    LocalBackend provides Fixtures.workstation.id,
                ) {
                    ArtifactsPage(
                        artifacts = listOf(localDoc, otherBin),
                        read = { name ->
                            if (name == "plan.md") {
                                ArtifactContent(
                                    name = "plan.md",
                                    path = "/srv/plan.md",
                                    content = "# Local Plan\n\nLocal Plan Body",
                                    size = 128L,
                                    kind = ArtifactKind.MARKDOWN,
                                )
                            } else {
                                null
                            }
                        },
                        onBack = {},
                        documentContent = { doc, close ->
                            docOpenFileLink = LocalOpenFileLink.current
                            ArtifactDocumentPage(
                                item = doc,
                                read = {
                                    ArtifactContent(
                                        name = "plan.md",
                                        path = "/srv/plan.md",
                                        content = "# Local Plan\n\nLocal Plan Body",
                                        size = 128L,
                                        kind = ArtifactKind.MARKDOWN,
                                    )
                                },
                                onBack = close,
                            )
                        },
                    )
                }
            }
        }
        awaitNodes(hasText("plan.md"))
        advanceUi(500)

        // 1. 打开本地 openDocument 并在其中触发下载确认：仅单挂 1 个弹窗（不得双挂）
        compose.onNodeWithText("plan.md").performClick()
        awaitNodes(hasText("Local Plan Body"))
        advanceUi(500)

        compose.runOnIdle {
            requireNotNull(docOpenFileLink).invoke(FileLinkTarget("/srv/archive.bin"))
        }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(400)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose
            .onAllNodesWithText(
                Strings.fileDownloadConfirmSummary(
                    "archive.bin",
                    formatBytes(4096L),
                    "/srv/archive.bin",
                ),
            )
            .assertCountEquals(1)

        compose.onNodeWithText(Strings.commonCancel()).performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        advanceUi(400)

        // 2. 在 openDocument 上再叠一层远端 FilePreviewOverlays 预览，并触发下载确认：仅顶层单挂 1 个弹窗
        compose.runOnIdle {
            requireNotNull(docOpenFileLink).invoke(FileLinkTarget("/srv/remote.md"))
        }
        awaitNodes(hasText("Remote Doc Body"))
        advanceUi(500)

        compose.runOnIdle {
            requireNotNull(docOpenFileLink).invoke(FileLinkTarget("/srv/nested.bin"))
        }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(400)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose
            .onAllNodesWithText(
                Strings.fileDownloadConfirmSummary(
                    "nested.bin",
                    formatBytes(8192L),
                    "/srv/nested.bin",
                ),
            )
            .assertCountEquals(1)

        compose.onNodeWithText(Strings.commonCancel()).performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        advanceUi(400)

        // 3. 返回关闭顶层远端预览后，本地 openDocument 恢复承载下载确认且依然单挂
        back()
        awaitNodes(hasText("Remote Doc Body"), present = false)
        advanceUi(500)
        compose.runOnIdle {
            requireNotNull(docOpenFileLink).invoke(FileLinkTarget("/srv/archive.bin"))
        }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(400)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        advanceUi(400)

        // 4. 返回关闭本地 openDocument 后，外层 ArtifactsPage 列表恢复承载下载确认且单挂
        back()
        awaitNodes(hasText("Local Plan Body"), present = false)
        advanceUi(500)
        compose.onNodeWithText("trace.bin").performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(400)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
    }

    @Test
    fun artifactsPageEnforcesThreeLayerOcclusionAndKeepsGalleryUnoccluded() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.stat") { params ->
            when (val path = params["path"]?.jsonPrimitive?.content.orEmpty()) {
                "/srv/remote.md" ->
                    buildJsonObject {
                        put("path", path)
                        put("name", "remote.md")
                        put("dir", false)
                        put("size", 48L)
                        put("mtime", 20L)
                        put("kind", ArtifactKind.MARKDOWN)
                        put("mime", "text/markdown")
                    }
                "/srv/photo.png" ->
                    buildJsonObject {
                        put("path", path)
                        put("name", "photo.png")
                        put("dir", false)
                        put("size", 128L)
                        put("mtime", 21L)
                        put("kind", ArtifactKind.IMAGE)
                        put("mime", "image/png")
                    }
                else -> error("unexpected stat path: $path")
            }
        }
        transport.onCall("files.read") {
            buildJsonObject {
                put("size", 32L)
                put("truncated", false)
                put("text", "# Layer Three\n\nLayer Three Body")
                put("binary", false)
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        val imageItem =
            ArtifactInfo(
                name = "mockup.png",
                path = "/srv/mockup.png",
                kind = ArtifactKind.IMAGE,
                group = ArtifactGroup.IMAGE,
                size = 72L,
                image = SessionImage("/srv/transcript.jsonl", "agy-artifact:mockup.png"),
            )
        val docItem =
            ArtifactInfo(
                name = "plan.md",
                path = "/srv/plan.md",
                kind = ArtifactKind.MARKDOWN,
                group = ArtifactGroup.DOCUMENT,
                size = 128L,
                preview = "Plan Preview",
            )
        val docContent =
            ArtifactContent(
                name = "plan.md",
                path = "/srv/plan.md",
                content = "# Layer Two\n\nLayer Two Body",
                size = 128L,
                kind = ArtifactKind.MARKDOWN,
            )

        var listOccluded = false
        var listNavIsolated = false
        var listLifecycle = Lifecycle.State.INITIALIZED
        var activeListProbes = 0
        var armListBack by mutableStateOf(false)
        var listBackHits = 0

        var docOccluded = false
        var docNavIsolated = false
        var docLifecycle = Lifecycle.State.INITIALIZED
        var armDocBack by mutableStateOf(false)
        var docBackHits = 0
        var docOpenFileLink: ((FileLinkTarget) -> Unit)? = null

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(
                    LocalHubBridge provides bridge,
                    LocalBackend provides Fixtures.workstation.id,
                    LocalScaffoldExtraDialogs provides
                        {
                            DisposableEffect(Unit) {
                                activeListProbes++
                                onDispose { activeListProbes-- }
                            }
                            listOccluded = LocalPageOccluded.current
                            listNavIsolated = LocalPageNavigationIsolated.current
                            listLifecycle =
                                LocalLifecycleOwner.current.lifecycle.currentStateAsState().value
                            if (armListBack) {
                                BackHandler { listBackHits++ }
                            }
                        },
                ) {
                    ArtifactsPage(
                        artifacts = listOf(imageItem, docItem),
                        read = { docContent },
                        onBack = {},
                        documentContent = { doc, close ->
                            docOccluded = LocalPageOccluded.current
                            docNavIsolated = LocalPageNavigationIsolated.current
                            docLifecycle =
                                LocalLifecycleOwner.current.lifecycle.currentStateAsState().value
                            docOpenFileLink = LocalOpenFileLink.current
                            if (armDocBack) {
                                BackHandler { docBackHits++ }
                            }
                            ArtifactDocumentPage(item = doc, read = { docContent }, onBack = close)
                        },
                    )
                }
            }
        }
        awaitNodes(hasText("plan.md"))
        advanceUi(500)

        // 初始仅第一层可见
        assertEquals(1, activeListProbes)
        assertFalse(listOccluded)
        assertFalse(listNavIsolated)
        assertTrue(listLifecycle.isAtLeast(Lifecycle.State.STARTED))

        // 多图查看器（viewingImage）仅隔离第一层导航，绝不标记遮挡（避免淡入淡出露黑）
        compose.onNodeWithText("mockup.png").performClick()
        awaitUi { viewerOpen() }
        advanceUi(400)
        assertFalse("多图 viewingImage 不得遮挡底层 Artifacts 列表", listOccluded)
        assertTrue("多图 viewingImage 必须隔离底层 Artifacts 列表导航", listNavIsolated)
        back()
        awaitUi { !viewerOpen() }
        advanceUi(400)
        assertFalse(listOccluded)
        assertFalse(listNavIsolated)

        // 打开第二层本地 openDocument：第一层被遮挡且导航隔离，第二层活跃且覆写 LocalScaffoldExtraDialogs 不透传外层
        compose.onNodeWithText("plan.md").performClick()
        awaitNodes(hasText("Layer Two Body"))
        advanceUi(500)
        assertEquals("第二层不得继承外层 LocalScaffoldExtraDialogs", 1, activeListProbes)
        assertTrue("第二层落定后第一层应被遮挡", listOccluded)
        assertTrue("第二层活跃时第一层应被导航隔离", listNavIsolated)
        assertEquals(Lifecycle.State.CREATED, listLifecycle)
        assertFalse(docOccluded)
        assertFalse(docNavIsolated)
        assertTrue(docLifecycle.isAtLeast(Lifecycle.State.STARTED))

        // 打开第三层 FilePreviewOverlays（远端文档）：第一层与第二层均被遮挡且导航隔离
        compose.runOnIdle {
            requireNotNull(docOpenFileLink).invoke(FileLinkTarget("/srv/remote.md"))
        }
        awaitNodes(hasText("Layer Three Body"))
        advanceUi(500)
        assertEquals("第三层不得继承外层 LocalScaffoldExtraDialogs", 1, activeListProbes)
        assertTrue(listOccluded)
        assertTrue(listNavIsolated)
        assertTrue("第三层落定后第二层应被遮挡", docOccluded)
        assertTrue("第三层活跃时第二层应被导航隔离", docNavIsolated)
        assertEquals(Lifecycle.State.CREATED, docLifecycle)

        // 第三层打开后动态挂载一二层 BackHandler，按返回应先关闭第三层且一二层均不劫持
        compose.runOnIdle {
            armListBack = true
            armDocBack = true
        }
        advanceUi(200)
        back()
        awaitNodes(hasText("Layer Three Body"), present = false)
        advanceUi(500)
        assertEquals(0, listBackHits)
        assertEquals(0, docBackHits)
        assertTrue("仅关闭第三层后第一层仍受第二层遮挡", listOccluded)
        assertTrue(listNavIsolated)
        assertFalse("关闭第三层后第二层恢复未遮挡", docOccluded)
        assertFalse("关闭第三层后第二层恢复导航", docNavIsolated)
        assertTrue(docLifecycle.isAtLeast(Lifecycle.State.STARTED))

        // 在第二层打开单图查看器（filePreview.viewingImage）：第二层仅隔离导航、不遮挡
        compose.runOnIdle { armDocBack = false }
        advanceUi(200)
        compose.runOnIdle {
            requireNotNull(docOpenFileLink).invoke(FileLinkTarget("/srv/photo.png"))
        }
        awaitUi { viewerOpen() }
        advanceUi(400)
        assertFalse("filePreview.viewingImage 不得遮挡第二层 openDocument", docOccluded)
        assertTrue("filePreview.viewingImage 必须隔离第二层 openDocument 导航", docNavIsolated)
        back()
        awaitUi { !viewerOpen() }
        advanceUi(400)
        assertFalse(docOccluded)
        assertFalse(docNavIsolated)

        // 关闭第二层：第一层动态 BackHandler 不得劫持，关闭后第一层恢复未遮挡与导航能力
        back()
        awaitNodes(hasText("Layer Two Body"), present = false)
        advanceUi(500)
        assertEquals(0, listBackHits)
        assertFalse(listOccluded)
        assertFalse(listNavIsolated)
        assertTrue(listLifecycle.isAtLeast(Lifecycle.State.STARTED))

        // 非空转校验：恢复后第一层 BackHandler 正常接收返回事件
        back()
        advanceUi(200)
        assertEquals(1, listBackHits)
    }

    private fun back() = compose.runOnUiThread {
        val dialog = ShadowDialog.getLatestDialog() as? ComponentDialog
        if (dialog?.isShowing == true) dialog.onBackPressedDispatcher.onBackPressed()
        else compose.activity.onBackPressedDispatcher.onBackPressed()
    }

    private fun pageList() =
        compose.onNode(
            hasScrollToNodeAction() and hasAnyDescendant(hasText("build.log")),
        )

    private fun viewerOpen() =
        compose
            .onAllNodesWithContentDescription(Strings.chatSaveToGallery())
            .fetchSemanticsNodes()
            .isNotEmpty()

    private fun shown(text: String, atLeast: Int, substring: Boolean = false) =
        compose.onAllNodesWithText(text, substring = substring).fetchSemanticsNodes().size >=
            atLeast

    private companion object {
        const val PNG =
            "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"
    }
}
