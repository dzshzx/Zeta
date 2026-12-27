package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import android.content.Context
import android.net.Uri
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ApkOpenBlockedException
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.MAX_PREVIEW_FILE_BYTES
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.withTestDir
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.Text

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class FilePreviewFlowTest : ComposeUiTest() {
    private val bridges = mutableListOf<HubBridge>()
    private val transports = mutableListOf<InMemoryHubTransport>()

    @After
    fun tearDown() {
        bridges.forEach { it.close() }
        transports.forEach { it.shutdown() }
    }

    @Test
    fun artifactsPageDisplaysHtmlPdfBadgesPromptsDownloadOnOtherChipAndKeepsLongPressCopy() {
        val html =
            ArtifactInfo(
                name = "report.html",
                path = "/tmp/report.html",
                kind = ArtifactKind.HTML,
                group = ArtifactGroup.DOCUMENT,
                size = 2048L,
                preview = "Weekly Summary Dashboard",
            )
        val largePdf =
            ArtifactInfo(
                name = "huge.pdf",
                path = "/tmp/huge.pdf",
                kind = ArtifactKind.PDF,
                group = ArtifactGroup.DOCUMENT,
                size = MAX_PREVIEW_FILE_BYTES + 1024L,
            )
        val binary =
            ArtifactInfo(
                name = "dataset.xlsx",
                path = "/tmp/dataset.xlsx",
                kind = ArtifactKind.BINARY,
                group = ArtifactGroup.OTHER,
                size = 4096L,
            )

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalBackend provides Fixtures.workstation.id) {
                    ArtifactsPage(
                        artifacts = listOf(html, largePdf, binary),
                        read = { null },
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText("dataset.xlsx"))
        advanceUi(500)

        compose.onNodeWithText(Strings.filePreviewHtmlBadge()).assertIsDisplayed()
        compose.onNodeWithText("Weekly Summary Dashboard").assertIsDisplayed()
        compose.onNodeWithText(Strings.filePreviewPdfBadge()).assertIsDisplayed()
        compose.onNodeWithText("huge.pdf").assertIsDisplayed()

        // 点击其他文件芯片弹出下载/直接打开确认弹窗（非 APK 同时提供直接打开与另存为）
        compose.onNodeWithText("dataset.xlsx").performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        compose.onNodeWithText(Strings.fileOpenDirectAction()).assertIsDisplayed()
        compose.onNodeWithText(Strings.fileSaveAsAction()).assertIsDisplayed()
        compose
            .onNodeWithText(
                Strings.fileDownloadConfirmSummary(
                    "dataset.xlsx",
                    formatBytes(4096L),
                    "/tmp/dataset.xlsx",
                ),
            )
            .assertIsDisplayed()

        // 关闭弹窗后，长按仍保留复制路径菜单
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        advanceUi(500)
        compose.onNodeWithText("dataset.xlsx").performTouchInput { longClick() }
        awaitNodes(hasText(Strings.chatCopyFilePath()))
        compose.onNodeWithText(Strings.chatCopyFilePath()).performClick()
        advanceUi(500)
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        assertEquals("/tmp/dataset.xlsx", clipboard.primaryClip?.getItemAt(0)?.text?.toString())

        // 超大 PDF 点击也应弹出超限下载确认
        compose.onNodeWithText("huge.pdf").performClick()
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        compose
            .onNodeWithText(
                Strings.fileDownloadTooLargeSummary(formatBytes(largePdf.size), "/tmp/huge.pdf"),
            )
            .assertIsDisplayed()
    }

    @Test
    fun markdownFileLinkDispatchesToLocalOpenFileLinkWhenProvidedAndKeepsLongPressMenu() {
        val openedFiles = mutableListOf<FileLinkTarget>()
        lateinit var context: Context
        compose.mainClock.autoAdvance = false
        compose.setContent {
            context = LocalContext.current
            ZetaTheme {
                CompositionLocalProvider(LocalOpenFileLink provides { openedFiles += it }) {
                    Scaffold {
                        Box(
                            Modifier.fillMaxSize().padding(top = 80.dp, start = 20.dp, end = 20.dp),
                        ) {
                            StaticMarkdown(
                                content = "[查看表格](file:///srv/out/report.xlsx)",
                                tone = MarkdownTone.Answer,
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                    }
                }
            }
        }
        awaitNodes(
            SemanticsMatcher("has link annotation") { node ->
                node.config.getOrNull(SemanticsProperties.Text)?.any {
                    it.getLinkAnnotations(0, it.length).isNotEmpty()
                } == true
            },
        )
        advanceUi(400)

        compose.onNodeWithText("查看表格").performTouchInput { click(Offset(28f, 16f)) }
        advanceUi(400)
        assertEquals(listOf(FileLinkTarget("/srv/out/report.xlsx")), openedFiles)

        // 长按仍保留复制路径与复制文件名而不触发打开
        compose.onNodeWithText("查看表格").performTouchInput { longClick(Offset(28f, 16f)) }
        awaitNodes(hasText(Strings.chatCopyFilePath()))
        compose.onNodeWithText(Strings.chatCopyFilePath()).performClick()
        advanceUi(400)
        assertEquals(1, openedFiles.size)
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        assertEquals(
            "/srv/out/report.xlsx",
            cm.primaryClip?.getItemAt(0)?.coerceToText(context)?.toString(),
        )

        compose.onNodeWithText("查看表格").performTouchInput { longClick(Offset(28f, 16f)) }
        awaitNodes(hasText(Strings.chatCopyFileName()))
        compose.onNodeWithText(Strings.chatCopyFileName()).performClick()
        advanceUi(400)
        assertEquals(1, openedFiles.size)
        assertEquals(
            "report.xlsx",
            cm.primaryClip?.getItemAt(0)?.coerceToText(context)?.toString(),
        )
    }

    @Test
    fun binaryReadReplacesTextPreviewWithDownloadConfirmation() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.read") {
            buildJsonObject {
                put("size", 8192L)
                put("binary", true)
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    val host = rememberFilePreviewHost(Fixtures.workstation.id)
                    androidx.compose.runtime.LaunchedEffect(host) {
                        host.openDocument =
                            RemoteDocumentTarget(
                                "data.bin",
                                Fixtures.workstation.id,
                                "/srv/data.bin",
                                8192L,
                                ArtifactKind.TEXT,
                                "text/plain",
                            )
                    }
                    CompositionLocalProvider(LocalFilePreviewHost provides host) {
                        MiuixPage(
                            title = "测试",
                            onBack = {},
                            dialogs = {
                                if (!host.hasOverlayOpen) FilePreviewDialogs(host)
                            },
                        ) {}
                        FilePreviewOverlays(host)
                    }
                }
            }
        }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi()
        compose.onNodeWithText(Strings.fileOpenDirectAction()).assertIsDisplayed()
        compose.onNodeWithText(Strings.fileSaveAsAction()).assertIsDisplayed()
    }

    @Test
    fun previewWithoutPathOnlyShowsMenuAfterRetryObtainsContent() {
        val doc =
            ArtifactInfo(
                name = "notes.txt",
                size = 5L,
                kind = ArtifactKind.TEXT,
                group = ArtifactGroup.DOCUMENT,
            )
        val content =
            ArtifactContent(
                name = doc.name,
                content = "notes",
                size = doc.size,
                kind = doc.kind,
            )
        val loaded = AtomicBoolean(false)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ArtifactDocumentPage(
                    item = doc,
                    read = { if (loaded.getAndSet(true)) content else null },
                    onBack = {},
                )
            }
        }
        awaitNodes(hasText(Strings.commonRetry()))
        compose.onNodeWithContentDescription(Strings.componentsMore()).assertDoesNotExist()
        compose.onNodeWithText(Strings.fileOpenWithOtherApp()).assertDoesNotExist()
        compose.onNodeWithText(Strings.commonRetry()).performClick()
        awaitNodes(hasText("notes"))
        advanceUi()
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi()
        compose.onNodeWithText(Strings.chatCopyFilePath()).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatCopyFileName()).assertDoesNotExist()
        compose.onNodeWithText(Strings.markdownCopyAll()).assertIsDisplayed()
    }

    @Test
    fun failedPreviewKeepsRetryWhenAnotherAppCanOpenTheCachedFile() {
        val cached = mutableStateOf(false)
        var retries = 0
        var opens = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = true) {
                FilePreviewFailure(
                    message = Strings.filePreviewPdfLoadFailed(),
                    modifier = Modifier,
                    onRetry = { retries++ },
                    onOpenOther = if (cached.value) ({ opens++ }) else null,
                )
            }
        }
        advanceUi()
        compose.onNodeWithText(Strings.fileOpenWithOtherApp()).assertDoesNotExist()
        compose.onNodeWithText(Strings.commonRetry()).performClick()
        cached.value = true
        advanceUi()
        compose.onNodeWithText(Strings.commonRetry()).performClick()
        compose.onNodeWithText(Strings.fileOpenWithOtherApp()).performClick()
        assertEquals(2, retries)
        assertEquals(1, opens)
    }

    @Test
    fun remoteArtifactDocumentPageLoadsViaHubFilesReadAndExposesExportMenu() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.read") {
            buildJsonObject {
                put("size", 24L)
                put("truncated", false)
                put("text", "# Remote Title\n\nBody text line")
                put("binary", false)
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    ArtifactDocumentPage(
                        target =
                            RemoteDocumentTarget(
                                title = "readme.md",
                                backend = Fixtures.workstation.id,
                                path = "/srv/readme.md",
                                size = 24L,
                                kind = ArtifactKind.MARKDOWN,
                                mime = "text/markdown",
                            ),
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText("Body text line"))
        advanceUi(400)

        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi(500)
        compose.onNodeWithText(Strings.fileSaveToDevice()).assertIsDisplayed()
        compose.onNodeWithText(Strings.fileOpenWithOtherApp()).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatShare()).assertIsDisplayed()
    }

    @Test
    fun switchingLocalFileUpdatesRemoteDocumentAndCsvPreviews() {
        withTestDir("local-preview-switch") { dir ->
            val docOne = java.io.File(dir, "one.md").apply { writeText("# First Markdown Doc") }
            val docTwo = java.io.File(dir, "two.kt").apply { writeText("fun secondDoc() = 2") }
            val csvOne = java.io.File(dir, "a.csv").apply { writeText("Col\nAlphaRow\n") }
            val csvTwo = java.io.File(dir, "b.csv").apply { writeText("Col\nBetaRow\n") }

            val docTarget =
                mutableStateOf(
                    RemoteDocumentTarget(
                        title = "one.md",
                        backend = Fixtures.workstation.id,
                        path = "",
                        size = docOne.length(),
                        kind = ArtifactKind.MARKDOWN,
                        localFile = docOne,
                    ),
                )
            val csvTarget =
                mutableStateOf(
                    CsvPreviewTarget(
                        title = "a.csv",
                        backend = Fixtures.workstation.id,
                        path = "",
                        size = csvOne.length(),
                        localFile = csvOne,
                    ),
                )

            compose.mainClock.autoAdvance = false
            compose.setContent {
                ZetaTheme(darkTheme = false) {
                    Box(Modifier.fillMaxSize()) {
                        ArtifactDocumentPage(target = docTarget.value, onBack = {})
                        CsvPreviewPage(target = csvTarget.value, onBack = {})
                    }
                }
            }
            awaitNodes(hasText("First Markdown Doc"))
            awaitNodes(hasText("AlphaRow"))
            advanceUi(300)

            docTarget.value =
                RemoteDocumentTarget(
                    title = "two.kt",
                    backend = Fixtures.workstation.id,
                    path = "",
                    size = docTwo.length(),
                    kind = ArtifactKind.TEXT,
                    localFile = docTwo,
                )
            csvTarget.value =
                CsvPreviewTarget(
                    title = "b.csv",
                    backend = Fixtures.workstation.id,
                    path = "",
                    size = csvTwo.length(),
                    localFile = csvTwo,
                )

            awaitNodes(hasText("fun secondDoc() = 2"))
            awaitNodes(hasText("BetaRow"))
            compose.onNodeWithText("First Markdown Doc").assertDoesNotExist()
            compose.onNodeWithText("AlphaRow").assertDoesNotExist()
        }
    }

    @Test
    fun sentVideoFileChipOpensMediaPreviewViaFilePreviewHost() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.stat") { params ->
            buildJsonObject {
                put("path", params["path"]?.jsonPrimitive?.content.orEmpty())
                put("name", "sent-clip.mp4")
                put("dir", false)
                put("size", 1024L)
                put("mtime", 100L)
                put("kind", ArtifactKind.VIDEO)
                put("mime", "video/mp4")
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        lateinit var host: FilePreviewHostState
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    host = rememberFilePreviewHost(Fixtures.workstation.id)
                    CompositionLocalProvider(LocalFilePreviewHost provides host) {
                        Scaffold {
                            Box(Modifier.fillMaxSize().padding(top = 60.dp)) {
                                UserBubble(
                                    item =
                                        UserItem(
                                            id = "u-video",
                                            text = "看下这个视频",
                                            files = listOf("/srv/uploads/sent-clip.mp4"),
                                        ),
                                )
                            }
                        }
                    }
                }
            }
        }
        advanceUi(300)
        compose.onNodeWithText("sent-clip.mp4").assertIsDisplayed().performClick()
        awaitUi { host.openMedia != null }
        assertEquals(true, host.openMedia?.isVideo)
        assertEquals("/srv/uploads/sent-clip.mp4", host.openMedia?.path)
    }

    @Test
    fun resolveMediaPlaybackSourcePrefersLocalFileAndContentUriAndFallsBackOnMissingUri() {
        withTestDir("media-source") { dir ->
            val video = java.io.File(dir, "sample.mp4").apply { writeBytes(ByteArray(16)) }
            val fileState =
                resolveMediaPlaybackSource(
                    context = app,
                    hub = null,
                    target =
                        MediaPreviewTarget(
                            title = "sample.mp4",
                            backend = Fixtures.workstation.id,
                            path = "",
                            isVideo = true,
                            localUri = Uri.fromFile(video),
                        ),
                )
            assertEquals(
                PreviewState.Ready(MediaPlaybackSource.LocalFile(video)),
                fileState,
            )

            val sharedDir = PreviewFileCache.cacheDir(app).apply { mkdirs() }
            val sharedVideo =
                java.io.File(sharedDir, "picked-preview.mp4").apply { writeBytes(ByteArray(24)) }
            try {
                val contentUri =
                    androidx.core.content.FileProvider.getUriForFile(
                        app,
                        AppVariant.current.authority("images"),
                        sharedVideo,
                    )
                val contentState =
                    resolveMediaPlaybackSource(
                        context = app,
                        hub = null,
                        target =
                            MediaPreviewTarget(
                                title = "picked-preview.mp4",
                                backend = Fixtures.workstation.id,
                                path = "",
                                isVideo = true,
                                localUri = contentUri,
                            ),
                    )
                assertEquals(
                    PreviewState.Ready(MediaPlaybackSource.LocalUri(contentUri)),
                    contentState,
                )
            } finally {
                sharedVideo.delete()
            }

            val missingFile = java.io.File(dir, "missing.mp4")
            val missingNoFallback =
                resolveMediaPlaybackSource(
                    context = app,
                    hub = null,
                    target =
                        MediaPreviewTarget(
                            title = "missing.mp4",
                            backend = Fixtures.workstation.id,
                            path = "",
                            isVideo = true,
                            localUri = Uri.fromFile(missingFile),
                        ),
                )
            assertTrue(missingNoFallback is PreviewState.Failed)

            val missingWithFallback =
                resolveMediaPlaybackSource(
                    context = app,
                    hub = null,
                    target =
                        MediaPreviewTarget(
                            title = "missing.mp4",
                            backend = Fixtures.workstation.id,
                            path = "",
                            isVideo = true,
                            localFile = video,
                            localUri = Uri.fromFile(missingFile),
                        ),
                )
            assertEquals(
                PreviewState.Ready(MediaPlaybackSource.LocalFile(video)),
                missingWithFallback,
            )

            val unreadableContent =
                Uri.parse(
                    "content://media/picker/0/com.android.providers.media.photopicker/media/42",
                )
            val unreadableState =
                resolveMediaPlaybackSource(
                    context = app,
                    hub = null,
                    target =
                        MediaPreviewTarget(
                            title = "gone.mp4",
                            backend = Fixtures.workstation.id,
                            path = "",
                            isVideo = true,
                            localUri = unreadableContent,
                        ),
                )
            assertTrue(unreadableState is PreviewState.Failed)

            val apkUri = Uri.parse("content://example.provider/files/installer.apk")
            val apkResult = FileExport.openUriWithOtherApp(app, apkUri, mime = null, fileName = "")
            assertTrue(apkResult.exceptionOrNull() is ApkOpenBlockedException)

            val missingFileOpen =
                FileExport.openUriWithOtherApp(app, Uri.fromFile(missingFile), "video/mp4")
            assertTrue(missingFileOpen.isFailure)
        }
    }

    @Test
    fun diffThenDocumentStacksInOrderAndBackClosesSequentially() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.read") {
            buildJsonObject {
                put("size", 28L)
                put("truncated", false)
                put("text", "Document body above diff")
                put("binary", false)
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        lateinit var host: FilePreviewHostState
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    host = rememberFilePreviewHost(Fixtures.workstation.id)
                    CompositionLocalProvider(LocalFilePreviewHost provides host) {
                        Box(Modifier.fillMaxSize()) {
                            ProvidePageOcclusion(
                                occluded = { host.occludesUnderlying },
                                isolateNavigation = { host.hasVisibleOverlay },
                            ) {
                                MiuixPage(title = "RootHost", onBack = {}) {
                                    item { Text("UnderlyingRoot") }
                                }
                            }
                            FilePreviewOverlays(host)
                        }
                    }
                }
            }
        }
        awaitNodes(hasText("UnderlyingRoot"))
        advanceUi()

        val diff =
            FileDiff(
                created = false,
                path = "/srv/sample.kt",
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(
                                DiffLine(
                                    kind = DiffKind.Added,
                                    text = "val addedInDiff = 42",
                                    newLine = 1,
                                ),
                            ),
                        ),
                    ),
            )
        compose.runOnIdle { host.openDiff = diff }
        awaitNodes(hasText("sample.kt"))
        advanceUi()
        assertEquals(listOf(PreviewKind.Diff), host.stackPages)
        assertEquals(PreviewKind.Diff, host.topStackKind)
        assertTrue(host.occludesUnderlying)

        compose.runOnIdle {
            host.openDocument =
                RemoteDocumentTarget(
                    title = "notes.md",
                    backend = Fixtures.workstation.id,
                    path = "/srv/notes.md",
                    size = 28L,
                    kind = ArtifactKind.TEXT,
                    mime = "text/plain",
                )
        }
        awaitNodes(hasText("Document body above diff"))
        advanceUi()
        assertEquals(listOf(PreviewKind.Diff, PreviewKind.Document), host.stackPages)
        assertEquals(PreviewKind.Document, host.topStackKind)
        compose.onNodeWithText("notes.md").assertIsDisplayed()
        compose.onNodeWithText("Document body above diff").assertIsDisplayed()

        // 首次返回关闭栈顶 Document，露出下层 Diff
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi()
        assertNull(host.openDocument)
        assertEquals(diff, host.openDiff)
        assertEquals(listOf(PreviewKind.Diff), host.stackPages)
        assertEquals(PreviewKind.Diff, host.topStackKind)
        compose.onNodeWithText("sample.kt").assertIsDisplayed()
        compose.onNodeWithText("Document body above diff").assertDoesNotExist()

        // 第二次返回关闭 Diff，回到根页面并解除遮挡
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi()
        assertNull(host.openDiff)
        assertEquals(emptyList<PreviewKind>(), host.stackPages)
        assertNull(host.topStackKind)
        assertFalse(host.hasOverlayOpen)
        assertFalse(host.hasVisibleOverlay)
        assertFalse(host.occludesUnderlying)
        compose.onNodeWithText("UnderlyingRoot").assertIsDisplayed()
    }

    @Test
    fun sameDocumentLineJumpUpdatesHighlightWithoutReloading() {
        val readCalls = AtomicInteger(0)
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.read") {
            readCalls.incrementAndGet()
            buildJsonObject {
                put("size", 28L)
                put("truncated", false)
                put("text", "line1\nline2\nline3\nline4")
                put("binary", false)
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        lateinit var host: FilePreviewHostState
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    host = rememberFilePreviewHost(Fixtures.workstation.id)
                    CompositionLocalProvider(LocalFilePreviewHost provides host) {
                        Box(Modifier.fillMaxSize()) { FilePreviewOverlays(host) }
                    }
                }
            }
        }
        advanceUi()

        val initial =
            RemoteDocumentTarget(
                title = "jump.kt",
                backend = Fixtures.workstation.id,
                path = "/srv/jump.kt",
                size = 28L,
                kind = ArtifactKind.TEXT,
                mime = "text/plain",
                startLine = 1,
                endLine = 1,
            )
        compose.runOnIdle { host.openDocument = initial }
        awaitNodes(hasText("line1"))
        advanceUi()
        assertEquals(1, readCalls.get())
        compose.onNodeWithText(Strings.filePreviewLineSingle(1)).assertIsDisplayed()

        // 同文件换目标行号：仅刷新高亮与副标题，不重新请求 files.read
        compose.runOnIdle { host.openDocument = initial.copy(startLine = 3, endLine = 4) }
        advanceUi()
        compose.onNodeWithText(Strings.filePreviewLineRange(3, 4)).assertIsDisplayed()
        assertEquals(1, readCalls.get())
        assertEquals(listOf(PreviewKind.Document), host.stackPages)
    }

    @Test
    fun downloadConfirmationInsideStackedPreviewMountsOnceViaScaffoldExtraDialogs() {
        withTestDir("stacked-preview-download") { dir ->
            val docFile = java.io.File(dir, "readme.txt").apply { writeText("Preview doc body") }
            val diff =
                FileDiff(
                    created = false,
                    path = "/srv/change.kt",
                    numbered = true,
                    hunks =
                        listOf(
                            DiffHunk(
                                listOf(
                                    DiffLine(
                                        kind = DiffKind.Added,
                                        text = "val x = 1",
                                        newLine = 1,
                                    ),
                                ),
                            ),
                        ),
                )

            lateinit var host: FilePreviewHostState
            compose.mainClock.autoAdvance = false
            compose.setContent {
                ZetaTheme(darkTheme = false) {
                    host = rememberFilePreviewHost(Fixtures.workstation.id)
                    CompositionLocalProvider(LocalFilePreviewHost provides host) {
                        Box(Modifier.fillMaxSize()) {
                            MiuixPage(
                                title = "RootHost",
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
            advanceUi()

            // 1. 单层无散挂的 Diff 预览页内触发下载确认，经 LocalScaffoldExtraDialogs 单次挂载
            compose.runOnIdle { host.openDiff = diff }
            awaitNodes(hasText("change.kt"))
            advanceUi()

            compose.runOnIdle {
                host.promptDownload(
                    path = "/srv/first.bin",
                    name = "first.bin",
                    size = 2048L,
                    mime = "application/octet-stream",
                    tooLargeForPreview = false,
                )
            }
            awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
            advanceUi()
            assertEquals(
                1,
                compose
                    .onAllNodes(hasText(Strings.fileDownloadConfirmTitle()))
                    .fetchSemanticsNodes()
                    .size,
            )
            compose.onNodeWithText(Strings.commonCancel()).performClick()
            advanceUi()
            assertNull(host.pendingDownload)

            // 2. 叠压 Document 到 Diff 上方后再次触发下载确认，仍只由栈顶 Document 单次挂载、绝不双挂
            compose.runOnIdle {
                host.openDocument =
                    RemoteDocumentTarget(
                        title = "readme.txt",
                        backend = Fixtures.workstation.id,
                        path = "",
                        size = docFile.length(),
                        kind = ArtifactKind.TEXT,
                        localFile = docFile,
                    )
            }
            awaitNodes(hasText("Preview doc body"))
            advanceUi()
            assertEquals(listOf(PreviewKind.Diff, PreviewKind.Document), host.stackPages)

            compose.runOnIdle {
                host.promptDownload(
                    path = "/srv/second.bin",
                    name = "second.bin",
                    size = 4096L,
                    mime = "application/octet-stream",
                    tooLargeForPreview = false,
                )
            }
            awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
            advanceUi()
            assertEquals(
                1,
                compose
                    .onAllNodes(hasText(Strings.fileDownloadConfirmTitle()))
                    .fetchSemanticsNodes()
                    .size,
            )
            compose
                .onNodeWithText(
                    Strings.fileDownloadConfirmSummary(
                        "second.bin",
                        formatBytes(4096L),
                        "/srv/second.bin",
                    ),
                )
                .assertIsDisplayed()
        }
    }

    @Test
    fun viewingImageDoesNotOccludeUnderlyingWhileCountingAsVisibleOverlay() {
        lateinit var host: FilePreviewHostState
        var underlyingOccluded = true
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                host = rememberFilePreviewHost(Fixtures.workstation.id)
                Box(Modifier.fillMaxSize()) {
                    ProvidePageOcclusion(
                        occluded = { host.occludesUnderlying },
                        isolateNavigation = { host.hasVisibleOverlay },
                    ) {
                        underlyingOccluded = LocalPageOccluded.current
                        MiuixPage(title = "RootHost", onBack = {}) {}
                    }
                    FilePreviewOverlays(host)
                }
            }
        }
        advanceUi()
        assertFalse(underlyingOccluded)

        compose.runOnIdle { host.openImage(FileImage("/srv/photo.png", 100L, 1024L)) }
        advanceUi()
        assertTrue(host.hasOverlayOpen)
        assertTrue(host.hasVisibleOverlay)
        assertFalse(host.occludesUnderlying)
        assertFalse(underlyingOccluded)

        compose.runOnIdle { host.viewingImage = null }
        advanceUi()
        assertFalse(host.hasOverlayOpen)
        assertFalse(host.hasVisibleOverlay)
        assertFalse(host.occludesUnderlying)
    }
}
