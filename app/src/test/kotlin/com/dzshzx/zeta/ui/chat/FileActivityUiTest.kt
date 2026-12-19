package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.FileActivity
import com.dzshzx.zeta.core.FileActivityKind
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
    fun parserHandlesReadGrepGlobListDirStatAndHeadTailPreview() {
        val readRaw =
            "Showing lines 10-25 of 100\n" +
                (10..25).joinToString("\n") { "   $it→val line$it = $it" }
        val readLines =
            parseFileActivityLines(
                FileActivity(FileActivityKind.Read, startLine = 10, endLine = 25, totalLines = 100),
                readRaw,
            )
        assertEquals(16, readLines.size)
        assertEquals("10", readLines.first().lineNumber)
        assertEquals("val line10 = 10", readLines.first().primary)

        val preview = previewFileActivityLines(readLines)
        assertEquals(FILE_ACTIVITY_PREVIEW_HEAD, preview.head.size)
        assertEquals(FILE_ACTIVITY_PREVIEW_TAIL, preview.tail.size)
        assertEquals(16 - FILE_ACTIVITY_PREVIEW_HEAD - FILE_ACTIVITY_PREVIEW_TAIL, preview.omitted)

        val grepLines =
            parseFileActivityLines(
                FileActivity(FileActivityKind.Grep, matchCount = 2, fileCount = 1),
                "app/Main.kt:12:fun main()\n--\napp/Main.kt:24:println(1)\n",
            )
        assertEquals(2, grepLines.size)
        assertEquals("app/Main.kt:12", grepLines[0].primary)
        assertEquals("fun main()", grepLines[0].secondary)

        val globLines =
            parseFileActivityLines(
                FileActivity(FileActivityKind.Glob, fileCount = 2),
                "Found 2 results\nsrc/A.kt\nsrc/B.kt",
            )
        assertEquals(listOf("src/A.kt", "src/B.kt"), globLines.map { it.primary })

        val listLines =
            parseFileActivityLines(
                FileActivity(FileActivityKind.ListDirectory, entryCount = 2),
                "total 16\nSummary: 2 entries\nREADME.md\nsrc/",
            )
        assertEquals(listOf("README.md", "src/"), listLines.map { it.primary })

        val statLines =
            parseFileActivityLines(
                FileActivity(FileActivityKind.Stat),
                "size: 4096\nmtime: 2026-12-19",
            )
        assertEquals(listOf("size: 4096", "mtime: 2026-12-19"), statLines.map { it.primary })
    }

    @Test
    fun extractFileActivityResultStripsHeadParamsForGrep() {
        val step =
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
            )
        assertEquals("src/Foo.kt:7:val foo = 1", extractFileActivityResult(step, data))

        // Preserve leading blank line when head + "\n\n" precedes a file starting with an empty
        // line.
        val readStep =
            ToolStep(
                id = "read-leading-blank",
                name = "Read",
                input = null,
                status = ToolStatus.Success,
                result = null,
                look =
                    ToolLook(
                        icon = "code",
                        title = "Read Blank.kt",
                        path = "/w/Blank.kt",
                        hasDetail = true,
                        resultInDetail = true,
                        fileActivity =
                            FileActivity(FileActivityKind.Read, startLine = 1, endLine = 2),
                    ),
            )
        val blankHeadData =
            ToolDetailData(
                text = "head\n\n\nsecond line",
                head = "head",
            )
        val extractedBlank = extractFileActivityResult(readStep, blankHeadData)
        assertEquals("\nsecond line", extractedBlank)
        val parsedBlank = parseFileActivityLines(readStep.look.fileActivity!!, extractedBlank)
        assertEquals(listOf("1", "2"), parsedBlank.map { it.lineNumber })
        assertEquals(listOf("", "second line"), parsedBlank.map { it.primary })

        // Empty-output grep/glob with resultInDetail=false must NOT leak input params as body.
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
        val inputOnlyData = ToolDetailData(text = "{\n  \"pattern\": \"missing\"\n}", head = "")
        assertEquals("", extractFileActivityResult(emptyGrep, inputOnlyData))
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
                    buildJsonObject {
                        put("text", if (isFull) fullLines else previewLines)
                        put("head", "")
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

        // Open L3 FileActivitySheet -> fetches tool.detail(full=true) and renders middle line in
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

        // One-click jump from L3 read sheet directly to FilePreviewHost.
        compose.onNodeWithText(Strings.fileActivityOpenFile()).performClick()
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
                        put("text", "full line 1\nfull line 2")
                        put("head", "")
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
        assertEquals("full line 1\nfull line 2", toolResult.get()?.text)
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
        val longRead = (1..20).joinToString("\n") { "   $it→inline line $it" }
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
}
