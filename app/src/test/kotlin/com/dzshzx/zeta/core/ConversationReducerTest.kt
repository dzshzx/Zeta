package com.dzshzx.zeta.core

import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.snapshots.SnapshotStateObserver
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.ItemAppend
import com.dzshzx.zeta.core.conv.ItemsChange
import com.dzshzx.zeta.core.conv.StepPatch
import com.dzshzx.zeta.core.conv.StepPatchUpdate
import com.dzshzx.zeta.core.conv.SubagentMeta
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.hub.ChatOmittedField
import com.dzshzx.zeta.core.hub.HubBackgroundInfo
import com.dzshzx.zeta.core.hub.HubChatState
import com.dzshzx.zeta.phone.testSettings
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class ConversationReducerTest {
    @Test
    fun rejectsOverflowingItemRanges() {
        for ((at, remove) in listOf(Int.MAX_VALUE to 1, 1 to Int.MAX_VALUE)) {
            val change = ItemsChange(full = false, at = at, remove = remove, items = emptyList())
            assertEquals(null, change.applyTo(emptyList()))
        }
    }

    private fun initialSnapshot(sessionId: String? = null) =
        ConversationSnapshot(
            key = sessionId ?: "new-test-1",
            initialCwd = "/workspace",
            initialSession = sessionId,
            initialTitle = "",
            initialHarness = Harnesses.CLAUDE,
        )

    private fun permission(id: String) =
        PermissionRequest(
            requestId = id,
            toolName = "Bash",
            input = JsonObject(emptyMap()),
            notice = "执行 $id",
            look = ToolLook(icon = "terminal", title = "执行 $id"),
        )

    private fun chatState(
        convId: String = "c-1",
        connected: Boolean = true,
        busy: Boolean = false,
        title: String = "",
        items: List<ItemsChange> = emptyList(),
        omitted: Set<ChatOmittedField> = emptySet(),
        prompts: List<UserPrompt> = emptyList(),
    ) =
        HubChatState(
            convId = convId,
            backend = "r-1",
            opening = false,
            connected = connected,
            problem = if (connected) null else "disconnected",
            handing = false,
            handoffProblem = null,
            state =
                ConvState(
                    session = "s-1",
                    title = title,
                    busy = busy,
                    prompts = prompts,
                ),
            itemChanges = items,
            omittedFields = omitted,
        )

    @Test
    fun sessionChangeDoesNotCarryOverTitle() {
        val original =
            ConversationReducer.reduce(
                    initialSnapshot("old"),
                    ConversationEvent.HubSessionMetadata("old", title = "原题"),
                )
                .snapshot
        val reset =
            ConversationReducer.reduce(original, ConversationEvent.HubSessionMetadata("new"))
        assertEquals("", reset.snapshot.view.state.title)
        assertEquals(null, reset.effects.titleChanged)
    }

    @Test
    fun blankOpenLifecycleResetsOnFailureAndAttachesOnSuccess() {
        val s0 = initialSnapshot()
        val r1 = ConversationReducer.reduce(s0, ConversationEvent.BeginBlankOpen)
        assertEquals(ConversationOpenPhase.OpeningBlank, r1.snapshot.openPhase)

        val r2 = ConversationReducer.reduce(r1.snapshot, ConversationEvent.BlankOpenFailed)
        assertEquals(ConversationOpenPhase.Idle, r2.snapshot.openPhase)

        val r3 = ConversationReducer.reduce(r2.snapshot, ConversationEvent.BeginBlankOpen)
        val r4 = ConversationReducer.reduce(r3.snapshot, ConversationEvent.BlankOpenSucceeded)
        assertEquals(ConversationOpenPhase.Attached, r4.snapshot.openPhase)
    }

    @Test
    fun outOfOrderDeltaAndStaleEventsAreIgnoredWhileFullResyncReanchorsSeq() {
        val s0 = initialSnapshot("s-1")
        val p10 =
            ConversationReducer.reduce(
                s0,
                ConversationEvent.HubProjection(
                    chat = chatState(busy = true, title = "新标题"),
                    seq = 10L,
                    full = false,
                ),
            )
        assertTrue(p10.snapshot.busy)
        assertEquals(10L, p10.snapshot.lastProjectionSeq)

        val staleDelta =
            ConversationReducer.reduce(
                p10.snapshot,
                ConversationEvent.HubProjection(
                    chat = chatState(busy = false, title = "旧标题"),
                    seq = 8L,
                    full = false,
                ),
            )
        assertTrue(staleDelta.snapshot.busy)
        assertEquals("新标题", staleDelta.snapshot.view.state.title)

        val staleFinished =
            ConversationReducer.reduce(
                p10.snapshot,
                ConversationEvent.HubTurnFinished(
                    stopped = false,
                    text = "已完成",
                    answer = "旧轮回答",
                    seq = 9L,
                ),
            )
        assertTrue("落后序号的 turnFinished 不得覆盖新忙碌态", staleFinished.snapshot.busy)
        assertEquals("旧轮回答", staleFinished.effects.turnFinished?.answer)

        val stalePending =
            ConversationReducer.reduce(
                p10.snapshot,
                ConversationEvent.HubPendingChanged(listOf(permission("req-old")), seq = 10L),
            )
        assertTrue(stalePending.snapshot.prompts.isEmpty())

        val reconnectFull =
            ConversationReducer.reduce(
                p10.snapshot,
                ConversationEvent.HubProjection(
                    chat = chatState(connected = true, busy = false, title = "重连后标题"),
                    seq = 1L,
                    full = true,
                ),
            )
        assertFalse(reconnectFull.snapshot.busy)
        assertEquals(1L, reconnectFull.snapshot.lastProjectionSeq)
        assertEquals("重连后标题", reconnectFull.snapshot.view.state.title)
    }

    @Test
    fun incrementalAppendMergesAndOutOfBoundsMarksStaleUntilFullSnapshot() {
        val s0 = initialSnapshot("s-1")
        val fullItems =
            ItemsChange(
                full = true,
                at = 0,
                remove = 0,
                items = listOf(AnswerItem("a1", "你好", streaming = true)),
            )
        val r1 =
            ConversationReducer.reduce(
                s0,
                ConversationEvent.HubProjection(
                    chat = chatState(busy = true, items = listOf(fullItems)),
                    seq = 1L,
                    full = true,
                ),
            )
        assertTrue(r1.effects.itemsFit)
        assertEquals("你好", (r1.snapshot.view.items.single() as AnswerItem).text)

        val append =
            ItemsChange(
                full = false,
                at = 0,
                remove = 0,
                items = emptyList(),
                append = ItemAppend(id = "a1", stepId = "", text = "，世界"),
            )
        val r2 =
            ConversationReducer.reduce(
                r1.snapshot,
                ConversationEvent.HubProjection(
                    chat = chatState(busy = true, items = listOf(append)),
                    seq = 2L,
                    full = false,
                ),
            )
        assertTrue(r2.effects.itemsFit)
        assertEquals("你好，世界", (r2.snapshot.view.items.single() as AnswerItem).text)

        val bad = ItemsChange(full = false, at = 99, remove = 1, items = emptyList())
        val r3 =
            ConversationReducer.reduce(
                r2.snapshot,
                ConversationEvent.HubProjection(
                    chat = chatState(busy = true, items = listOf(bad)),
                    seq = 3L,
                    full = false,
                ),
            )
        assertFalse(r3.effects.itemsFit)
        assertTrue(r3.snapshot.hubItemsStale)
        assertEquals("你好，世界", (r3.snapshot.view.items.single() as AnswerItem).text)

        val resync =
            ItemsChange(
                full = true,
                at = 0,
                remove = 0,
                items = listOf(AnswerItem("a1", "重同步完整回答", streaming = false)),
            )
        val r4 =
            ConversationReducer.reduce(
                r3.snapshot,
                ConversationEvent.HubProjection(
                    chat = chatState(busy = false, items = listOf(resync)),
                    seq = 4L,
                    full = true,
                ),
            )
        assertTrue(r4.effects.itemsFit)
        assertFalse(r4.snapshot.hubItemsStale)
        assertEquals("重同步完整回答", (r4.snapshot.view.items.single() as AnswerItem).text)
    }

    @Test
    fun lateBackgroundSnapshotDoesNotOverwriteSettledBusyPromptsOrReleased() {
        val s0 = initialSnapshot()
        val started = ConversationReducer.reduce(s0, ConversationEvent.BackgroundSendStarted)
        val baseRev = started.snapshot.revision
        assertTrue(started.snapshot.busy)

        val finished =
            ConversationReducer.reduce(
                started.snapshot,
                ConversationEvent.HubTurnFinished(stopped = false, text = "完成", answer = "OK"),
            )
        val withPrompt =
            ConversationReducer.reduce(
                finished.snapshot,
                ConversationEvent.HubPendingChanged(listOf(permission("req-new"))),
            )

        val lateInfo =
            HubBackgroundInfo(
                convId = "c-bg",
                backend = "r-1",
                sessionId = "s-bg",
                key = "k-bg",
                title = "后台任务",
                cwd = "/workspace",
                harness = Harnesses.CLAUDE,
                busy = true,
                prompts = emptyList(),
            )
        val afterLate =
            ConversationReducer.reduce(
                withPrompt.snapshot,
                ConversationEvent.HubBackgroundSnapshot(lateInfo, baseRevision = baseRev),
            )
        assertFalse("晚到快照不得复活已结束的 busy", afterLate.snapshot.busy)
        assertEquals(listOf("req-new"), afterLate.snapshot.prompts.map { it.requestId })
        assertEquals("s-bg", afterLate.snapshot.sessionId)

        val released =
            ConversationReducer.reduce(
                started.snapshot,
                ConversationEvent.ReleaseRequested(hasUnattended = true),
            )
        assertTrue(released.snapshot.released)
        val afterReleaseLate =
            ConversationReducer.reduce(
                released.snapshot,
                ConversationEvent.HubBackgroundSnapshot(lateInfo, baseRevision = baseRev),
            )
        assertTrue(afterReleaseLate.snapshot.released)
        assertFalse(afterReleaseLate.snapshot.busy)
    }

    @Test
    fun stepPatchUpdatesAndAppendsWorkStepsWithBoundsGuard() {
        val w0 =
            WorkItem(
                id = "w1",
                steps =
                    listOf(
                        ToolStep(
                            id = "s1",
                            name = "Read",
                            input = null,
                            status = ToolStatus.Running,
                            result = "",
                            look = ToolLook(icon = "file", title = "读取", hasDetail = true),
                        ),
                    ),
            )
        val r1 =
            ConversationReducer.reduce(
                initialSnapshot(),
                ConversationEvent.HubProjection(
                    chat =
                        chatState(
                            busy = true,
                            items =
                                listOf(
                                    ItemsChange(
                                        full = true,
                                        at = 0,
                                        remove = 0,
                                        items = listOf(w0),
                                    ),
                                ),
                        ),
                    seq = 1L,
                    full = true,
                ),
            )
        val patch =
            ItemsChange(
                full = false,
                at = 0,
                remove = 0,
                items = emptyList(),
                stepPatch =
                    StepPatch(
                        id = "w1",
                        updates =
                            listOf(
                                StepPatchUpdate(
                                    index = 0,
                                    step =
                                        ToolStep(
                                            id = "s1",
                                            name = "Read",
                                            input = null,
                                            status = ToolStatus.Success,
                                            result = "done",
                                            look =
                                                ToolLook(
                                                    icon = "file",
                                                    title = "读取",
                                                    hasDetail = true,
                                                ),
                                        ),
                                ),
                            ),
                        append =
                            listOf(
                                ToolStep(
                                    id = "s2",
                                    name = "Bash",
                                    input = null,
                                    status = ToolStatus.Running,
                                    result = "",
                                    look =
                                        ToolLook(icon = "terminal", title = "执行", hasDetail = true),
                                ),
                            ),
                    ),
            )
        val r2 =
            ConversationReducer.reduce(
                r1.snapshot,
                ConversationEvent.HubProjection(
                    chat = chatState(busy = true, items = listOf(patch)),
                    seq = 2L,
                    full = false,
                ),
            )
        assertTrue(r2.effects.itemsFit)
        val patchedWork = r2.snapshot.view.items.single() as WorkItem
        assertEquals(2, patchedWork.steps.size)
        assertEquals(ToolStatus.Success, (patchedWork.steps[0] as ToolStep).status)
        assertEquals("s2", patchedWork.steps[1].id)

        val badPatch =
            ItemsChange(
                full = false,
                at = 0,
                remove = 0,
                items = emptyList(),
                stepPatch =
                    StepPatch(
                        id = "w1",
                        updates = listOf(StepPatchUpdate(index = 9, step = patchedWork.steps[0])),
                    ),
            )
        val r3 =
            ConversationReducer.reduce(
                r2.snapshot,
                ConversationEvent.HubProjection(
                    chat = chatState(busy = true, items = listOf(badPatch)),
                    seq = 3L,
                    full = false,
                ),
            )
        assertFalse(r3.effects.itemsFit)
        assertTrue(r3.snapshot.hubItemsStale)
    }

    @Test
    fun dedupActiveTasksIgnoresTreeAndSwarmWhenProcessDead() {
        val tree =
            ChatAgentTree(
                mode = "boost",
                boostKind = "coding",
                hasNonSwarm = true,
                totalNodes = 2,
                activeCount = 1,
                roots =
                    listOf(
                        ChatAgentTreeRoot(id = "node-1", role = "DeepCoder", status = "running"),
                    ),
            )
        val swarm =
            SwarmState(
                title = "Demo",
                workingCount = 2,
                members = listOf(SwarmMember()),
            )

        assertEquals(
            0,
            dedupActiveTasks(
                activeTasks = 0,
                process = false,
                tasks = emptyList(),
                swarm = swarm,
                agentTree = tree,
            ),
        )
        val deadState =
            ConvState(
                process = false,
                activeTasks = 0,
                agentTree = tree,
                swarm = swarm,
            )
        assertEquals(0, ConversationReducer.countRunning(deadState))

        val cmdTask =
            BackgroundTask(
                id = "cmd-1",
                type = "bash",
                kind = TaskKind.Command,
                description = "执行测试",
                command = "go test ./...",
                agentType = null,
                toolUseId = null,
                startedAt = 1_000L,
                state = TaskState.Running,
            )
        assertEquals(
            1,
            dedupActiveTasks(
                activeTasks = 0,
                process = false,
                tasks = listOf(cmdTask),
                swarm = swarm,
                agentTree = tree,
            ),
        )

        assertEquals(
            4,
            dedupActiveTasks(
                activeTasks = 0,
                process = true,
                tasks = listOf(cmdTask),
                swarm = swarm,
                agentTree = tree,
            ),
        )
    }

    @Test
    fun sendSucceededPromotesIdleToAttachedSoReleaseIsAccepted() {
        val sending = ConversationReducer.reduce(initialSnapshot(), ConversationEvent.SendStarted)
        val sent = ConversationReducer.reduce(sending.snapshot, ConversationEvent.SendSucceeded)
        assertEquals(ConversationOpenPhase.Attached, sent.snapshot.openPhase)
        assertFalse(sent.snapshot.sending)

        val released =
            ConversationReducer.reduce(
                sent.snapshot,
                ConversationEvent.ReleaseRequested(hasUnattended = false),
            )
        assertTrue("发送成功后即便首帧投影尚未到达，释放请求也应被接受", released.effects.releaseAccepted)
        assertTrue(released.snapshot.released)
    }

    @Test
    fun onlyReconnectingIdleReportsTheTurnThatEndedOffline() {
        val running =
            ConversationReducer.reduce(
                    initialSnapshot("s-1"),
                    ConversationEvent.HubProjection(chatState(busy = true), seq = 1L),
                )
                .snapshot
        assertTrue(running.busy)
        val offline =
            ConversationReducer.reduce(
                running,
                ConversationEvent.HubProjection(chatState(connected = false), seq = 2L),
            )
        assertFalse(offline.snapshot.view.connected)
        assertFalse("断线时还不知道结束没有", offline.effects.turnEndedOffline)

        fun reconnect(event: ConversationEvent) =
            ConversationReducer.reduce(offline.snapshot, event)

        fun background(busy: Boolean) =
            ConversationEvent.HubBackgroundSnapshot(
                HubBackgroundInfo(
                    convId = "c-1",
                    backend = "r-1",
                    sessionId = "s-1",
                    key = "k-1",
                    title = "",
                    cwd = "/workspace",
                    harness = Harnesses.CLAUDE,
                    busy = busy,
                    prompts = emptyList(),
                ),
            )
        val view = offline.snapshot.view
        val idle =
            listOf(
                ConversationEvent.HubProjection(chatState(), seq = 3L),
                ConversationEvent.MirrorView(view.copy(connected = true)),
                background(busy = false),
            )
        for (event in idle) {
            val result = reconnect(event)
            assertTrue(result.snapshot.view.connected)
            assertTrue("$event", result.effects.turnEndedOffline)
        }
        val stillRunning =
            listOf(
                ConversationEvent.HubProjection(chatState(busy = true), seq = 3L),
                ConversationEvent.MirrorView(
                    view.copy(state = view.state.copy(busy = true), connected = true),
                ),
                background(busy = true),
                // 等确认的事件会抢在重连后的整份状态前面到，这时 busy 还是断线时清掉的旧值
                ConversationEvent.HubPendingChanged(listOf(permission("req-1")), seq = 3L),
            )
        for (event in stillRunning) {
            val result = reconnect(event)
            assertTrue(result.snapshot.view.connected)
            assertFalse("$event", result.effects.turnEndedOffline)
        }

        // 停在等确认上断线，重连后先听说“没有要确认的了”：结论推迟到下一份带 busy 的状态，不能丢掉
        val prompting =
            ConversationReducer.reduce(
                    offline.snapshot,
                    ConversationEvent.HubPendingChanged(listOf(permission("req-1")), seq = 3L),
                )
                .snapshot
        val heard =
            ConversationReducer.reduce(
                prompting,
                ConversationEvent.HubPendingChanged(emptyList(), seq = 3L),
            )
        assertFalse(heard.effects.turnEndedOffline)
        fun afterwards(busy: Boolean) =
            ConversationReducer.reduce(
                    heard.snapshot,
                    ConversationEvent.HubProjection(chatState(busy = busy), seq = 4L),
                )
                .effects
                .turnEndedOffline
        assertTrue("那一轮确实结束了", afterwards(busy = false))
        assertFalse("那一轮还在跑", afterwards(busy = true))

        // 断线前取的后台快照晚到：它的 busy 比断线还旧，不作数
        val staleInfo =
            ConversationReducer.reduce(
                offline.snapshot,
                background(busy = true).copy(baseRevision = 0L),
            )
        assertFalse(staleInfo.effects.turnEndedOffline)
        assertTrue(
            ConversationReducer.reduce(
                    staleInfo.snapshot,
                    ConversationEvent.HubProjection(chatState(), seq = 3L),
                )
                .effects
                .turnEndedOffline,
        )

        val idleAgain =
            ConversationReducer.reduce(
                running,
                ConversationEvent.HubProjection(chatState(), seq = 2L),
            )
        assertFalse("一直连着的正常结束走结束事件", idleAgain.effects.turnEndedOffline)
    }

    @Test
    fun hubClosedLetsGoOfThePhone() {
        val sending = ConversationReducer.reduce(initialSnapshot(), ConversationEvent.SendStarted)
        val closed = ConversationReducer.reduce(sending.snapshot, ConversationEvent.HubClosed)
        assertFalse(closed.snapshot.busy)
        assertTrue("对话收掉了，手机工具也要放开", closed.effects.detachPhone)
    }

    @Test
    fun lateSendSucceededAfterHubClosedDoesNotPromoteIdleToAttached() {
        val sending = ConversationReducer.reduce(initialSnapshot(), ConversationEvent.SendStarted)
        val closed = ConversationReducer.reduce(sending.snapshot, ConversationEvent.HubClosed)
        assertEquals(ConversationOpenPhase.Idle, closed.snapshot.openPhase)
        assertFalse(closed.snapshot.sending)

        val lateSucceeded =
            ConversationReducer.reduce(closed.snapshot, ConversationEvent.SendSucceeded)
        assertEquals(
            "断连复位后晚到的 SendSucceeded 不得把 Idle 误推成 Attached",
            ConversationOpenPhase.Idle,
            lateSucceeded.snapshot.openPhase,
        )
    }

    @Test
    fun hubBoundAllowsReleaseAfterSendFailedAndDoesNotResurrectReleased() {
        val sending = ConversationReducer.reduce(initialSnapshot(), ConversationEvent.SendStarted)
        val bound = ConversationReducer.reduce(sending.snapshot, ConversationEvent.HubBound)
        assertEquals(ConversationOpenPhase.Attached, bound.snapshot.openPhase)

        val failed =
            ConversationReducer.reduce(
                bound.snapshot,
                ConversationEvent.SendFailed(
                    notice = NoticeItem("n1", "发送失败", error = true),
                    putBack = QueuedMessage("q1", "你好", emptyList(), emptyList()),
                ),
            )
        assertEquals(ConversationOpenPhase.Attached, failed.snapshot.openPhase)
        assertFalse(failed.snapshot.sending)

        val released =
            ConversationReducer.reduce(
                failed.snapshot,
                ConversationEvent.ReleaseRequested(hasUnattended = false),
            )
        assertTrue("已绑定 conv_id 后即使发送失败，释放请求也应被接受", released.effects.releaseAccepted)
        assertTrue(released.snapshot.released)

        val lateBound = ConversationReducer.reduce(released.snapshot, ConversationEvent.HubBound)
        assertEquals(ConversationOpenPhase.Released, lateBound.snapshot.openPhase)
    }

    @Test
    fun streamingRowsKeepTheirIdentityWhileVisibleTextAndBlurAdvance() {
        for (answer in listOf(true, false)) {
            val conv =
                Conversation(
                    ConversationStore(DeviceSettingsStore(testSettings())),
                    "/workspace",
                    null,
                    "",
                )
            fun row(text: String, streaming: Boolean): ChatItem =
                if (answer) AnswerItem("a", text, streaming) else ThoughtItem("a", text, streaming)
            var seq = 0L
            fun push(change: ItemsChange) {
                assertTrue(
                    conv.applyHubProjection(chatState(items = listOf(change)), ++seq, change.full),
                )
            }
            fun append(text: String) =
                push(
                    ItemsChange(false, 1, 0, emptyList(), append = ItemAppend("a", text = text)),
                )
            push(ItemsChange(true, 0, 0, listOf(UserItem("u", "问题"), row("", true))))
            val blank = conv.messageRows
            append("首")
            val rows = conv.messageRows
            assertNotSame(blank, rows)
            append("段")
            append("文字")
            assertSame(rows, conv.messageRows)
            assertEquals(row("首段文字", true), conv.listItems[1])
            assertEquals(row("首段文字", true), conv.items[1])
            push(ItemsChange(false, 1, 1, listOf(row("最终正文", false))))
            assertEquals(row("最终正文", false), conv.messageRows[1])
            append("补充")
            assertEquals(row("最终正文补充", false), conv.messageRows[1])
            push(ItemsChange(false, 0, 0, listOf(UserItem("older", "前文"))))
            assertEquals(conv.items, conv.messageRows)
        }
    }

    @Test
    fun collapsedThinkingAppendsKeepListItemsReferenceUntilStatusOrToolChanges() {
        val conv =
            Conversation(
                ConversationStore(DeviceSettingsStore(testSettings())),
                "/workspace",
                null,
                "",
            )
        val initialItems =
            listOf<ChatItem>(
                UserItem("u1", "你好"),
                WorkItem("w1", listOf(ThinkingStep("t1", "", running = true, seconds = null))),
            )
        assertTrue(
            conv.applyHubProjection(
                chatState(
                    busy = true,
                    items =
                        listOf(ItemsChange(full = true, at = 0, remove = 0, items = initialItems)),
                ),
                seq = 1L,
                full = true,
            ),
        )
        val afterBlank = conv.listItems
        assertEquals("", ((conv.items[1] as WorkItem).steps.single() as ThinkingStep).text)

        fun appendThinking(seq: Long, delta: String) {
            assertTrue(
                conv.applyHubProjection(
                    chatState(
                        busy = true,
                        items =
                            listOf(
                                ItemsChange(
                                    full = false,
                                    at = 1,
                                    remove = 0,
                                    items = emptyList(),
                                    append = ItemAppend(id = "w1", stepId = "t1", text = delta),
                                ),
                            ),
                    ),
                    seq = seq,
                    full = false,
                ),
            )
        }

        appendThinking(2L, "先想")
        val afterFirstNonBlank = conv.listItems
        assertNotSame("首次出现非空白思考应更新 listItems", afterBlank, afterFirstNonBlank)
        assertEquals("先想", ((conv.items[1] as WorkItem).steps.single() as ThinkingStep).text)

        appendThinking(3L, "一步")
        assertSame(afterFirstNonBlank, conv.listItems)
        appendThinking(4L, "，再算")
        assertSame(afterFirstNonBlank, conv.listItems)
        appendThinking(5L, "一下")
        assertSame("连续非空白思考追加应保持同一 listItems 引用", afterFirstNonBlank, conv.listItems)
        assertEquals(
            "先想一步，再算一下",
            ((conv.items[1] as WorkItem).steps.single() as ThinkingStep).text,
        )
        assertEquals(
            "先想一步，再算一下",
            conv.liveThinkingText("w1", "t1", fallback = ""),
        )

        val finishPatch =
            ItemsChange(
                full = false,
                at = 1,
                remove = 0,
                items = emptyList(),
                stepPatch =
                    StepPatch(
                        id = "w1",
                        updates =
                            listOf(
                                StepPatchUpdate(
                                    index = 0,
                                    step =
                                        ThinkingStep(
                                            "t1",
                                            "先想一步，再算一下",
                                            running = false,
                                            seconds = 4,
                                        ),
                                ),
                            ),
                    ),
            )
        assertTrue(
            conv.applyHubProjection(
                chatState(busy = true, items = listOf(finishPatch)),
                seq = 6L,
                full = false,
            ),
        )
        assertNotSame("思考状态结束必须立即更新 listItems", afterFirstNonBlank, conv.listItems)
        val finishedStep = (conv.listItems[1] as WorkItem).steps.single() as ThinkingStep
        assertFalse(finishedStep.running)
        assertEquals(4, finishedStep.seconds)
        assertEquals("先想一步，再算一下", finishedStep.text)

        val afterFinish = conv.listItems
        assertTrue(
            conv.applyHubProjection(
                chatState(
                    busy = false,
                    items =
                        listOf(
                            ItemsChange(
                                full = true,
                                at = 0,
                                remove = 0,
                                items =
                                    listOf(
                                        UserItem("u1", "你好"),
                                        WorkItem(
                                            "w1",
                                            listOf(
                                                ThinkingStep(
                                                    "t1",
                                                    "先想一步，再算一下（历史补全）",
                                                    running = false,
                                                    seconds = 4,
                                                ),
                                            ),
                                        ),
                                    ),
                            ),
                        ),
                ),
                seq = 7L,
                full = true,
            ),
        )
        assertNotSame("已结束的 ThinkingStep 正文更新必须同步进 listItems", afterFinish, conv.listItems)
        assertEquals(
            "先想一步，再算一下（历史补全）",
            ((conv.listItems[1] as WorkItem).steps.single() as ThinkingStep).text,
        )
    }

    @Test
    fun notStartedAndHarnessChecksDoNotSubscribeToStreamingTextWhenHasItemsTrue() {
        val conv =
            Conversation(
                ConversationStore(DeviceSettingsStore(testSettings())),
                "/workspace",
                null,
                "",
            )
        assertTrue(
            conv.applyHubProjection(
                chatState(
                    busy = true,
                    items =
                        listOf(
                            ItemsChange(
                                full = true,
                                at = 0,
                                remove = 0,
                                items =
                                    listOf(
                                        UserItem("u1", "你好"),
                                        AnswerItem("a1", "回", streaming = true),
                                    ),
                            ),
                        ),
                ),
                seq = 1L,
                full = true,
            ),
        )

        var invalidations = 0
        val observer = SnapshotStateObserver { it() }
        observer.start()
        try {
            observer.observeReads("guards", { invalidations++ }) {
                conv.notStarted
                conv.canSwitchHarness
                conv.canEditLaunch
            }
            Snapshot.sendApplyNotifications()
            assertEquals(0, invalidations)

            assertTrue(
                conv.applyHubProjection(
                    chatState(
                        busy = true,
                        items =
                            listOf(
                                ItemsChange(
                                    full = false,
                                    at = 1,
                                    remove = 0,
                                    items = emptyList(),
                                    append = ItemAppend(id = "a1", stepId = "", text = "答流式内容"),
                                ),
                            ),
                    ),
                    seq = 2L,
                    full = false,
                ),
            )
            Snapshot.sendApplyNotifications()
            assertEquals(
                "已有非空条目后追加流式文本不应触发 notStarted / canSwitchHarness / canEditLaunch 失效",
                0,
                invalidations,
            )
        } finally {
            observer.stop()
        }
    }

    @Test
    fun subagentLiveTextUpdatesKeepListViewReferenceWhileRefreshingLiveText() {
        val conv =
            Conversation(
                ConversationStore(DeviceSettingsStore(testSettings())),
                "/workspace",
                null,
                "",
            )
        val meta = SubagentMeta(agentId = "sub-1", agentType = "coder", description = "实现功能")
        fun snapshot(
            thinkingText: String,
            thinkingRunning: Boolean = true,
            answerText: String = "",
            answerStreaming: Boolean = true,
            thoughtText: String = "",
            thoughtStreaming: Boolean = true,
            state: SubagentState = SubagentState.Running,
            toolUses: Int = 1,
            answerImages: AnswerImages? = null,
            extraItems: List<ChatItem> = emptyList(),
        ): ConvSubagent {
            val baseItems =
                ArrayList<ChatItem>().apply {
                    add(UserItem("u1", "请完成任务"))
                    add(
                        WorkItem(
                            "w1",
                            ArrayList<WorkStep>().apply {
                                add(
                                    ToolStep(
                                        id = "tool-1",
                                        name = "Read",
                                        input = null,
                                        status = ToolStatus.Success,
                                        result = "ok",
                                        look = ToolLook("file", "读取源码"),
                                    ),
                                )
                                add(
                                    ThinkingStep(
                                        id = "t1",
                                        text = thinkingText,
                                        running = thinkingRunning,
                                        seconds = if (thinkingRunning) null else 2,
                                    ),
                                )
                            },
                        ),
                    )
                    add(
                        AnswerItem(
                            id = "a1",
                            text = answerText,
                            streaming = answerStreaming,
                            answerImages = answerImages,
                        ),
                    )
                    add(ThoughtItem(id = "th1", text = thoughtText, streaming = thoughtStreaming))
                    addAll(extraItems)
                }
            return ConvSubagent(
                toolUseId = "agent-1",
                meta = meta.copy(),
                state = state,
                prompt = "请完成任务",
                toolUses = toolUses,
                items = baseItems,
                modelName = "Model X",
            )
        }

        conv.applySubagent(snapshot(thinkingText = "", answerText = "", thoughtText = ""))
        val blankView = conv.subagentListView("agent-1")

        // 空白转非空必须更新 listView（排版和等待态需要切换）
        conv.applySubagent(snapshot(thinkingText = "先分析", answerText = "", thoughtText = ""))
        val thinkingView = conv.subagentListView("agent-1")
        assertNotSame("思考空白转非空必须更新 subagentListView", blankView, thinkingView)

        conv.applySubagent(
            snapshot(thinkingText = "先分析", answerText = "第一句", thoughtText = "说明A"),
        )
        val readyView = conv.subagentListView("agent-1")
        assertNotSame("回答/中间说明空白转非空必须更新 subagentListView", thinkingView, readyView)

        // 全新 ArrayList 与新构造对象下，仅纯文本追加保持同一引用
        conv.applySubagent(
            snapshot(thinkingText = "先分析问题", answerText = "第一句", thoughtText = "说明A"),
        )
        assertSame(
            "折叠思考纯正文追加不应刷新 subagentListView",
            readyView,
            conv.subagentListView("agent-1"),
        )
        assertEquals(
            "先分析问题",
            conv.liveSubagentThinkingText("agent-1", "w1", "t1", fallback = ""),
        )

        conv.applySubagent(
            snapshot(thinkingText = "先分析问题", answerText = "第一句，第二句", thoughtText = "说明A"),
        )
        assertSame(
            "非空流式 AnswerItem 纯正文追加不应刷新 subagentListView",
            readyView,
            conv.subagentListView("agent-1"),
        )
        val staleAnswer = AnswerItem("a1", "旧", streaming = true)
        assertEquals("第一句，第二句", conv.liveSubagentItemText("agent-1", 2, staleAnswer))
        assertEquals(
            "下标偏移时应按 id 兜底命中最新正文",
            "第一句，第二句",
            conv.liveSubagentItemText("agent-1", 0, staleAnswer),
        )
        assertEquals(
            "未命中任何条目时应兜底返回传入条目的 displayText",
            "兜底正文",
            conv.liveSubagentItemText(
                "agent-1",
                0,
                AnswerItem("missing", "原始", streaming = true, renderedText = "兜底正文"),
            ),
        )

        conv.applySubagent(
            snapshot(
                thinkingText = "先分析问题",
                answerText = "第一句，第二句",
                thoughtText = "说明A，补充说明B",
            ),
        )
        assertSame(
            "非空流式 ThoughtItem 纯正文追加不应刷新 subagentListView",
            readyView,
            conv.subagentListView("agent-1"),
        )
        assertEquals(
            "说明A，补充说明B",
            conv.liveSubagentItemText("agent-1", 3, ThoughtItem("th1", "说明A", streaming = true)),
        )

        // 元信息变化必须更新 listView
        conv.applySubagent(
            snapshot(
                thinkingText = "先分析问题",
                answerText = "第一句，第二句",
                thoughtText = "说明A，补充说明B",
                toolUses = 2,
            ),
        )
        val afterMeta = conv.subagentListView("agent-1")
        assertNotSame("toolUses 等元信息变化必须更新 subagentListView", readyView, afterMeta)

        // 结束流式必须更新 listView
        conv.applySubagent(
            snapshot(
                thinkingText = "先分析问题",
                answerText = "第一句，第二句",
                thoughtText = "说明A，补充说明B",
                answerStreaming = false,
                toolUses = 2,
            ),
        )
        val afterFinishStream = conv.subagentListView("agent-1")
        assertNotSame("AnswerItem 结束流式必须更新 subagentListView", afterMeta, afterFinishStream)

        // answerImages 变化必须更新 listView
        conv.applySubagent(
            snapshot(
                thinkingText = "先分析问题",
                answerText = "第一句，第二句",
                thoughtText = "说明A，补充说明B",
                answerStreaming = false,
                toolUses = 2,
                answerImages = AnswerImages("第一句，第二句", emptyList()),
            ),
        )
        val afterImages = conv.subagentListView("agent-1")
        assertNotSame("answerImages 变化必须更新 subagentListView", afterFinishStream, afterImages)

        // 新增条目（结构变化）必须更新 listView
        conv.applySubagent(
            snapshot(
                thinkingText = "先分析问题",
                answerText = "第一句，第二句",
                thoughtText = "说明A，补充说明B",
                answerStreaming = false,
                toolUses = 2,
                answerImages = AnswerImages("第一句，第二句", emptyList()),
                extraItems = listOf(NoticeItem("n1", "完成", error = false)),
            ),
        )
        assertNotSame("新增条目必须更新 subagentListView", afterImages, conv.subagentListView("agent-1"))
    }
}
