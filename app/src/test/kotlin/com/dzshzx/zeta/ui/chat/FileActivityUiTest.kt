package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.FileActivity
import com.dzshzx.zeta.core.FileActivityDirEntry
import com.dzshzx.zeta.core.FileActivityGrepEntry
import com.dzshzx.zeta.core.FileActivityKind
import com.dzshzx.zeta.core.FileActivityReadLine
import com.dzshzx.zeta.core.FileActivityStatField
import com.dzshzx.zeta.core.FileActivityView
import com.dzshzx.zeta.core.NoticeDetailData
import com.dzshzx.zeta.core.ToolDetailCacheKey
import com.dzshzx.zeta.core.ToolDetailData
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.noticeDetail
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.toolDetail
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class FileActivityLogicTest {
    @Test
    fun badgeTextCoversAllFiveFileActivityKinds() {
        assertEquals(
            Strings.fileActivityLines(42),
            fileActivityBadgeText(
                FileActivity(FileActivityKind.Read, startLine = 1, endLine = 42, totalLines = 42),
            ),
        )
        assertEquals(
            "L10–40",
            fileActivityBadgeText(
                FileActivity(FileActivityKind.Read, startLine = 10, endLine = 40, totalLines = 200),
            ),
        )
        assertEquals(
            "L15",
            fileActivityBadgeText(
                FileActivity(FileActivityKind.Read, startLine = 15, endLine = 15, totalLines = 200),
            ),
        )
        assertEquals(
            Strings.fileActivityMatchesInFiles(12, 3),
            fileActivityBadgeText(
                FileActivity(FileActivityKind.Grep, matchCount = 12, fileCount = 3),
            ),
        )
        assertEquals(
            Strings.fileActivityMatches(0),
            fileActivityBadgeText(
                FileActivity(FileActivityKind.Grep, matchCount = 0, fileCount = 0),
            ),
        )
        assertEquals(
            Strings.fileActivityFiles(7),
            fileActivityBadgeText(FileActivity(FileActivityKind.Glob, fileCount = 7)),
        )
        assertEquals(
            Strings.fileActivityEntries(19),
            fileActivityBadgeText(FileActivity(FileActivityKind.ListDirectory, entryCount = 19)),
        )
        assertEquals(
            Strings.fileActivityLines(88),
            fileActivityBadgeText(FileActivity(FileActivityKind.Stat, totalLines = 88)),
        )
    }

    @Test
    fun viewMapperHandlesAllFiveKindsAndHeadCountOmittedSplit() {
        val readHeadTail =
            (10..15).map { FileActivityReadLine(it, "head $it") } +
                (23..25).map { FileActivityReadLine(it, "tail $it") }
        val readView =
            FileActivityView(
                kind = FileActivityKind.Read,
                readLines = readHeadTail,
                headCount = 6,
                omitted = 7,
            )
        val preview = fileActivityPreviewFromView(readView)
        assertEquals(6, preview.head.size)
        assertEquals(3, preview.tail.size)
        assertEquals(7, preview.omitted)
        assertEquals(16, preview.totalParsedLines)
        assertEquals("10", preview.head.first().lineNumber)
        assertEquals("head 10", preview.head.first().primary)
        assertEquals("25", preview.tail.last().lineNumber)
        assertEquals("tail 25", preview.tail.last().primary)

        val grepLines =
            fileActivityLinesFromView(
                FileActivityView(
                    kind = FileActivityKind.Grep,
                    grepEntries =
                        listOf(
                            FileActivityGrepEntry(
                                "app/Main.kt",
                                line = 12,
                                col = 4,
                                text = "fun main()",
                            ),
                            FileActivityGrepEntry("app/OnlyPath.kt"),
                        ),
                ),
            )
        assertEquals(2, grepLines.size)
        assertEquals("app/Main.kt:12", grepLines[0].primary)
        assertEquals("fun main()", grepLines[0].secondary)
        assertEquals("app/OnlyPath.kt", grepLines[1].primary)
        assertNull(grepLines[1].secondary)

        val globLines =
            fileActivityLinesFromView(
                FileActivityView(
                    kind = FileActivityKind.Glob,
                    globPaths = listOf("src/A.kt", "src/B.kt"),
                ),
            )
        assertEquals(listOf("src/A.kt", "src/B.kt"), globLines.map { it.primary })

        val dirLines =
            fileActivityLinesFromView(
                FileActivityView(
                    kind = FileActivityKind.ListDirectory,
                    dirEntries =
                        listOf(
                            FileActivityDirEntry(name = "README.md", isDir = false),
                            FileActivityDirEntry(name = "src", isDir = true),
                            FileActivityDirEntry(
                                name = "link",
                                isDir = false,
                                meta = "lrwxrwxrwx 5 Dec 19 10:00",
                                raw = "lrwxrwxrwx 1 u g 5 Dec 19 10:00 link -> src",
                            ),
                        ),
                ),
            )
        assertEquals(
            listOf("README.md", "src/", "lrwxrwxrwx 1 u g 5 Dec 19 10:00 link -> src"),
            dirLines.map { it.primary },
        )
        assertNull(
            "ls -l raw primary must not duplicate meta into secondary",
            dirLines[2].secondary,
        )

        val statLines =
            fileActivityLinesFromView(
                FileActivityView(
                    kind = FileActivityKind.Stat,
                    statFields =
                        listOf(
                            FileActivityStatField("size", "4096"),
                            FileActivityStatField("", "regular file"),
                        ),
                ),
            )
        assertEquals(listOf("size: 4096", "regular file"), statLines.map { it.primary })

        val emptyGrep =
            fileActivityPreviewFromView(
                FileActivityView(
                    kind = FileActivityKind.Grep,
                    empty = true,
                    grepEntries = listOf(FileActivityGrepEntry("ignored")),
                ),
            )
        assertEquals(0, emptyGrep.totalParsedLines)
        assertTrue(emptyGrep.head.isEmpty())
    }

    @Test
    fun fileActivityCopyTextPrefersCoreResultAndNeverLeaksHeadOrEmptyParams() {
        val grepStep =
            ToolStep(
                id = "grep-1",
                name = "Grep",
                input = null,
                status = ToolStatus.Success,
                result = null,
                look =
                    ToolLook(
                        icon = "search",
                        title = "Grep foo",
                        hasDetail = true,
                        resultInDetail = true,
                        fileActivity =
                            FileActivity(FileActivityKind.Grep, matchCount = 1, fileCount = 1),
                    ),
            )
        val data =
            ToolDetailData(
                text = "{\n  \"pattern\": \"foo\"\n}\n\nsrc/Foo.kt:7:val foo = 1",
                head = "{\n  \"pattern\": \"foo\"\n}",
                result = "src/Foo.kt:7:val foo = 1\n",
            )
        assertEquals("src/Foo.kt:7:val foo = 1", fileActivityCopyText(grepStep, data))

        // Core view marked empty must not leak input params JSON in data.text.
        val emptyGrep =
            ToolStep(
                id = "grep-empty",
                name = "Grep",
                input = null,
                status = ToolStatus.Success,
                result = "",
                look =
                    ToolLook(
                        icon = "search",
                        title = "Grep missing",
                        hasDetail = true,
                        resultInDetail = false,
                        fileActivity =
                            FileActivity(FileActivityKind.Grep, matchCount = 0, fileCount = 0),
                    ),
            )
        val inputOnlyData =
            ToolDetailData(
                text = "{\n  \"pattern\": \"missing\"\n}",
                head = "",
                result = "",
                fileActivityView = FileActivityView(kind = FileActivityKind.Grep, empty = true),
            )
        assertEquals("", fileActivityCopyText(emptyGrep, inputOnlyData))

        // Inline step with no ToolDetailData falls back to step.resultSaid().
        val inlineStep = grepStep.copy(result = "inline body\n")
        assertEquals("inline body", fileActivityCopyText(inlineStep, null))

        // Degraded detail with empty result and null view must never leak data.text params JSON.
        val degradedData =
            ToolDetailData(
                text = "{\n  \"pattern\": \"secret\"\n}",
                head = "",
                result = "",
                fileActivityView = null,
                degraded = true,
            )
        assertEquals("", fileActivityCopyText(grepStep, degradedData))
        assertEquals(
            "inline body",
            fileActivityCopyText(
                inlineStep.copy(look = grepStep.look.copy(resultInDetail = false)),
                degradedData,
            ),
        )

        // Non-degraded detail with empty result, null view, and head prefix strips head + single
        // newline separator.
        for (sep in listOf("\r\n\r\n", "\n\n", "\r\n", "\n")) {
            val headData =
                ToolDetailData(
                    text = "HEAD${sep}body line 1\r\nbody line 2",
                    head = "HEAD",
                    result = "",
                    fileActivityView = null,
                    degraded = false,
                )
            assertEquals("body line 1\r\nbody line 2", fileActivityCopyText(grepStep, headData))
        }
        assertEquals(
            "",
            fileActivityCopyText(
                grepStep,
                ToolDetailData(
                    text = "HEAD",
                    head = "HEAD",
                    result = "",
                    fileActivityView = null,
                    degraded = false,
                ),
            ),
        )

        // plainFileActivityLines strips trailing CR characters on CRLF input.
        assertEquals(
            listOf("alpha", "beta", "gamma"),
            plainFileActivityLines("alpha\r\nbeta\r\ngamma\r\n").map { it.primary },
        )
    }
}

