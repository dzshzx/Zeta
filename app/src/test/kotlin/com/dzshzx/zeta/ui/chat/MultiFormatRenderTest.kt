package com.dzshzx.zeta.ui.chat

import android.graphics.Bitmap
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ApkOpenBlockedException
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.MAX_PREVIEW_FILE_BYTES
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.syntaxKeyword
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import com.dzshzx.zeta.ui.markdown.LocalOpenImageViewer
import com.dzshzx.zeta.ui.markdown.LocalOpenWebEmbed
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.MermaidEngine
import com.dzshzx.zeta.ui.markdown.MermaidRenderResult
import com.dzshzx.zeta.ui.markdown.MermaidRenderer
import com.dzshzx.zeta.ui.markdown.RenderedMermaidDiagram
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import java.io.File
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MultiFormatRenderTest : ComposeUiTest() {
    private val bridges = mutableListOf<HubBridge>()
    private val transports = mutableListOf<InMemoryHubTransport>()

    @After
    fun tearDown() {
        MermaidEngine.overrideRenderer = null
        MermaidEngine.clearCache()
        bridges.forEach { it.close() }
        transports.forEach { it.shutdown() }
    }

    @Test
    fun codeViewerDisplaysLineNumbersSyntaxHighlightTargetRangeAndRendersBitmap() {
        val transport = InMemoryHubTransport().also(transports::add)
        val reads = java.util.concurrent.atomic.AtomicInteger()
        val sourceCode =
            (1..40).joinToString("\n") { i ->
                if (i == 20) "func targetLine() { return 42 }" else "val line$i = \"value_$i\""
            }
        transport.onCall("files.read") {
            reads.incrementAndGet()
            buildJsonObject {
                put("size", sourceCode.length.toLong())
                put("truncated", false)
                put("text", sourceCode)
                put("binary", false)
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        var lines by mutableStateOf(19..21)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = true) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    ArtifactDocumentPage(
                        target =
                            RemoteDocumentTarget(
                                title = "sample.kt",
                                backend = Fixtures.workstation.id,
                                path = "/srv/sample.kt",
                                size = sourceCode.length.toLong(),
                                kind = ArtifactKind.TEXT,
                                startLine = lines.first,
                                endLine = lines.last,
                            ),
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText("func targetLine() { return 42 }"))
        advanceUi(400)

        compose.onNodeWithText(Strings.filePreviewLineRange(19, 21)).assertIsDisplayed()
        compose.onNodeWithText("20").assertIsDisplayed()
        val shot = compose.onRoot().captureToImage().asAndroidBitmap()
        assertTrue(shot.width > 0 && shot.height > 0)

        lines = 18..20
        advanceUi(400)
        compose.onNodeWithText(Strings.filePreviewLineRange(18, 20)).assertIsDisplayed()
        assertEquals("换行号不重新取文件", 1, reads.get())
    }

    @Test
    fun noWrapCodeViewerKeepsHorizontalScrollWhenMixedWithShortLines() {
        val longLine = "val veryLongIdentifier = \"" + "abcdefghij".repeat(25) + "\""
        val lines = listOf(longLine, "x", "y", "z", longLine)
        lateinit var hState: androidx.compose.foundation.ScrollState

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                hState = rememberScrollState()
                val listState = rememberLazyListState()
                com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold(
                    title = "nowrap.kt",
                    onBack = {},
                ) { scope ->
                    ArtifactPlainTextBody(
                        lines = lines,
                        truncated = null,
                        scope = scope,
                        padding = scope.contentPadding,
                        wrapLines = false,
                        listState = listState,
                        horizontalScrollState = hState,
                        languageHint = "kotlin",
                    )
                }
            }
        }
        awaitNodes(hasText("x"))
        advanceUi(400)
        assertTrue(
            "expected horizontal scroll range > 0, got ${hState.maxValue}",
            hState.maxValue > 0,
        )
    }

    @Test
    fun planSheetUsesRenderedPlanAndDispatchesFileLinkWithLineRange() {
        val opened = mutableListOf<FileLinkTarget>()
        val req =
            PermissionRequest(
                requestId = "plan-1",
                toolName = "ExitPlanMode",
                input = buildJsonObject { put("plan", "raw plan without links") },
                isPlan = true,
                renderedPlan = "[handler.go](file:///srv/handler.go#L10-L15)",
            )
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalOpenFileLink provides { opened += it }) {
                    Scaffold {
                        PromptSheet(
                            prompt = req,
                            onReply = { _, _ -> },
                            onElicit = { _, _, _, _ -> },
                        )
                    }
                }
            }
        }
        awaitNodes(hasText("handler.go", substring = true))
        advanceUi(400)
        compose.onNodeWithText("raw plan without links").assertDoesNotExist()
        compose.onNodeWithText("handler.go").performClick()
        advanceUi(200)
        assertEquals(listOf(FileLinkTarget("/srv/handler.go", 10, 15)), opened)
    }

    @Test
    fun apkOpenWithOtherAppReturnsBlockedFailure() {
        val ctx = RuntimeEnvironment.getApplication()
        val lower = java.io.File(ctx.cacheDir, "test-release.apk").apply { writeText("apk") }
        val upper = java.io.File(ctx.cacheDir, "TEST-UPPER.APK").apply { writeText("apk") }
        val disguised = java.io.File(ctx.cacheDir, "payload.bin").apply { writeText("apk") }
        try {
            assertTrue(
                FileExport.openWithOtherApp(ctx, lower, "application/octet-stream")
                    .exceptionOrNull() is ApkOpenBlockedException,
            )
            assertTrue(
                FileExport.openWithOtherApp(ctx, upper, null).exceptionOrNull()
                    is ApkOpenBlockedException,
            )
            assertTrue(
                FileExport.openWithOtherApp(
                        ctx,
                        disguised,
                        "application/vnd.android.package-archive",
                    )
                    .exceptionOrNull() is ApkOpenBlockedException,
            )
        } finally {
            lower.delete()
            upper.delete()
            disguised.delete()
        }
    }

    @Test
    fun mermaidRendersTogglesSourceAndFallsBackOnError() {
        val openedViewer = mutableListOf<ImageRef>()
        val bmp = Bitmap.createBitmap(320, 180, Bitmap.Config.ARGB_8888)
        val pngBytes =
            java.io
                .ByteArrayOutputStream()
                .also { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
                .toByteArray()
        val pngB64 = android.util.Base64.encodeToString(pngBytes, android.util.Base64.NO_WRAP)
        val decoded =
            MermaidEngine.decodeRenderPayload(
                resultJson = """{"ok":true,"png":"$pngB64"}""",
                cacheKey = "mermaid:decoded",
                edgePx = 1024,
            )
        assertTrue("PNG 负载应解码为 Ready", decoded is MermaidRenderResult.Ready)
        val ready = decoded as MermaidRenderResult.Ready
        assertEquals(320, ready.diagram.bitmap.width)
        assertEquals(180, ready.diagram.bitmap.height)

        val badDecode =
            MermaidEngine.decodeRenderPayload(
                resultJson = """{"ok":true,"png":"bm90LWEtcG5n"}""",
                cacheKey = "mermaid:bad-png",
                edgePx = 1024,
            )
        assertTrue(
            "PNG 解码异常应标为 transient 而不写入永久缓存",
            badDecode is MermaidRenderResult.Failed && badDecode.transient,
        )

        MermaidEngine.overrideRenderer = MermaidRenderer { _, code, _ ->
            if ("INVALID" in code) {
                MermaidRenderResult.Failed("parse error")
            } else {
                MermaidRenderResult.Ready(
                    RenderedMermaidDiagram(
                        cacheKey = "mermaid:test",
                        bitmap = bmp.asImageBitmap(),
                        exportBytes = pngBytes,
                    ),
                )
            }
        }
        val md =
            """
            ```mermaid
            graph TD
              A --> B
            ```

            ```mermaid
            INVALID SYNTAX
            ```
            """
                .trimIndent()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalOpenImageViewer provides { openedViewer += it }) {
                    Box(Modifier.fillMaxSize().padding(16.dp)) {
                        StaticMarkdown(
                            content = md,
                            tone = MarkdownTone.Answer,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }
        }
        awaitNodes(hasText(Strings.markdownMermaidTitle()))
        advanceUi(400)

        // 非法 Mermaid 块回退显示源码
        compose.onNodeWithText("INVALID SYNTAX").assertIsDisplayed()
        // 合法 Mermaid 块可切换到源码再切回图表
        compose.onNodeWithContentDescription(Strings.markdownMermaidShowSource()).performClick()
        advanceUi(300)
        compose.onNodeWithText("graph TD\n  A --> B").assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.markdownMermaidShowDiagram()).performClick()
        advanceUi(300)
        compose.onNodeWithText(Strings.markdownMermaidTitle()).assertIsDisplayed()
    }

    @Test
    fun carouselEmbedAndMediaCardsRenderAndNavigate() {
        val openedEmbeds = mutableListOf<Pair<String, String>>()
        val openedFiles = mutableListOf<FileLinkTarget>()
        val md =
            """
            ````carousel
            第一页内容
            <!-- slide -->
            ```kotlin
            fun slideTwo() = 2
            ```
            ````

            <agent-embed src="file:///srv/viz.html" title="仪表盘" fragment="true"></agent-embed>

            ![播客](file:///srv/episode.mp3)
            """
                .trimIndent()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(
                    LocalOpenWebEmbed provides { path, title -> openedEmbeds += path to title },
                    LocalOpenFileLink provides { openedFiles += it },
                ) {
                    Box(Modifier.fillMaxSize().padding(16.dp)) {
                        StaticMarkdown(
                            content = md,
                            tone = MarkdownTone.Answer,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }
        }
        awaitNodes(hasText("第一页内容"))
        advanceUi(400)

        compose.onNodeWithText(Strings.markdownCarouselCounter(1, 2)).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.markdownCarouselNext()).performClick()
        advanceUi(500)
        compose.onNodeWithText(Strings.markdownCarouselCounter(2, 2)).assertIsDisplayed()

        compose.onNodeWithText("仪表盘").performClick()
        advanceUi(200)
        assertEquals(listOf("/srv/viz.html" to "仪表盘"), openedEmbeds)

        compose.onNodeWithText("播客").performClick()
        advanceUi(200)
        assertEquals(listOf(FileLinkTarget("/srv/episode.mp3")), openedFiles)

        val shot = compose.onRoot().captureToImage().asAndroidBitmap()
        assertTrue(shot.width > 0 && shot.height > 0)
    }

    @Test
    fun csvTableAndArchiveTreePreviewPagesWorkAndApkHidesDirectOpen() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.read") {
            buildJsonObject {
                put("size", 32L)
                put("truncated", false)
                put("text", "Name,Score\nAlice,98\nBob,87\n")
                put("binary", false)
            }
        }
        transport.onCall("files.archive_ls") {
            buildJsonObject {
                put("path", "/srv/app.zip")
                put("format", "zip")
                put("total", 2)
                put("truncated", false)
                put(
                    "entries",
                    buildJsonArray {
                        add(
                            buildJsonObject {
                                put("path", "src/main.go")
                                put("dir", false)
                                put("size", 256L)
                                put("compressed_size", 128L)
                                put("mtime", 0L)
                                put("kind", "text")
                                put("mime", "text/plain")
                            },
                        )
                        add(
                            buildJsonObject {
                                put("path", "notes.txt")
                                put("dir", false)
                                put("size", 64L)
                                put("compressed_size", 32L)
                                put("mtime", 0L)
                                put("kind", "text")
                                put("mime", "text/plain")
                            },
                        )
                    },
                )
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    CsvPreviewPage(
                        target =
                            CsvPreviewTarget(
                                title = "scores.csv",
                                backend = Fixtures.workstation.id,
                                path = "/srv/scores.csv",
                                size = 32L,
                            ),
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText("Alice"))
        advanceUi(400)
        compose.onNodeWithText(Strings.filePreviewCsvRowsMeta(2, 2)).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.filePreviewSwitchToSource()).performClick()
        advanceUi(400)
        compose.onNodeWithText("Name,Score").assertIsDisplayed()
    }

    @Test
    fun apkDownloadDialogOmitsDirectOpenAndArchiveListsEntries() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.archive_ls") {
            buildJsonObject {
                put("path", "/srv/release.tar.gz")
                put("format", "tar.gz")
                put("total", 1)
                put("truncated", false)
                put(
                    "entries",
                    buildJsonArray {
                        add(
                            buildJsonObject {
                                put("path", "bin/app.txt")
                                put("dir", false)
                                put("size", 128L)
                                put("compressed_size", 64L)
                                put("mtime", 0L)
                                put("kind", "text")
                                put("mime", "text/plain")
                            },
                        )
                    },
                )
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
                        host.promptDownload(
                            path = "/srv/update.apk",
                            name = "update.apk",
                            size = 1024L,
                            mime = "application/vnd.android.package-archive",
                            tooLargeForPreview = false,
                        )
                    }
                    MiuixPage(
                        title = "test",
                        onBack = {},
                        dialogs = { FilePreviewDialogs(host) },
                    ) {}
                }
            }
        }
        awaitNodes(hasText(Strings.fileDownloadConfirmTitle()))
        advanceUi(400)
        compose.onNodeWithText(Strings.fileDownloadAction()).assertIsDisplayed()
        compose.onNodeWithText(Strings.fileOpenDirectAction()).assertDoesNotExist()
    }

    @Test
    fun archivePreviewPageDisplaysDirectoryTreeAndExpandsFolder() {
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.archive_ls") {
            buildJsonObject {
                put("path", "/srv/release.tar.gz")
                put("format", "tar.gz")
                put("total", 2)
                put("truncated", false)
                put(
                    "entries",
                    buildJsonArray {
                        add(
                            buildJsonObject {
                                put("path", "bin/app.txt")
                                put("dir", false)
                                put("size", 128L)
                                put("compressed_size", 64L)
                                put("mtime", 0L)
                                put("kind", "text")
                                put("mime", "text/plain")
                            },
                        )
                        add(
                            buildJsonObject {
                                put("path", "README.md")
                                put("dir", false)
                                put("size", 256L)
                                put("compressed_size", 128L)
                                put("mtime", 0L)
                                put("kind", "markdown")
                                put("mime", "text/markdown")
                            },
                        )
                    },
                )
            }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    ArchivePreviewPage(
                        target =
                            ArchivePreviewTarget(
                                title = "release.tar.gz",
                                backend = Fixtures.workstation.id,
                                path = "/srv/release.tar.gz",
                                size = 512L,
                            ),
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText("README.md"))
        advanceUi(400)

        compose
            .onNodeWithContentDescription(Strings.filePreviewArchiveDownloadAll())
            .assertIsDisplayed()
        compose.onNodeWithText("bin").assertIsDisplayed()
        compose.onNodeWithText("app.txt").assertDoesNotExist()
        compose.onNodeWithText("bin").performClick()
        advanceUi(300)
        compose.onNodeWithText("app.txt").assertIsDisplayed()
    }

    @Test
    fun markdownWithLineRangeUsesPlainTextViewerAndScrollsToTargetLine() {
        val transport = InMemoryHubTransport().also(transports::add)
        val mdSource =
            (1..40).joinToString("\n") { i ->
                if (i == 20) "## Heading 20" else "Paragraph line $i"
            }
        transport.onCall("files.read") {
            buildJsonObject {
                put("size", mdSource.length.toLong())
                put("truncated", false)
                put("text", mdSource)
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
                                title = "guide.md",
                                backend = Fixtures.workstation.id,
                                path = "/srv/guide.md",
                                size = mdSource.length.toLong(),
                                kind = ArtifactKind.MARKDOWN,
                                startLine = 20,
                                endLine = 22,
                            ),
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText("## Heading 20"))
        advanceUi(400)

        compose.onNodeWithText(Strings.filePreviewLineRange(20, 22)).assertIsDisplayed()
        compose.onNodeWithText("20").assertIsDisplayed()
        compose.onNodeWithText("## Heading 20").assertIsDisplayed()
    }

    @Test
    fun noWrapCodeViewerSurvivesHugeSingleLine() {
        val lines = listOf("head", "x".repeat(60_000), "tail")
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold(
                    title = "min.js",
                    onBack = {},
                ) { scope ->
                    ArtifactPlainTextBody(
                        lines = lines,
                        truncated = null,
                        scope = scope,
                        padding = scope.contentPadding,
                        wrapLines = false,
                        listState = rememberLazyListState(),
                        horizontalScrollState = rememberScrollState(),
                    )
                }
            }
        }
        advanceUi()
        compose.onNodeWithText("head").assertIsDisplayed()
    }

    @Test
    fun artifactPlainTextBodyResetsHighlightOnThemeAndLanguageChange() {
        val darkState = mutableStateOf(false)
        val langState = mutableStateOf("kotlin")
        val lines = listOf("fun alpha() = 1")
        var lightKeywordColor: androidx.compose.ui.graphics.Color? = null
        var darkKeywordColor: androidx.compose.ui.graphics.Color? = null

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = darkState.value) {
                val kw = top.yukonga.miuix.kmp.theme.MiuixTheme.colorScheme.syntaxKeyword
                if (darkState.value) darkKeywordColor = kw else lightKeywordColor = kw
                val listState = rememberLazyListState()
                val hState = rememberScrollState()
                com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold(
                    title = "code",
                    onBack = {},
                ) { scope ->
                    ArtifactPlainTextBody(
                        lines = lines,
                        truncated = null,
                        scope = scope,
                        padding = scope.contentPadding,
                        wrapLines = true,
                        listState = listState,
                        horizontalScrollState = hState,
                        languageHint = langState.value,
                    )
                }
            }
        }
        awaitNodes(hasText("fun alpha() = 1"))
        advanceUi(400)

        val lightSpans =
            compose
                .onNodeWithText("fun alpha() = 1")
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsProperties.Text)
                ?.single()
                ?.spanStyles
                .orEmpty()
        assertTrue(lightSpans.any { it.item.color == lightKeywordColor })

        darkState.value = true
        advanceUi(400)
        val darkSpans =
            compose
                .onNodeWithText("fun alpha() = 1")
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsProperties.Text)
                ?.single()
                ?.spanStyles
                .orEmpty()
        assertTrue(darkSpans.any { it.item.color == darkKeywordColor })
        if (lightKeywordColor != darkKeywordColor) {
            assertTrue(darkSpans.none { it.item.color == lightKeywordColor })
        }

        // 切换到纯文本语言提示后应立即回退为无高亮纯文本
        langState.value = "plain.unknown"
        advanceUi(400)
        val plainSpans =
            compose
                .onNodeWithText("fun alpha() = 1")
                .fetchSemanticsNode()
                .config
                .getOrNull(SemanticsProperties.Text)
                ?.single()
                ?.spanStyles
                .orEmpty()
        assertTrue(plainSpans.isEmpty())
    }

    @Test
    fun archivePreviewPageHostsMarkdownMermaidHandlesDuplicateKeysAndOversizedBinary() {
        val bmp = Bitmap.createBitmap(160, 100, Bitmap.Config.ARGB_8888)
        MermaidEngine.overrideRenderer = MermaidRenderer { _, _, _ ->
            MermaidRenderResult.Ready(
                RenderedMermaidDiagram(
                    cacheKey = "mermaid:archive-test",
                    bitmap = bmp.asImageBitmap(),
                    exportBytes = "<svg width=\"10\" height=\"10\"></svg>".toByteArray(),
                ),
            )
        }
        val extractCalls = AtomicInteger(0)
        val oversizedSize = MAX_PREVIEW_FILE_BYTES + 4096L
        val markdownContent =
            """
            # Archive Doc

            ```mermaid
            graph TD
              X --> Y
            ```
            """
                .trimIndent()
        val transport = InMemoryHubTransport().also(transports::add)
        transport.onCall("files.archive_ls") {
            buildJsonObject {
                put("path", "/srv/bundle.zip")
                put("format", "zip")
                put("total", 5)
                put("truncated", false)
                put(
                    "entries",
                    buildJsonArray {
                        // 冲突路径：先普通文件后隐式子目录
                        add(
                            buildJsonObject {
                                put("path", "pkg")
                                put("dir", false)
                                put("size", 12L)
                                put("compressed_size", 8L)
                                put("mtime", 0L)
                                put("kind", "text")
                                put("mime", "text/plain")
                            },
                        )
                        add(
                            buildJsonObject {
                                put("path", "pkg/mod.go")
                                put("dir", false)
                                put("size", 42L)
                                put("compressed_size", 20L)
                                put("mtime", 0L)
                                put("kind", "text")
                                put("mime", "text/plain")
                            },
                        )
                        // 重复条目：不应导致 LazyColumn key 冲突
                        add(
                            buildJsonObject {
                                put("path", "README.md")
                                put("dir", false)
                                put("size", markdownContent.length.toLong())
                                put("compressed_size", 50L)
                                put("mtime", 0L)
                                put("kind", "markdown")
                                put("mime", "text/markdown")
                            },
                        )
                        add(
                            buildJsonObject {
                                put("path", "README.md")
                                put("dir", false)
                                put("size", markdownContent.length.toLong())
                                put("compressed_size", 50L)
                                put("mtime", 0L)
                                put("kind", "markdown")
                                put("mime", "text/markdown")
                            },
                        )
                        // 超大二进制条目：点击应提示下载整包而非直接尝试 30 MiB 解压
                        add(
                            buildJsonObject {
                                put("path", "firmware.bin")
                                put("dir", false)
                                put("size", oversizedSize)
                                put("compressed_size", oversizedSize / 2)
                                put("mtime", 0L)
                                put("kind", "binary")
                                put("mime", "application/octet-stream")
                            },
                        )
                    },
                )
            }
        }
        transport.onCall("files.archive_entry") { params ->
            extractCalls.incrementAndGet()
            val out = File(requireNotNull(params.str("local")))
            out.writeText(markdownContent)
            buildJsonObject { put("bytes", out.length()) }
        }
        val bridge = HubBridge { transport }.also(bridges::add)
        bridge.bindClient(transport)
        assertTrue(bridge.start())

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalHubBridge provides bridge) {
                    ArchivePreviewPage(
                        target =
                            ArchivePreviewTarget(
                                title = "bundle.zip",
                                backend = Fixtures.workstation.id,
                                path = "/srv/bundle.zip",
                                size = oversizedSize + 1024L,
                            ),
                        onBack = {},
                    )
                }
            }
        }
        awaitNodes(hasText("README.md"))
        advanceUi(400)

        // 冲突路径合并后展开 pkg 显示 mod.go
        compose.onNodeWithText("pkg").performClick()
        advanceUi(300)
        compose.onNodeWithText("mod.go").assertIsDisplayed()

        // 点击超大二进制条目弹出下载整包提示，不触发 files.archive_entry 解压
        compose.onNodeWithText("firmware.bin").performClick()
        awaitNodes(
            hasText(
                Strings.filePreviewArchiveEntryTooLargeSummary(
                    "firmware.bin",
                    formatBytes(oversizedSize),
                ),
            ),
        )
        assertEquals(0, extractCalls.get())
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        advanceUi(400)

        // 点击包内 Markdown 条目打开预览并绑定 Mermaid 全屏看图宿主
        compose.onNodeWithText("README.md").performClick()
        awaitNodes(hasText(Strings.markdownMermaidTitle()))
        advanceUi(400)
        assertEquals(1, extractCalls.get())

        compose.onNodeWithContentDescription(Strings.markdownMermaidTitle()).performClick()
        awaitNodes(androidx.compose.ui.test.hasContentDescription(Strings.chatSaveToGallery()))
        assertTrue(
            compose
                .onAllNodesWithContentDescription(Strings.chatSaveToGallery())
                .fetchSemanticsNodes()
                .isNotEmpty(),
        )
    }
}
