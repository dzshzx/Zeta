package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.filterToOne
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.printToString
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.ToolDetailCacheKey
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ToolDetailRegressionTest : ComposeUiTest() {
    @Test
    fun backgroundMcpNoticeDetailVerInvalidatesCacheAndReFetchesOnSuccess() {
        val calls = AtomicInteger(0)
        val currentText = AtomicReference("interim queued report")
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("tool.detail") {
                calls.incrementAndGet()
                buildJsonObject { put("text", currentText.get()) }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current

        fun mcpItem(detailVer: String) =
            WorkItem(
                id = "w-mcp",
                steps =
                    listOf(
                        ToolStep(
                            id = "mcp-1",
                            name = "mcp__srv__run",
                            input = buildJsonObject { put("job", "k1") },
                            status = ToolStatus.Success,
                            result = "started",
                            look =
                                ToolLook(
                                    icon = "terminal",
                                    title = "Run MCP job",
                                    hasDetail = true,
                                    resultInDetail = true,
                                    detailVer = detailVer,
                                ),
                        ),
                    ),
            )

        runtime.showChat("MCP 详情更新", listOf(mcpItem("v1")))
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

        // Expand WorkGroup and expand the MCP step.
        awaitUi(10_000) {
            compose
                .onAllNodesWithText(CoreStrings.chatSummaryTools(1))
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText(CoreStrings.chatSummaryTools(1)).performClick()
        awaitUi(10_000) {
            compose
                .onAllNodesWithText("Run MCP job", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNodeWithText("Run MCP job", substring = true).performClick()
        awaitUi(10_000) {
            compose
                .onAllNodesWithText("interim queued report", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(1, calls.get())

        // ApplyMCPNotice updates detail keeping Status=Success and ResultInDetail=true, bumping
        // detailVer to "v2".
        currentText.set("final background completion report")
        runtime.showChat("MCP 详情更新", listOf(mcpItem("v2")))

        awaitUi(10_000) {
            compose
                .onAllNodesWithText("final background completion report", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(2, calls.get())
        assertEquals(
            0,
            compose
                .onAllNodesWithText("interim queued report", substring = true)
                .fetchSemanticsNodes()
                .size,
        )
    }

    @Test
    fun deferredDiffExpandedWhileRunningDoesNotCachePreviewAndReFetchesFinalNumberedDiff() {
        checkDeferredDiffCompletion(runningVer = "r1", completedVer = "d2")
    }

    @Test
    fun deferredDiffWithoutDetailVerStillReFetchesAfterRunningTransitionsToSuccess() {
        checkDeferredDiffCompletion(runningVer = "", completedVer = "")
    }

    @Test
    fun deferredDiffCompletionKeepsPreviewVisibleWhileRefetching() {
        val calls = AtomicInteger(0)
        val refetchStarted = CountDownLatch(1)
        val releaseRefetch = CountDownLatch(1)
        val previewResponse =
            deferredDiffResponse(
                numbered = false,
                lines = listOf("running preview stays visible" to null),
            )
        val finalResponse =
            deferredDiffResponse(
                numbered = true,
                lines = listOf("final numbered line 99" to 99),
            )
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("tool.detail") {
                val n = calls.incrementAndGet()
                if (n == 1) {
                    previewResponse
                } else {
                    refetchStarted.countDown()
                    releaseRefetch.await(5, TimeUnit.SECONDS)
                    finalResponse
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        fun diffItem(status: ToolStatus, detailVer: String) =
            WorkItem(
                id = "w-keep-preview",
                steps =
                    listOf(
                        ToolStep(
                            id = "edit-keep-1",
                            name = "Edit",
                            input = buildJsonObject { put("file_path", "/w/keep.kt") },
                            status = status,
                            result = "",
                            diff =
                                FileDiff(
                                    created = false,
                                    hunks = emptyList(),
                                    path = "/w/keep.kt",
                                    numbered = status == ToolStatus.Success,
                                    deferred = true,
                                    addedCount = 1,
                                    removedCount = 0,
                                    totalLineCount = 1,
                                ),
                            look =
                                ToolLook(
                                    icon = "edit",
                                    title = "Edit keep.kt",
                                    path = "/w/keep.kt",
                                    hasDetail = true,
                                    detailVer = detailVer,
                                ),
                        ),
                    ),
            )

        runtime.showChat(
            "完成保画面",
            listOf(UserItem("u1", "改文件"), diffItem(ToolStatus.Running, detailVer = "r1")),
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
        val groupHeader = Strings.chatWorkRunningStep(1, "Edit keep.kt")
        awaitUi(5_000) {
            compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(groupHeader).performClick()
        awaitUi(5_000) {
            compose.onAllNodesWithText("Edit keep.kt").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Edit keep.kt").performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("running preview stays visible", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        // 步骤结束并变更 detailVer，在终态 RPC 返回之前应保留原预览、不闪回「读取中…」。
        runtime.showChat(
            "完成保画面",
            listOf(UserItem("u1", "改文件"), diffItem(ToolStatus.Success, detailVer = "d2")),
        )
        awaitUi(5_000) { refetchStarted.count == 0L }
        assertTrue(
            "终态重拉期间不应清掉已有预览",
            compose
                .onAllNodesWithText("running preview stays visible", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty(),
        )
        assertEquals(
            "终态重拉期间不应闪回读取中提示",
            0,
            compose.onAllNodesWithText(Strings.commonReading()).fetchSemanticsNodes().size,
        )

        releaseRefetch.countDown()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("final numbered line 99", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
    }

    @Test
    fun fileEditStepRowDeferredDiffReFetchesAndKeepsExpandedOnCompletion() {
        val calls = AtomicInteger(0)
        val currentResponse =
            AtomicReference(
                deferredDiffResponse(
                    numbered = false,
                    lines = (1..15).map { idx -> "running preview line $idx" to null },
                ),
            )
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("tool.detail") {
                calls.incrementAndGet()
                currentResponse.get()
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        fun diffItem(
            status: ToolStatus,
            numbered: Boolean,
            detailVer: String,
            addedCount: Int,
            totalLineCount: Int,
        ) =
            WorkItem(
                id = "w-diff-row",
                steps =
                    listOf(
                        ToolStep(
                            id = "edit-row-1",
                            name = "Edit",
                            input = buildJsonObject { put("file_path", "/w/big.kt") },
                            status = status,
                            result = "",
                            diff =
                                FileDiff(
                                    created = false,
                                    hunks = emptyList(),
                                    path = "/w/big.kt",
                                    numbered = numbered,
                                    deferred = true,
                                    addedCount = addedCount,
                                    removedCount = 0,
                                    totalLineCount = totalLineCount,
                                ),
                            look =
                                ToolLook(
                                    icon = "edit",
                                    title = "Edit big.kt",
                                    path = "/w/big.kt",
                                    hasDetail = true,
                                    detailVer = detailVer,
                                ),
                        ),
                    ),
            )

        runtime.showChat(
            "时间线延迟 Diff",
            listOf(
                UserItem("u1", "改文件"),
                diffItem(
                    status = ToolStatus.Running,
                    numbered = false,
                    detailVer = "r1",
                    addedCount = 12,
                    totalLineCount = 30,
                ),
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

        // 先展开工作组进入时间线，再点开 FileEditStepRow（内部是 header = false 的 FileChangeCard）。
        val groupHeader = Strings.chatWorkRunningStep(1, "Edit big.kt")
        awaitUi(5_000) {
            compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(groupHeader).performClick()

        awaitUi(5_000) {
            compose.onAllNodesWithText("Edit big.kt").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Edit big.kt").performClick()

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("running preview line 1", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(1, calls.get())

        val runningKey =
            ToolDetailCacheKey(
                langTag = runtime.toolDetailCacheLangTag(),
                subagentId = "",
                stepId = "edit-row-1",
                promptId = "",
                resultInDetail = false,
                detailVer = "r1",
            )
        assertNull(
            "running preview must not populate toolDetailCache",
            conv.toolDetailCache.get(runningKey),
        )

        // 收着的长对比只露头尾，底栏显示「查看完整 Diff」与省略行数；点击进整页，能看到中间的行，返回后再往下。
        compose.onNodeWithText(Strings.chatOmittedLines(4)).assertExists()
        val showAllText = Strings.chatViewFullDiff()
        awaitUi(5_000) {
            compose.onAllNodesWithText(showAllText).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText(showAllText).performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("running preview line 9", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose
            .onAllNodesWithContentDescription(Strings.commonBack())
            .filterToOne(hasClickAction())
            .performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("running preview line 9", substring = true)
                .fetchSemanticsNodes()
                .isEmpty()
        }

        // 工具结束并更新行数统计与 detailVer，确认自动重拉且这一步保持展开、预览尾部露出最后一行。
        currentResponse.set(
            deferredDiffResponse(
                numbered = true,
                lines =
                    (1..17).map { idx -> "final numbered line $idx" to idx } +
                        listOf("final numbered line 42" to 42),
            ),
        )
        runtime.showChat(
            "时间线延迟 Diff",
            listOf(
                UserItem("u1", "改文件"),
                diffItem(
                    status = ToolStatus.Success,
                    numbered = true,
                    detailVer = "d2",
                    addedCount = 18,
                    totalLineCount = 36,
                ),
            ),
        )

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("final numbered line 42", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertTrue("expected tool.detail re-fetch after running->success", calls.get() >= 2)
        assertEquals(
            0,
            compose
                .onAllNodesWithText("running preview line 1", substring = true)
                .fetchSemanticsNodes()
                .size,
        )
    }

    private fun deferredDiffResponse(numbered: Boolean, lines: List<Pair<String, Int?>>) =
        buildJsonObject {
            put("text", "")
            put(
                "diff",
                buildJsonObject {
                    put("path", "/w/big.kt")
                    put("numbered", numbered)
                    put(
                        "hunks",
                        buildJsonArray {
                            add(
                                buildJsonObject {
                                    put(
                                        "lines",
                                        buildJsonArray {
                                            lines.forEach { (text, newLine) ->
                                                add(
                                                    buildJsonObject {
                                                        put("kind", "added")
                                                        put("text", text)
                                                        if (newLine != null) put("new", newLine)
                                                    },
                                                )
                                            }
                                        },
                                    )
                                },
                            )
                        },
                    )
                },
            )
        }

    private fun checkDeferredDiffCompletion(runningVer: String, completedVer: String) {
        val calls = AtomicInteger(0)
        val currentResponse =
            AtomicReference(
                buildJsonObject {
                    put("text", "")
                    put(
                        "diff",
                        buildJsonObject {
                            put("path", "/w/big.kt")
                            put("numbered", false)
                            put(
                                "hunks",
                                buildJsonArray {
                                    add(
                                        buildJsonObject {
                                            put(
                                                "lines",
                                                buildJsonArray {
                                                    add(
                                                        buildJsonObject {
                                                            put("kind", "added")
                                                            put("text", "running preview line")
                                                        },
                                                    )
                                                },
                                            )
                                        },
                                    )
                                },
                            )
                        },
                    )
                },
            )
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("tool.detail") {
                calls.incrementAndGet()
                currentResponse.get()
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        conv.ensureOpened()
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(conv) != null }

        fun diffItem(
            status: ToolStatus,
            numbered: Boolean,
            detailVer: String,
            addedCount: Int,
            totalLineCount: Int,
        ) =
            WorkItem(
                id = "w-diff",
                steps =
                    listOf(
                        ToolStep(
                            id = "edit-1",
                            name = "Edit",
                            input = buildJsonObject { put("file_path", "/w/big.kt") },
                            status = status,
                            result = "",
                            diff =
                                FileDiff(
                                    created = false,
                                    hunks = emptyList(),
                                    path = "/w/big.kt",
                                    numbered = numbered,
                                    deferred = true,
                                    addedCount = addedCount,
                                    removedCount = 0,
                                    totalLineCount = totalLineCount,
                                ),
                            look =
                                ToolLook(
                                    icon = "edit",
                                    title = "Edit big.kt",
                                    path = "/w/big.kt",
                                    hasDetail = true,
                                    detailVer = detailVer,
                                ),
                        ),
                    ),
            )

        runtime.showChat(
            "延迟 Diff",
            listOf(
                UserItem("u1", "改文件"),
                diffItem(
                    status = ToolStatus.Running,
                    numbered = false,
                    detailVer = runningVer,
                    addedCount = 12,
                    totalLineCount = 30,
                ),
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

        // Expand WorkGroup and open the file edit step while tool is still Running.
        val groupHeader = Strings.chatWorkRunningStep(1, "Edit big.kt")
        runCatching {
            awaitUi(3_000) {
                compose.onAllNodesWithText(groupHeader).fetchSemanticsNodes().isNotEmpty()
            }
        }
            .onFailure { err ->
                throw AssertionError(
                    "missing groupHeader tree:\n" +
                        compose.onRoot(useUnmergedTree = true).printToString(),
                    err,
                )
            }
        compose.onNodeWithText(groupHeader).performClick()
        awaitUi(3_000) {
            compose.onAllNodesWithText("Edit big.kt").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Edit big.kt").performClick()
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("running preview line", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertEquals(1, calls.get())

        // Running preview MUST NOT be stored in conversation.toolDetailCache.
        val runningKey =
            ToolDetailCacheKey(
                langTag = runtime.toolDetailCacheLangTag(),
                subagentId = "",
                stepId = "edit-1",
                promptId = "",
                resultInDetail = false,
                detailVer = runningVer,
            )
        assertNull(
            "running preview must not populate toolDetailCache",
            conv.toolDetailCache.get(runningKey),
        )

        // Tool finishes with final numbered diff.
        currentResponse.set(
            buildJsonObject {
                put("text", "")
                put(
                    "diff",
                    buildJsonObject {
                        put("path", "/w/big.kt")
                        put("numbered", true)
                        put(
                            "hunks",
                            buildJsonArray {
                                add(
                                    buildJsonObject {
                                        put(
                                            "lines",
                                            buildJsonArray {
                                                add(
                                                    buildJsonObject {
                                                        put("kind", "added")
                                                        put("text", "final numbered line 42")
                                                        put("new", 42)
                                                    },
                                                )
                                            },
                                        )
                                    },
                                )
                            },
                        )
                    },
                )
            },
        )
        // 完成时同步改变 lineCount 与 added，验证用户已展开的卡片不会因统计变动自动收起，且自动重拉最终对比。
        runtime.showChat(
            "延迟 Diff",
            listOf(
                UserItem("u1", "改文件"),
                diffItem(
                    status = ToolStatus.Success,
                    numbered = true,
                    detailVer = completedVer,
                    addedCount = 18,
                    totalLineCount = 36,
                ),
            ),
        )

        awaitUi(5_000) {
            compose
                .onAllNodesWithText("final numbered line 42", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertTrue("expected tool.detail re-fetch after running->success", calls.get() >= 2)
        assertEquals(
            0,
            compose
                .onAllNodesWithText("running preview line", substring = true)
                .fetchSemanticsNodes()
                .size,
        )
    }
}

private fun com.dzshzx.zeta.core.ZetaRuntime.toolDetailCacheLangTag(): String = UiLanguage.current