class FileActivityUiTest : ComposeUiTest() {
    @Test
    fun readFileActivityRendersL1BadgeL2WithoutNestedVerticalScrollL3FullSheetAndOpenFile() {
        val detailCalls = CopyOnWriteArrayList<Boolean>()
        val statPath = AtomicReference<String?>(null)
        val previewLines = (1..20).joinToString("\n") { "   $it→preview line $it" }
        val fullLines = (1..20).joinToString("\n") { "   $it→full detail line $it" }

        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("tool.detail") { params ->
                    val isFull = params.bool("full") == true
                    detailCalls += isFull
                    val view =
                        if (isFull) {
                            buildJsonObject {
                                put("kind", "read")
                                put(
                                    "read_lines",
                                    JsonArray(
                                        (1..20).map { i ->
                                            buildJsonObject {
                                                put("num", i)
                                                put("text", "full detail line $i")
                                            }
                                        },
                                    ),
                                )
                            }
                        } else {
                            val sampled = (1..6).toList() + (18..20).toList()
                            buildJsonObject {
                                put("kind", "read")
                                put(
                                    "read_lines",
                                    JsonArray(
                                        sampled.map { i ->
                                            buildJsonObject {
                                                put("num", i)
                                                put("text", "preview line $i")
                                            }
                                        },
                                    ),
                                )
                                put("head_count", 6)
                                put("omitted", 11)
                            }
                        }
                    buildJsonObject {
                        put("text", if (isFull) fullLines else previewLines)
                        put("head", "")
                        put("result", if (isFull) fullLines else previewLines)
                        put("file_activity_view", view)
                        put("truncated", false)
                        put("total_lines", 20)
                    }
                }
                .onCall("files.stat") { params ->
                    statPath.set(params.str("path"))
                    buildJsonObject {
                        put("path", params.str("path").orEmpty())
                        put("name", "Sample.kt")
                        put("kind", "text")
                        put("size", 512L)
                        put("mime", "text/plain")
                        put("mtime", 1_700_000_000L)
                    }
                }
                .onCall("files.read") {
                    buildJsonObject {
                        put("text", fullLines)
                        put("size", 512L)
                        put("truncated", false)
                    }
                }

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        val readStep =
            ToolStep(
                id = "read-step-1",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = null,
                look =
                    ToolLook(
                        icon = "code",
                        title = "Read Sample.kt",
                        path = "/workspace/Sample.kt",
                        hasDetail = true,
                        resultInDetail = true,
                        detailVer = "fa-v1",
                        fileActivity =
                            FileActivity(
                                kind = FileActivityKind.Read,
                                startLine = 1,
                                endLine = 20,
                                totalLines = 100,
                                truncated = true,
                            ),
                    ),
            )
        val grepStep =
            ToolStep(
                id = "grep-step-1",
                name = "Grep",
                input = null,
                status = ToolStatus.Success,
                result = "src/A.kt:5:match one\nsrc/B.kt:8:match two",
                look =
                    ToolLook(
                        icon = "search",
                        title = "Grep match",
                        hasDetail = false,
                        fileActivity =
                            FileActivity(
                                kind = FileActivityKind.Grep,
                                matchCount = 2,
                                fileCount = 2,
                            ),
                    ),
                fileActivityPreview =
                    FileActivityView(
                        kind = FileActivityKind.Grep,
                        grepEntries =
                            listOf(
                                FileActivityGrepEntry("src/A.kt", 5, 0, "match one"),
                                FileActivityGrepEntry("src/B.kt", 8, 0, "match two"),
                            ),
                    ),
            )
        val listStep =
            ToolStep(
                id = "list-step-1",
                name = "list_dir",
                input = null,
                status = ToolStatus.Success,
                result = "README.md\nsrc/",
                look =
                    ToolLook(
                        icon = "folder",
                        title = "List workspace",
                        path = "/workspace",
                        hasDetail = false,
                        fileActivity =
                            FileActivity(
                                kind = FileActivityKind.ListDirectory,
                                entryCount = 2,
                            ),
                    ),
                fileActivityPreview =
                    FileActivityView(
                        kind = FileActivityKind.ListDirectory,
                        dirEntries =
                            listOf(
                                FileActivityDirEntry(name = "README.md"),
                                FileActivityDirEntry(name = "src", isDir = true),
                            ),
                    ),
            )

        runtime.showChat(
            "FileActivity L1/L2/L3",
            listOf(
                UserItem("u1", "inspect files"),
                WorkItem("w1", listOf(readStep, grepStep, listStep)),
            ),
        )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }

