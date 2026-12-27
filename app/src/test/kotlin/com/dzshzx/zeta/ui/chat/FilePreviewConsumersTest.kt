package com.dzshzx.zeta.ui.chat

import androidx.activity.ComponentDialog
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import com.dzshzx.zeta.core.FileActivity
import com.dzshzx.zeta.core.FileActivityGrepEntry
import com.dzshzx.zeta.core.FileActivityKind
import com.dzshzx.zeta.core.FileActivityView
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPageNavigationIsolated
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.miuix.LocalScaffoldExtraDialogs
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.markdown.FileLinkBase
import java.io.File
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.shadows.ShadowDialog

class FilePreviewConsumersTest : ComposeUiTest() {
    private val bridges = mutableListOf<HubBridge>()
    private val transports = mutableListOf<InMemoryHubTransport>()

    @After
    fun tearDownResources() {
        bridges.forEach { it.close() }
        bridges.clear()
        transports.forEach { it.shutdown() }
        transports.clear()
    }

    @Test
    fun archivePreviewPageOccludesBaseScaffoldForDocumentAndIsolatesOnlyForImage() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.archive_ls") {
            buildJsonObject {
                put("path", "/srv/bundle.zip")
                put("format", "zip")
                put("total", 2)
                put("truncated", false)
                put(
                    "entries",
                    buildJsonArray {
                        add(
                            buildJsonObject {
                                put("path", "README.md")
                                put("dir", false)
                                put("size", 28L)
                                put("compressed_size", 20L)
                                put("mtime", 0L)
                                put("kind", "markdown")
                                put("mime", "text/markdown")
                            },
                        )
                        add(
                            buildJsonObject {
                                put("path", "photo.png")
                                put("dir", false)
                                put("size", 64L)
                                put("compressed_size", 64L)
                                put("mtime", 0L)
                                put("kind", "image")
                                put("mime", "image/png")
                            },
                        )
                    },
                )
            }
        }
        transport.onCall("files.archive_entry") { params ->
            val out = File(requireNotNull(params.str("local")))
            when (params.str("entry")) {
                "README.md" -> out.writeText("# Zip Doc\n\nArchive Entry Body")
                "photo.png" -> out.writeBytes(byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47))
                else -> error("unexpected entry: ${params.str("entry")}")
            }
            buildJsonObject { put("bytes", out.length()) }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        var archiveOccluded = false
        var archiveNavIsolated = false
        var archiveLifecycle = Lifecycle.State.INITIALIZED
        var activeOuterDialogs = 0
        var armArchiveBack by mutableStateOf(false)
        var archiveBackHits = 0

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(
                    LocalHubBridge provides bridge,
                    LocalScaffoldExtraDialogs provides
                        {
                            DisposableEffect(Unit) {
                                activeOuterDialogs++
                                onDispose { activeOuterDialogs-- }
                            }
                            archiveOccluded = LocalPageOccluded.current
                            archiveNavIsolated = LocalPageNavigationIsolated.current
                            archiveLifecycle =
                                LocalLifecycleOwner.current.lifecycle.currentStateAsState().value
                            if (armArchiveBack) {
                                BackHandler { archiveBackHits++ }
                            }
                        },
                ) {
                    ArchivePreviewPage(
                        target =
                            ArchivePreviewTarget(
                                title = "bundle.zip",
                                backend = Fixtures.workstation.id,
                                path = "/srv/bundle.zip",
                                size = 512L,
                            ),
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText("README.md"))
        advanceUi(400)

        assertEquals(1, activeOuterDialogs)
        assertFalse(archiveOccluded)
        assertFalse(archiveNavIsolated)
        assertTrue(archiveLifecycle.isAtLeast(Lifecycle.State.STARTED))

        // 打开包内文档条目：压缩包自身骨架应被遮挡与导航隔离，且子预览不继承外层 LocalScaffoldExtraDialogs
        compose.onNodeWithText("README.md").performClick()
        awaitNodes(hasText("Archive Entry Body"))
        advanceUi(500)
        assertEquals("压缩包内嵌预览不得继承外层 LocalScaffoldExtraDialogs", 1, activeOuterDialogs)
        assertTrue("包内文档落定后应遮挡 ArchivePreviewPage 自身骨架", archiveOccluded)
        assertTrue("包内文档打开时应隔离 ArchivePreviewPage 导航", archiveNavIsolated)
        assertEquals(Lifecycle.State.CREATED, archiveLifecycle)

        // 打开包内文档后动态挂载底层 BackHandler，返回键应先关包内文档且不被压缩包层劫持
        compose.runOnIdle { armArchiveBack = true }
        advanceUi(200)
        back()
        awaitNodes(hasText("Archive Entry Body"), present = false)
        advanceUi(500)
        assertEquals(0, archiveBackHits)
        assertFalse(archiveOccluded)
        assertFalse(archiveNavIsolated)
        assertTrue(archiveLifecycle.isAtLeast(Lifecycle.State.STARTED))

        // 非空转校验：恢复后压缩包层 BackHandler 正常生效
        back()
        advanceUi(200)
        assertEquals(1, archiveBackHits)

        // 打开包内图片条目（ImageViewer）：仅隔离导航，不遮挡底层骨架
        compose.runOnIdle { armArchiveBack = false }
        advanceUi(200)
        compose.onNodeWithText("photo.png").performClick()
        awaitUi { viewerOpen() }
        advanceUi(400)
        assertFalse("包内图片查看器不得遮挡 ArchivePreviewPage 自身骨架", archiveOccluded)
        assertTrue("包内图片查看器必须隔离 ArchivePreviewPage 导航", archiveNavIsolated)
        back()
        awaitUi { !viewerOpen() }
        advanceUi(400)
        assertFalse(archiveOccluded)
        assertFalse(archiveNavIsolated)
    }

    @Test
    fun fileActivityPageAndStackedDocumentMountSingleDownloadDialog() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.stat") { params ->
            when (val path = params["path"]?.jsonPrimitive?.content.orEmpty()) {
                "/srv/blob.bin" ->
                    buildJsonObject {
                        put("path", path)
                        put("name", "blob.bin")
                        put("dir", false)
                        put("size", 2048L)
                        put("mtime", 1L)
                        put("kind", ArtifactKind.BINARY)
                        put("mime", "application/octet-stream")
                    }
                "/srv/doc.md" ->
                    buildJsonObject {
                        put("path", path)
                        put("name", "doc.md")
                        put("dir", false)
                        put("size", 64L)
                        put("mtime", 2L)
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
                put("text", "# Stacked Doc\n\nStacked Doc Body")
                put("binary", false)
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        val activity = FileActivity(kind = FileActivityKind.Grep, matchCount = 2, fileCount = 2)
        val view =
            FileActivityView(
                kind = FileActivityKind.Grep,
                grepEntries =
                    listOf(
                        FileActivityGrepEntry("/srv/blob.bin", line = 1, text = "binary hit"),
                        FileActivityGrepEntry("/srv/doc.md", line = 1, text = "doc hit"),
                    ),
            )
        val step =
            ToolStep(
                id = "grep-1",
                name = "Grep",
                input = null,
                status = ToolStatus.Success,
                result = "",
                look =
                    ToolLook(
                        icon = "search",
                        title = "Grep Results",
                        path = "/srv",
                        hasDetail = false,
                        resultInDetail = false,
                        fileActivity = activity,
                    ),
                fileActivityPreview = view,
            )
        val target = FileActivityPageTarget(step = step, activity = activity)
        lateinit var host: FilePreviewHostState

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    host = rememberFilePreviewHost(Fixtures.workstation.id)
                    ProvideFilePreviewMarkdownLocals(
                        filePreview = host,
                        linkBase = FileLinkBase("", ""),
                    ) {
                        Box(Modifier.fillMaxSize()) {
                            MiuixPage(
                                title = "Host",
                                onBack = {},
                                dialogs = {
                                    if (!host.hasVisibleOverlay) FilePreviewDialogs(host)
                                },
                            ) {}
                            FilePreviewOverlays(host)
                        }
                    }
                }
            }
        }
        advanceUi(300)

        // 1. 仅 FileActivityPage 在栈顶时触发下载确认：经 LocalScaffoldExtraDialogs 单挂 1 个弹窗
        compose.runOnIdle { host.openFileActivity = target }
        awaitNodes(hasText("/srv/blob.bin:1"))
        advanceUi(500)
        compose.onNodeWithText("/srv/blob.bin:1").performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(400)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose
            .onAllNodesWithText(
                Strings.fileDownloadConfirmSummary(
                    "blob.bin",
                    formatBytes(2048L),
                    "/srv/blob.bin",
                ),
            )
            .assertCountEquals(1)

        compose.onNodeWithText(Strings.commonCancel()).performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        advanceUi(400)

        // 2. 在 FileActivityPage 上再叠开 ArtifactDocumentPage，触发下载确认时仍仅单挂 1 个弹窗（不双挂）
        compose.onNodeWithText("/srv/doc.md:1").performClick()
        awaitNodes(hasText("Stacked Doc Body"))
        advanceUi(500)
        compose.runOnIdle {
            host.promptDownload(
                path = "/srv/blob2.bin",
                name = "blob2.bin",
                size = 4096L,
                mime = "application/octet-stream",
                tooLargeForPreview = false,
            )
        }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(400)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose
            .onAllNodesWithText(
                Strings.fileDownloadConfirmSummary(
                    "blob2.bin",
                    formatBytes(4096L),
                    "/srv/blob2.bin",
                ),
            )
            .assertCountEquals(1)
    }

    private fun back() = compose.runOnUiThread {
        val dialog = ShadowDialog.getLatestDialog() as? ComponentDialog
        if (dialog?.isShowing == true) dialog.onBackPressedDispatcher.onBackPressed()
        else compose.activity.onBackPressedDispatcher.onBackPressed()
    }

    private fun viewerOpen() =
        compose
            .onAllNodesWithContentDescription(Strings.chatSaveToGallery())
            .fetchSemanticsNodes()
            .isNotEmpty()
}
