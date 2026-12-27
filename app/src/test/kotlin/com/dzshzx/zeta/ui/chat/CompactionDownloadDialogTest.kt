package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Compaction
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.NoticeCode
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.FileExporter
import com.dzshzx.zeta.ui.app.LocalFileExporter
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalPageNavigationIsolated
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.miuix.LocalScaffoldExtraDialogs
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.markdown.FileLinkBase
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CompactionDownloadDialogTest : ComposeUiTest(motionScale = 1f) {
    private data class SavedRemoteCall(
        val backend: String,
        val path: String,
        val name: String,
        val mime: String?,
    )

    private fun settleUi() {
        advanceUi(1_200)
        advanceUi(32)
    }

    private fun back() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
    }

    private fun sampleDiff(path: String = "/srv/stacked.kt"): FileDiff =
        FileDiff(
            created = false,
            path = path,
            numbered = true,
            hunks =
                listOf(
                    DiffHunk(
                        listOf(
                            DiffLine(
                                kind = DiffKind.Added,
                                text = "val stackedPreviewLine = 1",
                                newLine = 1,
                            ),
                        ),
                    ),
                ),
        )

    @Test
    fun chatScreenCompactionDownloadDialogIsVisibleInteractiveDismissesOnBackAndHandlesFallback() {
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("notice.detail") {
                    buildJsonObject {
                        put("available", true)
                        put(
                            "summary",
                            "### Handover\n\n![下载安装包](file:///srv/app-update.mp3)\n\n![二进制回退文件](file:///srv/binary-fallback.wav)",
                        )
                        put("truncated", false)
                        put("trigger", "auto")
                        put("pre_tokens", 128_000L)
                        put("post_tokens", 18_400L)
                        put("covered_turns", 6)
                    }
                }
                .onCall("files.stat") { params ->
                    when (val path = params["path"]?.jsonPrimitive?.content.orEmpty()) {
                        "/srv/app-update.mp3" ->
                            buildJsonObject {
                                put("path", "/srv/app-update.apk")
                                put("name", "app-update.apk")
                                put("dir", false)
                                put("size", 2048L)
                                put("mtime", 1L)
                                put("kind", ArtifactKind.BINARY)
                                put("mime", "application/vnd.android.package-archive")
                            }
                        "/srv/binary-fallback.wav" ->
                            buildJsonObject {
                                put("path", "/srv/binary-fallback.bin")
                                put("name", "binary-fallback.bin")
                                put("dir", false)
                                put("size", 8192L)
                                put("mtime", 2L)
                                put("kind", ArtifactKind.TEXT)
                                put("mime", "text/plain")
                            }
                        else -> error("unexpected stat path: $path")
                    }
                }
                .onCall("files.read") {
                    buildJsonObject {
                        put("size", 8192L)
                        put("binary", true)
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val notice =
            NoticeItem(
                id = "n-compact-dl",
                text = "上下文已自动压缩（压缩前 128K）",
                error = false,
                code = NoticeCode.AUTO_COMPACTED_FROM,
                args = buildJsonObject { put("tokens", "128K") },
                compaction =
                    Compaction(
                        trigger = "auto",
                        preTokens = 128_000L,
                        postTokens = 18_400L,
                        coveredTurns = 6,
                        hasSummary = true,
                    ),
            )
        runtime.showChat("压缩下载确认回归", listOf(UserItem("u1", "hi"), notice))

        val savedCalls = CopyOnWriteArrayList<SavedRemoteCall>()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                val exporterScope = rememberCoroutineScope()
                val exporter =
                    remember(runtime, exporterScope) {
                        FileExporter(
                            context = app,
                            scope = exporterScope,
                            onSaveLocalFile = { _, _, _ -> },
                            hub = runtime.host.hubBridge,
                            onSaveRemoteFile = { backend, remotePath, fileName, mime ->
                                savedCalls += SavedRemoteCall(backend, remotePath, fileName, mime)
                            },
                        )
                    }
                CompositionLocalProvider(LocalFileExporter provides exporter) {
                    ZetaTheme(darkTheme = false) {
                        ChatScreen(onOpenPane = {}, onOpenSettings = {})
                    }
                }
            }
        }
        awaitNodes(hasText("上下文已自动压缩（压缩前 128K）"))
        settleUi()

        // 打开 CompactionPage 并等动画落定，底层 ChatScreen Scaffold 进入遮挡与导航隔离态
        compose.onNodeWithText("上下文已自动压缩（压缩前 128K）").performClick()
        awaitNodes(hasText("下载安装包"))
        settleUi()
        compose.onNodeWithText(Strings.compactionSheetTitle()).assertIsDisplayed()

        // 1. 直接命中 ConfirmDownload：下载确认弹窗由 CompactionPage 单挂可见，按返回仅关闭弹窗而不关闭压缩页
        compose.onNodeWithText("下载安装包").assertIsDisplayed().performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(500)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose
            .onNodeWithText(
                Strings.fileDownloadConfirmSummary(
                    "app-update.apk",
                    formatBytes(2048L),
                    "/srv/app-update.apk",
                ),
            )
            .assertIsDisplayed()
        compose.onNodeWithText(Strings.fileDownloadAction()).assertIsDisplayed()

        back()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        settleUi()
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(0)
        compose.onNodeWithText(Strings.compactionSheetTitle()).assertIsDisplayed()
        compose.onNodeWithText("下载安装包").assertIsDisplayed()
        assertTrue(savedCalls.isEmpty())

        // 2. 再次触发并点击确认按钮：确认事件可正常命中并触发下载导出，压缩页保持打开
        compose.onNodeWithText("下载安装包").performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(500)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose.onNodeWithText(Strings.fileDownloadAction()).assertIsDisplayed().performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        settleUi()
        assertEquals(1, savedCalls.size)
        assertEquals(
            SavedRemoteCall(
                backend = Fixtures.workstation.id,
                path = "/srv/app-update.apk",
                name = "app-update.apk",
                mime = "application/vnd.android.package-archive",
            ),
            savedCalls[0],
        )
        compose.onNodeWithText(Strings.compactionSheetTitle()).assertIsDisplayed()

        // 3. 经 FilePreviewOverlays 打开文档后命中二进制回退（handedOverAsDownload）：预览退场回落压缩页后仍单挂可见可点
        compose.onNodeWithText("二进制回退文件").assertIsDisplayed().performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        settleUi()
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose
            .onNodeWithText(
                Strings.fileDownloadConfirmSummary(
                    "binary-fallback.bin",
                    formatBytes(8192L),
                    "/srv/binary-fallback.bin",
                ),
            )
            .assertIsDisplayed()
        compose.onNodeWithText(Strings.fileSaveAsAction()).assertIsDisplayed().performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        settleUi()
        assertEquals(2, savedCalls.size)
        assertEquals(
            SavedRemoteCall(
                backend = Fixtures.workstation.id,
                path = "/srv/binary-fallback.bin",
                name = "binary-fallback.bin",
                mime = "text/plain",
            ),
            savedCalls[1],
        )
        compose.onNodeWithText(Strings.compactionSheetTitle()).assertIsDisplayed()
    }

    @Test
    fun compactionOverlayAndFilePreviewOverlaysNeverDoubleMountAcrossStackAndExit() {
        val runtime = Fixtures.readyRuntime(app)
        val conv =
            Conversation(
                store = runtime.conversations,
                cwd = "/workspace/demo",
                sessionId = "s-compaction-dl",
                title = "CompactionDL",
                backend = Fixtures.workstation.id,
            )
        val notice =
            NoticeItem(
                id = "n-compact-host",
                text = "上下文已压缩",
                error = false,
                code = NoticeCode.COMPACTED,
                compaction = Compaction(trigger = "manual", preTokens = 112_000L),
            )
        val flow = ChatFlowState()
        val compactionTransition = MutableTransitionState(false)
        var outerOccluded by mutableStateOf(false)
        var baseOccluded = false
        var baseNavIsolated = false
        var outerExtraDialogProbes = 0
        lateinit var host: FilePreviewHostState
        val savedCalls = CopyOnWriteArrayList<SavedRemoteCall>()

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                val exporterScope = rememberCoroutineScope()
                val exporter =
                    remember(runtime, exporterScope) {
                        FileExporter(
                            context = app,
                            scope = exporterScope,
                            onSaveLocalFile = { _, _, _ -> },
                            hub = runtime.host.hubBridge,
                            onSaveRemoteFile = { backend, remotePath, fileName, mime ->
                                savedCalls += SavedRemoteCall(backend, remotePath, fileName, mime)
                            },
                        )
                    }
                ZetaTheme(darkTheme = false) {
                    ProvidePageOcclusion(occluded = { outerOccluded }) {
                        CompositionLocalProvider(
                            LocalFileExporter provides exporter,
                            LocalScaffoldExtraDialogs provides
                                {
                                    DisposableEffect(Unit) {
                                        outerExtraDialogProbes++
                                        onDispose { outerExtraDialogProbes-- }
                                    }
                                    baseOccluded = LocalPageOccluded.current
                                    baseNavIsolated = LocalPageNavigationIsolated.current
                                },
                        ) {
                            host = rememberFilePreviewHost(conv.backend, conv)
                            ProvideFilePreviewMarkdownLocals(
                                filePreview = host,
                                linkBase = FileLinkBase(conv.cwd, ""),
                            ) {
                                Box(Modifier.fillMaxSize()) {
                                    val hasFullScreenPreview =
                                        hasFullScreenChatOverlay(
                                            filePreviewVisible = host.hasVisibleOverlay,
                                            overlay = flow.overlay,
                                            remoteDirVisibleOrTransitioning = false,
                                            reloginVisibleOrTransitioning = false,
                                        )
                                    val visibleCompaction =
                                        (flow.visibleOverlay(
                                                usable = true,
                                                hasItems = true,
                                                hasFullScreenPreview = hasFullScreenPreview,
                                            ) as? ChatOverlay.Compaction)
                                            ?.notice
                                    val blocksChatSheets =
                                        shouldBlockChatSheets(
                                            hasFullScreenPreview = hasFullScreenPreview,
                                            compactionVisible = visibleCompaction != null,
                                            compactionVisibleOrTransitioning =
                                                compactionTransition.isVisibleOrTransitioning,
                                        )
                                    ProvidePageOcclusion(
                                        occluded = {
                                            (visibleCompaction != null &&
                                                compactionTransition.isSettledVisible) ||
                                                host.occludesUnderlying
                                        },
                                        isolateNavigation = { blocksChatSheets },
                                    ) {
                                        MiuixPage(
                                            title = "ChatBase",
                                            onBack = {},
                                            dialogs = {
                                                if (!blocksChatSheets) {
                                                    FilePreviewDialogs(host)
                                                }
                                            },
                                        ) {}
                                    }
                                    ChatCompactionOverlay(
                                        conversation = conv,
                                        notice = visibleCompaction,
                                        flow = flow,
                                        state = compactionTransition,
                                    )
                                    FilePreviewOverlays(host)
                                }
                            }
                        }
                    }
                }
            }
        }
        settleUi()
        assertEquals(1, outerExtraDialogProbes)
        assertFalse(baseOccluded)
        assertFalse(baseNavIsolated)

        // 1. 打开 CompactionPage 并落定遮挡底层后，触发 promptDownload 单挂可见、返回仅关弹窗、点击确认可触发导出
        compose.runOnIdle { flow.openCompaction(notice) }
        awaitNodes(hasText(Strings.compactionSheetTitle()))
        settleUi()
        assertTrue("压缩页落定后底层必须被遮挡", baseOccluded)
        assertTrue("压缩页打开时底层必须导航隔离", baseNavIsolated)
        assertEquals(
            "ChatCompactionOverlay 不得继承外层 LocalScaffoldExtraDialogs",
            1,
            outerExtraDialogProbes,
        )

        compose.runOnIdle {
            host.promptDownload(
                path = "/srv/direct.apk",
                name = "direct.apk",
                size = 1024L,
                mime = "application/vnd.android.package-archive",
                tooLargeForPreview = false,
            )
        }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(500)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)

        back()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        settleUi()
        assertNull(host.pendingDownload)
        assertTrue(flow.overlay is ChatOverlay.Compaction)
        assertTrue(compactionTransition.currentState)
        compose.onNodeWithText(Strings.compactionSheetTitle()).assertIsDisplayed()

        compose.runOnIdle {
            host.promptDownload(
                path = "/srv/direct.apk",
                name = "direct.apk",
                size = 1024L,
                mime = "application/vnd.android.package-archive",
                tooLargeForPreview = false,
            )
        }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(500)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose.onNodeWithText(Strings.fileDownloadAction()).assertIsDisplayed().performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        settleUi()
        assertNull(host.pendingDownload)
        assertEquals(1, savedCalls.size)
        assertEquals("/srv/direct.apk", savedCalls[0].path)

        // 2. 叠加 FilePreviewOverlays 后触发 promptDownload：仅预览栈顶单挂，零双挂
        compose.runOnIdle { host.openDiff = sampleDiff() }
        awaitNodes(hasText("stacked.kt"))
        settleUi()
        assertTrue(host.hasVisibleOverlay)
        assertTrue(host.occludesUnderlying)
        assertEquals(1, outerExtraDialogProbes)

        compose.runOnIdle {
            host.promptDownload(
                path = "/srv/stacked.bin",
                name = "stacked.bin",
                size = 2048L,
                mime = "application/octet-stream",
                tooLargeForPreview = false,
            )
        }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(500)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        settleUi()
        assertNull(host.pendingDownload)

        // 3. 预览退场同时投递 promptDownload（handedOverAsDownload 路径）：退场中段不误挂不双挂，退场结束由压缩页无缝接管
        compose.runOnIdle {
            host.openDiff = null
            host.promptDownload(
                path = "/srv/handover.bin",
                name = "handover.bin",
                size = 4096L,
                mime = "application/octet-stream",
                tooLargeForPreview = false,
            )
        }
        advanceUi(32)
        assertTrue("预览退场中段 hasVisibleOverlay 仍应为真", host.hasVisibleOverlay)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(0)

        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        settleUi()
        assertFalse(host.hasVisibleOverlay)
        assertTrue(flow.overlay is ChatOverlay.Compaction)
        assertTrue(baseOccluded)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose
            .onNodeWithText(
                Strings.fileDownloadConfirmSummary(
                    "handover.bin",
                    formatBytes(4096L),
                    "/srv/handover.bin",
                ),
            )
            .assertIsDisplayed()

        // 外层页面遮挡时，ChatCompactionOverlay 必须按 !LocalPageOccluded.current 撤除接管
        compose.runOnIdle { outerOccluded = true }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        advanceUi(500)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(0)
        compose.runOnIdle { outerOccluded = false }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(500)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)

        back()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()), present = false)
        settleUi()
        assertNull(host.pendingDownload)
        assertTrue(flow.overlay is ChatOverlay.Compaction)

        // 4. 压缩页退场同时存在待确认下载：退场中段零双挂（压缩页立即撤除、底层仍受 blocksChatSheets 挡住），退场完成后底层接手
        compose.runOnIdle {
            flow.dismiss()
            host.promptDownload(
                path = "/srv/after-exit.bin",
                name = "after-exit.bin",
                size = 512L,
                mime = "application/octet-stream",
                tooLargeForPreview = false,
            )
        }
        advanceUi(32)
        assertTrue(compactionTransition.isVisibleOrTransitioning)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(0)

        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        settleUi()
        assertFalse(compactionTransition.isVisibleOrTransitioning)
        assertFalse(baseOccluded)
        assertFalse(baseNavIsolated)
        compose.onAllNodesWithText(Strings.fileDownloadConfirmTitle()).assertCountEquals(1)
        compose
            .onNodeWithText(
                Strings.fileDownloadConfirmSummary(
                    "after-exit.bin",
                    formatBytes(512L),
                    "/srv/after-exit.bin",
                ),
            )
            .assertIsDisplayed()
    }
}