        // Expand WorkGroup and verify L1 badges for read, grep, list_directory.
        val groupHeader = CoreStrings.chatSummaryTools(3)
        awaitUi(5_000) {
            compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(groupHeader).performClick()

        awaitUi(5_000) {
            compose.onAllNodesWithText("L1–20").fetchSemanticsNodes().isNotEmpty() &&
                compose
                    .onAllNodesWithText(Strings.fileActivityMatchesInFiles(2, 2))
                    .fetchSemanticsNodes()
                    .isNotEmpty() &&
                compose
                    .onAllNodesWithText(Strings.fileActivityEntries(2))
                    .fetchSemanticsNodes()
                    .isNotEmpty()
        }

        // Expand read step -> L2 FileActivityCard fetches full=false and displays head/tail without
        // verticalScroll.
        compose.onNodeWithText("Read Sample.kt").performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("preview line 1", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText("preview line 20", substring = true).assertExists()
        assertEquals(
            "middle line 10 must be omitted in L2 head/tail preview",
            0,
            compose
                .onAllNodesWithText("preview line 10", substring = true)
                .fetchSemanticsNodes()
                .size,
        )
        compose
            .onNodeWithText(
                Strings.chatOmittedLines(
                    20 - FILE_ACTIVITY_PREVIEW_HEAD - FILE_ACTIVITY_PREVIEW_TAIL,
                ),
            )
            .assertExists()
            .assertHasNoClickAction()

        // Verify NO nested verticalScroll container inside L2 FileActivityCard (only the outer chat
        // LazyColumn scrolls vertically).
        val verticalScrollers =
            compose
                .onAllNodes(
                    SemanticsMatcher("hasVerticalScroll") {
                        SemanticsProperties.VerticalScrollAxisRange in it.config
                    },
                )
                .fetchSemanticsNodes()
        assertEquals(
            "expected only the outer chat LazyColumn to have vertical scroll when L2 FileActivityCard is expanded",
            1,
            verticalScrollers.size,
        )

        val l2Key =
            ToolDetailCacheKey(
                langTag = UiLanguage.current,
                subagentId = "",
                stepId = "read-step-1",
                promptId = "",
                resultInDetail = true,
                detailVer = "fa-v1",
                full = false,
            )
        val l3Key = l2Key.copy(full = true)
        assertNotNull(
            "L2 preview should be cached under full=false",
            conv.toolDetailCache.get(l2Key),
        )
        assertNull(
            "L3 full cache slot must remain empty before opening sheet",
            conv.toolDetailCache.get(l3Key),
        )

        // Open L3 FileActivityPage -> fetches tool.detail(full=true) and renders middle line in
        // LazyColumn.
        compose.onNodeWithText(Strings.fileActivityViewFull()).performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("full detail line 10", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertTrue("expected full=false call for L2", false in detailCalls)
        assertTrue("expected full=true call for L3", true in detailCalls)
        assertNotNull(
            "L3 full detail should be cached under full=true",
            conv.toolDetailCache.get(l3Key),
        )
        assertEquals(
            "L2 cached preview must not be polluted by L3 full detail",
            previewLines,
            conv.toolDetailCache.get(l2Key)?.text,
        )

        // One-click jump from L3 read page overflow menu directly to FilePreviewHost.
        compose.onAllNodesWithContentDescription(Strings.componentsMore()).onLast().performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText(Strings.fileActivityOpenFile())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onAllNodesWithText(Strings.fileActivityOpenFile()).onLast().performClick()
        awaitUi(5_000) { statPath.get() == "/workspace/Sample.kt" }
        assertEquals("/workspace/Sample.kt", statPath.get())
    }

    @Test
    fun grepGlobListDirAndStatRenderStructuredL2CardsWithoutVerticalScroll() {
        val runtime =
            Fixtures.readyRuntime(
                app,
                transport = InMemoryHubTransport().installDefaultConvHandlers(),
            )
        val conv = runtime.conversations.current
        conv.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        val steps =
            listOf(
                ToolStep(
                    id = "s-grep",
                    name = "Grep",
                    input = null,
                    status = ToolStatus.Success,
                    result = "src/Foo.kt:12:fun foo()",
                    look =
                        ToolLook(
                            icon = "search",
                            title = "Grep foo",
                            fileActivity =
                                FileActivity(FileActivityKind.Grep, matchCount = 1, fileCount = 1),
                        ),
                    fileActivityPreview =
                        FileActivityView(
                            kind = FileActivityKind.Grep,
                            grepEntries =
                                listOf(FileActivityGrepEntry("src/Foo.kt", 12, 0, "fun foo()")),
                        ),
                ),
                ToolStep(
                    id = "s-glob",
                    name = "Glob",
                    input = null,
                    status = ToolStatus.Success,
                    result = "src/Foo.kt\nsrc/Bar.kt",
                    look =
                        ToolLook(
                            icon = "search",
                            title = "Glob *.kt",
                            fileActivity = FileActivity(FileActivityKind.Glob, fileCount = 2),
                        ),
                    fileActivityPreview =
                        FileActivityView(
                            kind = FileActivityKind.Glob,
                            globPaths = listOf("src/Foo.kt", "src/Bar.kt"),
                        ),
                ),
                ToolStep(
                    id = "s-list",
                    name = "list_dir",
                    input = null,
                    status = ToolStatus.Success,
                    result = "README.md\napp/",
                    look =
                        ToolLook(
                            icon = "folder",
                            title = "List root",
                            path = "/workspace",
                            fileActivity =
                                FileActivity(FileActivityKind.ListDirectory, entryCount = 2),
                        ),
                    fileActivityPreview =
                        FileActivityView(
                            kind = FileActivityKind.ListDirectory,
                            dirEntries =
                                listOf(
                                    FileActivityDirEntry(name = "README.md"),
                                    FileActivityDirEntry(name = "app", isDir = true),
                                ),
                        ),
                ),
                ToolStep(
                    id = "s-stat",
                    name = "stat",
                    input = null,
                    status = ToolStatus.Success,
                    result = "size: 1024",
                    look =
                        ToolLook(
                            icon = "info",
                            title = "Stat file",
                            path = "/workspace/README.md",
                            fileActivity = FileActivity(FileActivityKind.Stat, totalLines = 30),
                        ),
                    fileActivityPreview =
                        FileActivityView(
                            kind = FileActivityKind.Stat,
                            statFields = listOf(FileActivityStatField("size", "1024")),
                        ),
                ),
            )
        runtime.showChat("All File Tools", listOf(UserItem("u1", "go"), WorkItem("w1", steps)))

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(onOpenPane = {}, onOpenSettings = {})
                }
            }
        }

        val groupHeader = CoreStrings.chatSummaryTools(4)
        awaitUi(5_000) {
            compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(groupHeader).performClick()

        // Expand Grep, Glob, ListDir, Stat rows and check their structured L2 previews.
        awaitUi(5_000) {
            compose.onAllNodesWithText("Stat file").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Grep foo").performClick()
        compose.onNodeWithText("Glob *.kt").performClick()
        compose.onNodeWithText("List root").performClick()
        compose.onNodeWithText("Stat file").performClick()

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("fun foo()", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty() &&
                compose
                    .onAllNodesWithText("src/Bar.kt", substring = true)
                    .fetchSemanticsNodes()
                    .isNotEmpty() &&
                compose
                    .onAllNodesWithText("README.md", substring = true)
                    .fetchSemanticsNodes()
                    .isNotEmpty() &&
                compose
                    .onAllNodesWithText("size: 1024", substring = true)
                    .fetchSemanticsNodes()
                    .isNotEmpty()
        }

        val verticalScrollers =
            compose
                .onAllNodes(
                    SemanticsMatcher("hasVerticalScroll") {
                        SemanticsProperties.VerticalScrollAxisRange in it.config
                    },
                )
                .fetchSemanticsNodes()
        assertEquals(1, verticalScrollers.size)
    }

    @Test
    fun hubBridgeToolDetailFullAndNoticeDetailWireParamsAndReplies() {
        val lastToolParams = AtomicReference<kotlinx.serialization.json.JsonObject?>()
        val lastNoticeParams = AtomicReference<kotlinx.serialization.json.JsonObject?>()
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("tool.detail") { params ->
                    lastToolParams.set(params)
                    buildJsonObject {
                        put("text", "head\n\nfull line 1\nfull line 2")
                        put("head", "head")
                        put("result", "full line 1\nfull line 2")
                        put(
                            "file_activity_view",
                            buildJsonObject {
                                put("kind", "read")
                                put(
                                    "read_lines",
                                    JsonArray(
                                        listOf(
                                            buildJsonObject {
                                                put("num", 1)
                                                put("text", "full line 1")
                                            },
                                            buildJsonObject {
                                                put("num", 2)
                                                put("text", "full line 2")
                                            },
                                        ),
                                    ),
                                )
                                put("head_count", 1)
                                put("omitted", 5)
                            },
                        )
                        put("truncated", true)
                        put("total_lines", 2500)
                        put("total_bytes", 131_072)
                    }
                }
                .onCall("notice.detail") { params ->
                    lastNoticeParams.set(params)
                    buildJsonObject {
                        put("summary", "## Summary\n- kept key decisions")
                        put("available", true)
                        put("truncated", false)
                        put("trigger", "manual")
                        put("pre_tokens", 120_000L)
                        put("post_tokens", 18_000L)
                        put("post_tokens_excludes_system", true)
                        put("covered_turns", 9)
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        val toolResult = AtomicReference<ToolDetailData?>()
        runtime.bridge.toolDetail(conversation = conv, stepId = "step-read-1", full = true) {
            toolResult.set(it)
        }
        awaitMain { toolResult.get() != null }
        assertEquals(true, lastToolParams.get()?.bool("full"))
        assertEquals("step-read-1", lastToolParams.get()?.str("step_id"))
        assertEquals("head\n\nfull line 1\nfull line 2", toolResult.get()?.text)
        assertEquals("head", toolResult.get()?.head)
        assertEquals("full line 1\nfull line 2", toolResult.get()?.result)
        val view = toolResult.get()?.fileActivityView
        assertNotNull(view)
        assertEquals(FileActivityKind.Read, view?.kind)
        assertEquals(1, view?.headCount)
        assertEquals(5, view?.omitted)
        assertEquals(
            listOf(FileActivityReadLine(1, "full line 1"), FileActivityReadLine(2, "full line 2")),
            view?.readLines,
        )
        assertEquals(true, toolResult.get()?.truncated)
        assertEquals(2500, toolResult.get()?.totalLines)
        assertEquals(131_072, toolResult.get()?.totalBytes)

        val noticeResult = AtomicReference<NoticeDetailData?>()
        runtime.bridge.noticeDetail(conversation = conv, noticeId = "notice-c1") {
            noticeResult.set(it)
        }
        awaitMain { noticeResult.get() != null }
        assertEquals("notice-c1", lastNoticeParams.get()?.str("notice_id"))
        val nd = noticeResult.get()
        assertNotNull(nd)
        assertEquals("## Summary\n- kept key decisions", nd?.summary)
        assertEquals(true, nd?.available)
        assertEquals(false, nd?.truncated)
        assertEquals("manual", nd?.trigger)
        assertEquals(120_000L, nd?.preTokens)
        assertEquals(18_000L, nd?.postTokens)
        assertEquals(true, nd?.postTokensExcludesSystem)
        assertEquals(9, nd?.coveredTurns)
    }

    @Test
    fun fileActivityCardFallsBackToInlineExpandWithoutFilePreviewHost() {
        val longRead = (1..20).joinToString("\n") { "inline line $it" }
        val sampled = (1..6).toList() + (18..20).toList()
        val step =
            ToolStep(
                id = "read-inline-1",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = longRead,
                look =
                    ToolLook(
                        icon = "code",
                        title = "Read Inline.kt",
                        path = "/workspace/Inline.kt",
                        fileActivity =
                            FileActivity(
                                kind = FileActivityKind.Read,
                                startLine = 1,
                                endLine = 20,
                                totalLines = 20,
                            ),
                    ),
                fileActivityPreview =
                    FileActivityView(
                        kind = FileActivityKind.Read,
                        readLines = sampled.map { FileActivityReadLine(it, "inline line $it") },
                        headCount = 6,
                        omitted = 11,
                    ),
            )
        compose.setContent {
            ZetaTheme {
                FileActivityCard(
                    step = step,
                    activity = step.look.fileActivity!!,
                    detail = null,
                    place = StepPlace.Flat,
                )
            }
        }
        compose.onNodeWithText("inline line 1").assertExists()
        assertEquals(
            0,
            compose
                .onAllNodesWithText("inline line 10", substring = true)
                .fetchSemanticsNodes()
                .size,
        )
        compose.onNodeWithText(Strings.chatExpand()).performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("inline line 10", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText(Strings.chatCollapse()).assertExists()
    }

    @Test
    fun floatingCardWithoutFilePreviewHostKeepsTruncatedNoteWhenNoOmittedLines() {
        val step =
            ToolStep(
                id = "read-float-trunc",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = "line 1\nline 2",
                look =
                    ToolLook(
                        icon = "code",
                        title = "Read Trunc.kt",
                        path = "/workspace/Trunc.kt",
                        fileActivity =
                            FileActivity(
                                kind = FileActivityKind.Read,
                                startLine = 1,
                                endLine = 2,
                                totalLines = 500,
                                truncated = true,
                            ),
                    ),
                fileActivityPreview =
                    FileActivityView(
                        kind = FileActivityKind.Read,
                        readLines =
                            listOf(
                                FileActivityReadLine(1, "line 1"),
                                FileActivityReadLine(2, "line 2"),
                            ),
                    ),
            )
        compose.setContent {
            ZetaTheme {
                FileActivityCard(
                    step = step,
                    activity = step.look.fileActivity!!,
                    detail = null,
                    place = StepPlace.Flat,
                )
            }
        }
        compose.onNodeWithText(Strings.fileActivityTruncatedNote()).assertExists()
    }

    @Test
    fun degradedToolDetailFromHubIsDecodedAndNotCachedByLoop() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("tool.detail") {
                buildJsonObject {
                    put("text", "{\"path\":\"/workspace/Secret.kt\"}")
                    put("head", "{\"path\":\"/workspace/Secret.kt\"}")
                    put("result", "")
                    put("degraded", true)
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        val readStep =
            ToolStep(
                id = "read-degraded-1",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = null,
                look =
                    ToolLook(
                        icon = "code",
                        title = "Read Secret.kt",
                        path = "/workspace/Secret.kt",
                        hasDetail = true,
                        resultInDetail = true,
                        detailVer = "deg-v1",
                        fileActivity =
                            FileActivity(FileActivityKind.Read, startLine = 1, endLine = 2),
                    ),
            )
        runtime.showChat(
            "Degraded Detail",
            listOf(UserItem("u1", "open"), WorkItem("w1", listOf(readStep))),
        )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(onOpenPane = {}, onOpenSettings = {})
                }
            }
        }
        val groupHeader = CoreStrings.chatSummaryTools(1)
        awaitUi(5_000) {
            compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(groupHeader).performClick()
        awaitUi(5_000) {
            compose.onAllNodesWithText("Read Secret.kt").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Read Secret.kt").performClick()

        awaitUi(5_000) {
            compose
                .onAllNodesWithText(Strings.fileActivityEmpty())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(
            "degraded params JSON must never leak into L2 card",
            0,
            compose.onAllNodesWithText("Secret.kt\"", substring = true).fetchSemanticsNodes().size,
        )
        val cacheKey =
            ToolDetailCacheKey(
                langTag = UiLanguage.current,
                subagentId = "",
                stepId = "read-degraded-1",
                promptId = "",
                resultInDetail = true,
                detailVer = "deg-v1",
                full = false,
            )
        assertNull(
            "degraded tool.detail response must not be stored in toolDetailCache",
            conv.toolDetailCache.get(cacheKey),
        )
    }

    @Test
    fun fileActivitySheetShowsLoadingInsteadOfGluedTruncatedPreviewAndCardKeepsHeadTailOrder() {
        val gate = java.util.concurrent.CountDownLatch(1)
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("tool.detail") {
                gate.await(5, java.util.concurrent.TimeUnit.SECONDS)
                buildJsonObject {
                    put("text", "loaded line 1\nloaded line 2")
                    put("result", "loaded line 1\nloaded line 2")
                    put(
                        "file_activity_view",
                        buildJsonObject {
                            put("kind", "read")
                            put(
                                "read_lines",
                                JsonArray(
                                    listOf(
                                        buildJsonObject {
                                            put("num", 1)
                                            put("text", "loaded line 1")
                                        },
                                        buildJsonObject {
                                            put("num", 2)
                                            put("text", "loaded line 2")
                                        },
                                    ),
                                ),
                            )
                        },
                    )
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        val truncatedView =
            FileActivityView(
                kind = FileActivityKind.Read,
                readLines =
                    listOf(
                        FileActivityReadLine(1, "head-line-1"),
                        FileActivityReadLine(2, "head-line-2"),
                        FileActivityReadLine(19, "tail-line-19"),
                        FileActivityReadLine(20, "tail-line-20"),
                    ),
                headCount = 2,
                omitted = 16,
            )
        val activityForTest =
            FileActivity(
                kind = FileActivityKind.Read,
                startLine = 1,
                endLine = 20,
                totalLines = 20,
            )
        val step =
            ToolStep(
                id = "read-sheet-loading",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = "raw-fallback-should-not-flash",
                look =
                    ToolLook(
                        icon = "code",
                        title = "Read Loading.kt",
                        path = "/workspace/Loading.kt",
                        hasDetail = true,
                        resultInDetail = true,
                        detailVer = "load-v1",
                        fileActivity = activityForTest,
                    ),
                fileActivityPreview = truncatedView,
            )

        val showPageState = androidx.compose.runtime.mutableStateOf(false)
        compose.setContent {
            ProvideAppModules(runtime) {
                androidx.compose.runtime.CompositionLocalProvider(
                    LocalToolDetailContext provides ToolDetailContext(conversation = conv),
                ) {
                    ZetaTheme {
                        top.yukonga.miuix.kmp.basic.Scaffold {
                            androidx.compose.foundation.layout.Box {
                                FileActivityCard(
                                    step = step,
                                    activity = activityForTest,
                                    detail = null,
                                    place = StepPlace.Flat,
                                )
                                if (showPageState.value) {
                                    FileActivityPage(
                                        target =
                                            FileActivityPageTarget(
                                                step = step,
                                                activity = activityForTest,
                                                previewDetail =
                                                    ToolDetailData(
                                                        text = "head-line-1\ntail-line-20",
                                                        result = "head-line-1\ntail-line-20",
                                                        fileActivityView = truncatedView,
                                                    ),
                                            ),
                                        onBack = { showPageState.value = false },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }

        try {
            // Inline expand while full=true is blocked must NOT flash raw fallback text and must
            // keep head-line-1 -> gap -> tail-line-20 ordering, showing reading feedback instead of
            // premature collapse.
            compose.onNodeWithText(Strings.chatExpand()).performClick()
            assertEquals(
                "raw fallback must not flash while full=true is loading",
                0,
                compose
                    .onAllNodesWithText("raw-fallback-should-not-flash", substring = true)
                    .fetchSemanticsNodes()
                    .size,
            )
            compose.onNodeWithText(Strings.commonReading()).assertExists()
            val headNode = compose.onNodeWithText("head-line-1").fetchSemanticsNode()
            val tailNode = compose.onNodeWithText("tail-line-20").fetchSemanticsNode()
            assertTrue(
                "tail line must stay below head line",
                tailNode.boundsInRoot.top > headNode.boundsInRoot.top,
            )

            // Open full page while full=true is still blocked: must stay in loading state without
            // rendering glued truncated preview lines (count stays 1, only from underlying card).
            compose.runOnIdle { showPageState.value = true }
            compose.waitForIdle()
            assertEquals(
                "page must not render truncated preview head while full=true is loading",
                1,
                compose.onAllNodesWithText("head-line-1").fetchSemanticsNodes().size,
            )
            assertEquals(
                "page must not render truncated preview tail while full=true is loading",
                1,
                compose.onAllNodesWithText("tail-line-20").fetchSemanticsNodes().size,
            )
        } finally {
            gate.countDown()
        }
        awaitUi(5_000) {
            compose.onAllNodesWithText("loaded line 2").fetchSemanticsNodes().size >= 2
        }
        compose.onAllNodesWithText("loaded line 2").onLast().assertExists()
    }

    @Test
    fun fileActivityCardAppliesThreeTierThresholdsAndClickableGrepRows() {
        val statPath = AtomicReference<String?>(null)
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("tool.detail") { params ->
                    val stepId = params.str("step_id")
                    val isFull = params.bool("full") == true
                    val total = if (stepId == "read-mid") 25 else 60
                    val lines =
                        if (isFull) (1..total).toList()
                        else (1..6).toList() + ((total - 2)..total).toList()
                    buildJsonObject {
                        put("text", lines.joinToString("\n") { "$stepId-line-$it" })
                        put("result", lines.joinToString("\n") { "$stepId-line-$it" })
                        put(
                            "file_activity_view",
                            buildJsonObject {
                                put("kind", "read")
                                put(
                                    "read_lines",
                                    JsonArray(
                                        lines.map { i ->
                                            buildJsonObject {
                                                put("num", i)
                                                put("text", "$stepId-line-$i")
                                            }
                                        },
                                    ),
                                )
                                if (!isFull) {
                                    put("head_count", 6)
                                    put("omitted", total - 9)
                                }
                            },
                        )
                        put("truncated", false)
                        put("total_lines", total)
                    }
                }
                .onCall("files.stat") { params ->
                    statPath.set(params.str("path"))
                    buildJsonObject {
                        put("path", params.str("path").orEmpty())
                        put("name", "Hit.kt")
                        put("kind", "text")
                        put("size", 256L)
                        put("mime", "text/plain")
                        put("mtime", 1_700_000_000L)
                    }
                }
                .onCall("files.read") {
                    buildJsonObject {
                        put("text", "fun hit() {}")
                        put("size", 12L)
                        put("truncated", false)
                    }
                }

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        val shortStep =
            ToolStep(
                id = "read-short",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = (1..5).joinToString("\n") { "short-line-$it" },
                look =
                    ToolLook(
                        icon = "code",
                        title = "Read Short.kt",
                        path = "/workspace/Short.kt",
                        fileActivity =
                            FileActivity(
                                kind = FileActivityKind.Read,
                                startLine = 1,
                                endLine = 5,
                                totalLines = 5,
                            ),
                    ),
                fileActivityPreview =
                    FileActivityView(
                        kind = FileActivityKind.Read,
                        readLines = (1..5).map { FileActivityReadLine(it, "short-line-$it") },
                    ),
            )
        val midStep =
            ToolStep(
                id = "read-mid",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = null,
                look =
                    ToolLook(
                        icon = "code",
                        title = "Read Mid.kt",
                        path = "/workspace/Mid.kt",
                        hasDetail = true,
                        resultInDetail = true,
                        fileActivity =
                            FileActivity(
                                kind = FileActivityKind.Read,
                                startLine = 1,
                                endLine = 25,
                                totalLines = 25,
                            ),
                    ),
            )
        val longStep =
            ToolStep(
                id = "read-long",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = null,
                look =
                    ToolLook(
                        icon = "code",
                        title = "Read Long.kt",
                        path = "/workspace/Long.kt",
                        hasDetail = true,
                        resultInDetail = true,
                        fileActivity =
                            FileActivity(
                                kind = FileActivityKind.Read,
                                startLine = 1,
                                endLine = 60,
                                totalLines = 60,
                            ),
                    ),
            )
        val grepStep =
            ToolStep(
                id = "grep-hit",
                name = "Grep",
                input = null,
                status = ToolStatus.Success,
                result = "/workspace/Hit.kt:12:fun hit()",
                look =
                    ToolLook(
                        icon = "search",
                        title = "Grep hit",
                        fileActivity =
                            FileActivity(FileActivityKind.Grep, matchCount = 1, fileCount = 1),
                    ),
                fileActivityPreview =
                    FileActivityView(
                        kind = FileActivityKind.Grep,
                        grepEntries =
                            listOf(FileActivityGrepEntry("/workspace/Hit.kt", 12, 0, "fun hit()")),
                    ),
            )

        runtime.showChat(
            "FileActivity Three Tiers",
            listOf(
                UserItem("u1", "check tiers"),
                WorkItem("w1", listOf(shortStep, midStep, longStep, grepStep)),
            ),
        )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(onOpenPane = {}, onOpenSettings = {})
                }
            }
        }

        val groupHeader = CoreStrings.chatSummaryTools(4)
        awaitUi(5_000) {
            compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(groupHeader).performClick()

        // 1. Short (<=10 lines): full inline without gap or footer.
        awaitUi(5_000) {
            compose.onAllNodesWithText("Read Short.kt").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Read Short.kt").performClick()
        awaitUi(5_000) {
            compose.onAllNodesWithText("short-line-5").fetchSemanticsNodes().isNotEmpty()
        }
        assertEquals(
            0,
            compose.onAllNodesWithText(Strings.fileActivityViewFull()).fetchSemanticsNodes().size,
        )
        assertEquals(
            0,
            compose
                .onAllNodesWithText(Strings.fileActivityExpandAllLines(5))
                .fetchSemanticsNodes()
                .size,
        )
        compose.onNodeWithText("Read Short.kt").performClick()

        // 2. Medium (11-40 lines, not truncated): non-clickable omitted gap + inline expand footer.
        compose.onNodeWithText("Read Mid.kt").performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText(Strings.fileActivityExpandAllLines(25))
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText(Strings.chatOmittedLines(16)).assertHasNoClickAction()
        assertEquals(
            0,
            compose.onAllNodesWithText(Strings.fileActivityViewFull()).fetchSemanticsNodes().size,
        )
        compose.onNodeWithText(Strings.fileActivityExpandAllLines(25)).performClick()
        awaitUi(5_000) {
            compose.onAllNodesWithText("read-mid-line-13").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(Strings.chatCollapse()).assertExists()
        compose.onNodeWithText("Read Mid.kt").performClick()

        // 3. Long (>40 lines): non-clickable omitted gap + single full-page footer.
        compose.onNodeWithText("Read Long.kt").performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText(Strings.fileActivityViewFull())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText(Strings.chatOmittedLines(51)).assertHasNoClickAction()
        assertEquals(
            0,
            compose
                .onAllNodesWithText(Strings.fileActivityExpandAllLines(60))
                .fetchSemanticsNodes()
                .size,
        )
        compose.onNodeWithText("Read Long.kt").performClick()

        // 4. Clickable Grep row jumps straight to FilePreviewHost.
        compose.onNodeWithText("Grep hit").performClick()
        awaitUi(5_000) {
            compose.onAllNodesWithText("/workspace/Hit.kt:12").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("/workspace/Hit.kt:12").performClick()
        awaitUi(5_000) { statPath.get() == "/workspace/Hit.kt" }
        assertEquals("/workspace/Hit.kt", statPath.get())
    }
}
