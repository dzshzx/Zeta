package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.wire.ChatItemWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.WorkStepWire
import com.dzshzx.zeta.i18n.UiLanguage
import java.io.File
import kotlinx.serialization.SerializationException
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatItemJsonTest {
    private val dir = File("../helper/testdata/transcript")

    private fun chatItemOf(o: JsonObject, conv: String = ""): ChatItem =
        HubWireJson.decode(ChatItemWire.serializer(), o, "chat_item").toChatItem(conv)

    private fun cases(): List<File> =
        dir.listFiles { f -> f.name.endsWith(".items.json") }
            .orEmpty()
            .sortedBy { it.name }
            .also { assertTrue("${dir.absolutePath} 下没有 *.items.json", it.isNotEmpty()) }

    @Test
    fun recordedItemsRoundTrip() {
        for (case in cases()) {
            val recorded = Json.parseToJsonElement(case.readText()).jsonArray
            val again = JsonArray(recorded.map { chatItemJson(chatItemOf(it.jsonObject)) })
            assertEquals(case.name, dropZero(recorded), dropZero(again))
        }
    }

    @Test
    fun readsTheGoFormWithZeroValuesLeftOut() {
        for (case in cases()) {
            val recorded = Json.parseToJsonElement(case.readText()).jsonArray
            val goForm = recorded.map { dropZero(it) as JsonObject }
            val read = goForm.map(::chatItemOf)
            assertEquals(case.name, goForm, read.map { dropZero(chatItemJson(it)) })
        }
    }

    @Test
    fun strictContractDecodesAllRecordedTranscriptGoldenFixtures() {
        val listSerializer = ListSerializer(ChatItemWire.serializer())
        for (case in cases()) {
            val rawText = case.readText()
            val strictWire =
                HubWireJson.strictContractJson.decodeFromString(listSerializer, rawText)
            val fromStrict = strictWire.map { it.toChatItem(conv = "c-strict") }
            val fromObjects =
                Json.parseToJsonElement(rawText).jsonArray.map {
                    chatItemOf(it.jsonObject, conv = "c-strict")
                }
            assertEquals("${case.name} strict vs object", fromStrict, fromObjects)
        }

        // 严格模式必须拦截 WorkStepWire 中的废弃或未声明字段（如旧字段 patch）
        assertThrows(SerializationException::class.java) {
            HubWireJson.strictContractJson.decodeFromString(
                WorkStepWire.serializer(),
                """{"kind":"tool","id":"t","name":"Edit","status":"success","patch":{"hunks":[]}}""",
            )
        }
    }

    @Test
    fun inlineImagesWithoutDataNeedTheCore() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"user","id":"u","images":[{"kind":"inline","key":"a:1:0"},""" +
                        """{"kind":"inline","key":"a:1:1","data":"AAAA"}]}""",
                )
                .jsonObject
        val held = (chatItemOf(o, conv = "c3") as UserItem).images
        assertEquals(CoreImage("c3", "a:1:0"), held[0])
        assertEquals("a:1:0", held[0].key)
        assertEquals("AAAA", (held[1] as InlineImage).base64)
        assertTrue((chatItemOf(o) as UserItem).images.all { it is InlineImage })

        val step =
            Json.parseToJsonElement(
                    """{"kind":"work","id":"w","steps":[{"kind":"tool","id":"t","name":"Read",""" +
                        """"images":[{"kind":"inline","key":"t:0"}]}]}""",
                )
                .jsonObject
        val tool = (chatItemOf(step, conv = "c3") as WorkItem).steps.single() as ToolStep
        assertEquals(listOf(CoreImage("c3", "t:0")), tool.images)
    }

    @Test
    fun toolStepKeepsSubagentMark() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"work","id":"w","steps":[""" +
                        """{"kind":"tool","id":"t1","name":"Skill","status":"running","subagent":true},""" +
                        """{"kind":"tool","id":"t2","name":"Skill","status":"success"},""" +
                        """{"kind":"tool","id":"t3","name":"Agent","status":"success","subagent":false}]}""",
                )
                .jsonObject
        val item = chatItemOf(o)
        assertEquals(
            listOf(true, false, false),
            (item as WorkItem).steps.map { (it as ToolStep).subagent },
        )
        assertEquals(item, chatItemOf(chatItemJson(item)))
    }

    @Test
    fun imagesKeepTheirOriginal() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"user","id":"u","files":["/w/a.jpg","/w/b.png","/w/c.gif"],"images":[""" +
                        """{"kind":"inline","key":"a:1:0","original":"/w/a.jpg"},""" +
                        """{"kind":"inline","key":"a:1:1","data":"AAAA","original":"/w/b.png"},""" +
                        """{"kind":"session","file":"/s.jsonl","ref":"3.1","original":"/w/c.gif"},""" +
                        """{"kind":"inline","key":"a:1:2","data":"BBBB"}]}""",
                )
                .jsonObject
        val item = chatItemOf(o, conv = "c3") as UserItem
        assertEquals(
            listOf("/w/a.jpg", "/w/b.png", "/w/c.gif", null),
            item.images.map { it.original },
        )
        assertEquals(
            listOf("/w/a.jpg", "/w/b.png", "/w/c.gif", null),
            (chatItemOf(chatItemJson(item), conv = "c3") as UserItem).images.map { it.original },
        )
    }

    @Test
    fun noticesKeepTheirCodeAndArgs() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"notice","id":"n-1","text":"已停止","code":"noticeStopped","args":{"n":2}}""",
                )
                .jsonObject
        val notice = chatItemOf(o) as NoticeItem
        assertEquals("noticeStopped", notice.code)
        assertEquals(o["args"], notice.args)
        assertEquals("已停止", notice.said())
        assertEquals(o, dropZero(chatItemJson(notice)))
        val unknown =
            Json.parseToJsonElement(
                    """{"kind":"later","id":"x","text":"t","code":"noticeStopped"}""",
                )
                .jsonObject
        assertEquals("", (chatItemOf(unknown) as NoticeItem).code)
    }

    @Test
    fun toolStepsKeepTheirResultCodeAndArgs() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"work","id":"w","steps":[{"kind":"tool","id":"t","name":"Bash","status":"failed",""" +
                        """"result":"（没有输出）\n退出码 2","result_code":"stepShellNoOutputExit","result_args":{"code":2}},""" +
                        """{"kind":"tool","id":"t2","name":"Read","status":"success","result":"内容"}]}""",
                )
                .jsonObject
        val work = chatItemOf(o) as WorkItem
        val (shell, read) = work.steps.map { it as ToolStep }
        assertEquals("stepShellNoOutputExit", shell.resultCode)
        assertEquals(o["steps"]!!.jsonArray[0].jsonObject["result_args"], shell.resultArgs)
        assertEquals(dropZero(o), dropZero(chatItemJson(work)))
        UiLanguage.current = UiLanguage.ENGLISH
        try {
            assertEquals("(No output)\nExit code 2", shell.resultSaid())
            assertEquals("内容", read.resultSaid())
        } finally {
            UiLanguage.current = UiLanguage.SOURCE
        }
    }

    @Test
    fun peerMessagesKeepTheSender() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"user","id":"u","text":"测试完了，结果在 /tmp/r.txt","peer":"peer-a"}""",
                )
                .jsonObject
        val item = chatItemOf(o) as UserItem
        assertEquals("peer-a", item.peer)
        assertEquals("测试完了，结果在 /tmp/r.txt", item.text)
        val written = chatItemJson(item)
        assertEquals(JsonPrimitive("peer-a"), written["peer"])
        assertEquals(item, chatItemOf(written))
        assertEquals(o, dropZero(written))

        val own =
            chatItemOf(
                Json.parseToJsonElement("""{"kind":"user","id":"v","text":"你好","peer":""}""")
                    .jsonObject,
            )
                as UserItem
        assertEquals(null, own.peer)
        assertEquals(JsonNull, chatItemJson(own)["peer"])
        assertEquals(null, (chatItemOf(dropZero(chatItemJson(own)) as JsonObject) as UserItem).peer)
    }

    @Test
    fun toolStepsKeepTimestampsAndComputeElapsed() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"work","id":"w","steps":[""" +
                        """{"kind":"tool","id":"t1","name":"Bash","status":"running","started_at":10000},""" +
                        """{"kind":"tool","id":"t2","name":"Bash","status":"success","started_at":20000,"ended_at":25300},""" +
                        """{"kind":"tool","id":"t3","name":"Read","status":"success"}]}""",
                )
                .jsonObject
        val work = chatItemOf(o) as WorkItem
        val (running, done, legacy) = work.steps.map { it as ToolStep }
        assertEquals(10_000L, running.startedAt)
        assertEquals(0L, running.endedAt)
        assertEquals(5_200L, running.elapsedMs(15_200L))
        assertEquals(0L, running.elapsedMs(8_000L))
        assertEquals(5_300L, done.elapsedMs(99_000L))
        assertEquals(null, legacy.elapsedMs(99_000L))
        assertEquals(dropZero(o), dropZero(chatItemJson(work)))
    }

    @Test
    fun thinkingStepElapsedMsOnlyWhileRunning() {
        val running =
            ThinkingStep(
                id = "th1",
                text = "分析",
                running = true,
                seconds = null,
                startedAt = 10_000L,
            )
        assertEquals(3_500L, running.elapsedMs(13_500L))
        assertEquals(0L, running.elapsedMs(9_000L))

        val finished = running.copy(running = false)
        assertEquals(null, finished.elapsedMs(15_000L))
        assertEquals(null, running.copy(startedAt = 0L).elapsedMs(15_000L))
    }

    @Test
    fun thinkingStepKeepsLiveFlagAndDefaultsToFalse() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"work","id":"w-live","steps":[""" +
                        """{"kind":"thinking","id":"t1","text":"live thought","running":false,"seconds":2,"live":true},""" +
                        """{"kind":"thinking","id":"t2","text":"history thought","running":false,"seconds":2}]}""",
                )
                .jsonObject
        val work = chatItemOf(o) as WorkItem
        val (liveStep, historyStep) = work.steps.map { it as ThinkingStep }
        assertTrue(liveStep.live)
        assertEquals(false, historyStep.live)
        assertEquals(2, liveStep.seconds)
        assertEquals(2, historyStep.seconds)
        assertEquals(dropZero(o), dropZero(chatItemJson(work)))
    }

    @Test
    fun unknownKindsKeepTheirPlace() {
        val items =
            Json.parseToJsonElement(
                    """[{"kind":"user","id":"a","text":"你好"},{"kind":"later","id":"b","text":"新种类"},""" +
                        """{"kind":"work","id":"c","steps":[{"kind":"later","id":"x"},{"kind":"thinking","id":"t","text":"想"}]}]""",
                )
                .jsonArray
                .map { chatItemOf(it.jsonObject) }
        assertEquals(listOf("a", "b", "c"), items.map { it.id })
        assertEquals(NoticeItem("b", "新种类", false), items[1])
        assertEquals(listOf(ThinkingStep("t", "想", false, null)), (items[2] as WorkItem).steps)
    }

    @Test
    fun toolStepsReadOnlyTheDiff() {
        val lines =
            """"hunks":[{"lines":[{"kind":"removed","text":"x","old":3},{"kind":"added","text":"y","new":3}]}]"""
        fun read(step: String) =
            (chatItemOf(
                    Json.parseToJsonElement("""{"kind":"work","id":"w","steps":[$step]}""")
                        .jsonObject,
                )
                    as WorkItem)
                .steps
                .single() as ToolStep
        val both =
            read(
                """{"kind":"tool","id":"t","name":"Edit","status":"success","patch":{$lines},""" +
                    """"diff":{"path":"/w/a.kt","numbered":true,$lines}}""",
            )
        assertEquals("/w/a.kt", both.diff?.path)
        assertTrue(both.diff?.numbered == true)
        assertEquals(
            null,
            read("""{"kind":"tool","id":"t","name":"Edit","status":"success","patch":{$lines}}""")
                .diff,
        )
    }

    @Test
    fun answerImagesAndFileVersionRoundTrip() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"answer","id":"a1","text":"看图\n\n![a](/w/a.png)\n![b](https://x/b.png)",""" +
                        """"answer_images":{"text":"看图","groups":[[{"kind":"file","path":"/w/a.png","version":"1k-2a"},""" +
                        """{"kind":"remote","url":"https://x/b.png"}],[{"kind":"inline","key":"d:1:4","data":"AAAA"}]]}}""",
                )
                .jsonObject
        val item = chatItemOf(o) as AnswerItem
        assertEquals("看图", item.displayText)
        val groups = item.answerImages!!.groups
        assertEquals(2, groups.size)
        val file = groups[0][0] as FileImage
        assertEquals("/w/a.png", file.path)
        assertEquals("1k-2a", file.version)
        assertEquals("f:/w/a.png@1k-2a", file.key)
        assertEquals("f:/w/a.png", FileImage("/w/a.png").key)
        // 与核心的 FormatFileVersion 同格式（mdimages_test.go 用同一组数）。
        assertEquals(
            "cwyvpelgpse8-ya",
            FileImage("/w/a.png", 1_700_000_000_000_000_000L, 1234L).version,
        )
        assertEquals(RemoteImage("https://x/b.png"), groups[0][1])
        val inline = groups[1][0] as InlineImage
        assertEquals("d:1:4", inline.key)
        assertEquals("AAAA", inline.base64)
        assertEquals(dropZero(o), dropZero(chatItemJson(item)))
    }

    @Test
    fun conversationLinksRoundTrip() {
        val ansObj =
            Json.parseToJsonElement(
                    """{"kind":"answer","id":"a2","text":"看 [A](conversation://11112222) 与 [B](conversation://deadbeef)\n\n![g](/a.png)",""" +
                        """"answer_images":{"text":"看 [A](conversation://11112222) 与 [B](conversation://deadbeef)"},""" +
                        """"rendered_text":"看 [A](conversation://11112222) 与 B (deadbeef)",""" +
                        """"conversation_links":[{"id":"11112222","label":"A","exists":true},{"id":"deadbeef","label":"B"}]}""",
                )
                .jsonObject
        val ans = chatItemOf(ansObj) as AnswerItem
        assertEquals("看 [A](conversation://11112222) 与 B (deadbeef)", ans.displayText)
        assertEquals(2, ans.conversationLinks.size)
        assertTrue(ans.conversationLinks[0].exists)
        assertEquals(false, ans.conversationLinks[1].exists)
        assertEquals(dropZero(ansObj), dropZero(chatItemJson(ans)))

        val thoughtObj =
            Json.parseToJsonElement(
                    """{"kind":"thought","id":"t1","text":"参考 <conversation://deadbeef>",""" +
                        """"rendered_text":"参考 deadbeef",""" +
                        """"conversation_links":[{"id":"deadbeef"}]}""",
                )
                .jsonObject
        val thought = chatItemOf(thoughtObj) as ThoughtItem
        assertEquals("参考 deadbeef", thought.displayText)
        assertEquals(dropZero(thoughtObj), dropZero(chatItemJson(thought)))
    }

    @Test
    fun toolLookHasDetailRoundTrip() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"work","id":"w-d","steps":[""" +
                        """{"kind":"tool","id":"t1","name":"Bash","status":"success","has_detail":true},""" +
                        """{"kind":"tool","id":"t2","name":"Read","status":"success"}]}""",
                )
                .jsonObject
        val work = chatItemOf(o) as WorkItem
        assertTrue((work.steps[0] as ToolStep).look.hasDetail)
        assertEquals(false, (work.steps[1] as ToolStep).look.hasDetail)
        assertEquals(dropZero(o), dropZero(chatItemJson(work)))
    }

    @Test
    fun deferredDiffRoundTripsAndPreservesPrecomputedCounts() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"work","id":"w-defer","steps":[{""" +
                        """"kind":"tool","id":"e-big","name":"Edit","status":"success","has_detail":true,""" +
                        """"diff":{"path":"/w/big.kt","numbered":true,"added":17,"removed":9,"line_count":26,"deferred":true,"hunks":null}}]}""",
                )
                .jsonObject
        val work = chatItemOf(o) as WorkItem
        val step = work.steps.single() as ToolStep
        val diff = step.diff!!
        assertTrue(diff.deferred)
        assertTrue(diff.hunks.isEmpty())
        assertEquals(17, diff.added)
        assertEquals(9, diff.removed)
        assertEquals(26, diff.lineCount)
        assertEquals(dropZero(o), dropZero(chatItemJson(work)))
    }

    @Test
    fun fileActivityPreviewRoundTripsAllFiveKinds() {
        val o =
            Json.parseToJsonElement(
                    """{"kind":"work","id":"w-fav","steps":[""" +
                        """{"kind":"tool","id":"r1","name":"Read","status":"success","file_activity":{"kind":"read","start_line":10,"end_line":25,"total_lines":100},"file_activity_preview":{"kind":"read","read_lines":[{"num":10,"text":"val a = 1"},{"num":25,"text":"val z = 2"}],"head_count":1,"omitted":14}},""" +
                        """{"kind":"tool","id":"g1","name":"Grep","status":"success","file_activity":{"kind":"grep","match_count":1,"file_count":1},"file_activity_preview":{"kind":"grep","grep_entries":[{"path":"src/A.kt","line":12,"col":5,"text":"fun main()"}]}},""" +
                        """{"kind":"tool","id":"gl1","name":"Glob","status":"success","file_activity":{"kind":"glob","file_count":2},"file_activity_preview":{"kind":"glob","glob_paths":["src/A.kt","src/B.kt"]}},""" +
                        """{"kind":"tool","id":"ls1","name":"list_dir","status":"success","file_activity":{"kind":"list_directory","entry_count":2},"file_activity_preview":{"kind":"list_directory","dir_entries":[{"name":"src","is_dir":true},{"name":"README.md","meta":"-rw-r--r-- 128 Dec 19 10:00","raw":"-rw-r--r-- 1 u g 128 Dec 19 10:00 README.md"}]}},""" +
                        """{"kind":"tool","id":"st1","name":"stat","status":"success","file_activity":{"kind":"stat"},"file_activity_preview":{"kind":"stat","stat_fields":[{"key":"size","value":"4096"},{"value":"regular file"}]}},""" +
                        """{"kind":"tool","id":"g-empty","name":"Grep","status":"success","file_activity":{"kind":"grep"},"file_activity_preview":{"kind":"grep","empty":true}}""" +
                        """]}""",
                )
                .jsonObject
        val work = chatItemOf(o) as WorkItem
        val steps = work.steps.map { it as ToolStep }
        val readPreview = steps[0].fileActivityPreview!!
        assertEquals(FileActivityKind.Read, readPreview.kind)
        assertEquals(1, readPreview.headCount)
        assertEquals(14, readPreview.omitted)
        assertEquals(
            listOf(FileActivityReadLine(10, "val a = 1"), FileActivityReadLine(25, "val z = 2")),
            readPreview.readLines,
        )
        assertEquals(
            listOf(FileActivityGrepEntry("src/A.kt", 12, 5, "fun main()")),
            steps[1].fileActivityPreview!!.grepEntries,
        )
        assertEquals(listOf("src/A.kt", "src/B.kt"), steps[2].fileActivityPreview!!.globPaths)
        assertEquals(
            listOf(
                FileActivityDirEntry(name = "src", isDir = true),
                FileActivityDirEntry(
                    name = "README.md",
                    isDir = false,
                    meta = "-rw-r--r-- 128 Dec 19 10:00",
                    raw = "-rw-r--r-- 1 u g 128 Dec 19 10:00 README.md",
                ),
            ),
            steps[3].fileActivityPreview!!.dirEntries,
        )
        assertEquals(
            listOf(
                FileActivityStatField("size", "4096"),
                FileActivityStatField("", "regular file"),
            ),
            steps[4].fileActivityPreview!!.statFields,
        )
        assertTrue(steps[5].fileActivityPreview!!.empty)
        assertEquals(dropZero(o), dropZero(chatItemJson(work)))
    }

    @Test
    fun largeMixedListDecodeBaseline() {
        val base =
            cases().flatMap { case ->
                Json.parseToJsonElement(case.readText()).jsonArray.map { it.jsonObject }
            } +
                listOf(
                    Json.parseToJsonElement(
                            """{"kind":"answer","id":"bench-a","text":"看图\n![a](/w/a.png)",""" +
                                """"answer_images":{"text":"看图","groups":[[{"kind":"file","path":"/w/a.png","version":"1k-2a"}]]},""" +
                                """"rendered_text":"看图 [A](conversation://11112222)",""" +
                                """"conversation_links":[{"id":"11112222","label":"A","exists":true}]}""",
                        )
                        .jsonObject,
                    Json.parseToJsonElement(
                            """{"kind":"notice","id":"bench-n","text":"已自动压缩上下文","code":"noticeAutoCompacted",""" +
                                """"compaction":{"trigger":"auto","pre_tokens":148200,"post_tokens":21400,"post_tokens_excludes_system":true,"covered_turns":14,"has_summary":true}}""",
                        )
                        .jsonObject,
                    Json.parseToJsonElement(
                            """{"kind":"work","id":"bench-w","steps":[""" +
                                """{"kind":"tool","id":"bench-t","name":"Edit","status":"success","has_detail":true,"detail_ver":"v1",""" +
                                """"locations":[{"path":"/w/big.kt","line":42}],""" +
                                """"terminals":[{"terminal_id":"term-1","command":"go test","cwd":"/w","output":"ok","exit_code":0}],""" +
                                """"diff":{"path":"/w/big.kt","numbered":true,"added":17,"removed":9,"line_count":26,"deferred":true,"hunks":null},""" +
                                """"file_activity":{"kind":"read","start_line":10,"end_line":25,"total_lines":100},""" +
                                """"file_activity_preview":{"kind":"read","read_lines":[{"num":10,"text":"val a = 1"}],"head_count":1,"omitted":14}}]}""",
                        )
                        .jsonObject,
                )
        val total = 1_000
        val objects = List(total) { idx -> base[idx % base.size] }
        val arrayText = JsonArray(objects).toString()

        // 预热 JIT，减少冷编译噪声
        repeat(5) {
            val warmed = objects.map { chatItemOf(it, conv = "c1") }
            assertEquals(total, warmed.size)
            val warmedStr =
                HubWireJson.decodeString(
                        ListSerializer(ChatItemWire.serializer()),
                        arrayText,
                        "chat_items",
                    )
                    .map { it.toChatItem(conv = "c1") }
            assertEquals(total, warmedStr.size)
        }

        val rounds = 15
        val objTimesMs = DoubleArray(rounds)
        val e2eTimesMs = DoubleArray(rounds)
        repeat(rounds) { r ->
            val t0 = System.nanoTime()
            val decoded = objects.map { chatItemOf(it, conv = "c1") }
            objTimesMs[r] = (System.nanoTime() - t0) / 1_000_000.0
            assertEquals(total, decoded.size)

            val t1 = System.nanoTime()
            val decodedE2e =
                HubWireJson.decodeString(
                        ListSerializer(ChatItemWire.serializer()),
                        arrayText,
                        "chat_items",
                    )
                    .map { it.toChatItem(conv = "c1") }
            e2eTimesMs[r] = (System.nanoTime() - t1) / 1_000_000.0
            assertEquals(total, decodedE2e.size)
        }
        objTimesMs.sort()
        e2eTimesMs.sort()
        val medianObjMs = objTimesMs[rounds / 2]
        val medianE2eMs = e2eTimesMs[rounds / 2]
        println(
            "CHAT_ITEM_DECODE_BENCH count=$total medianObjMs=${"%.3f".format(medianObjMs)} medianE2eMs=${"%.3f".format(medianE2eMs)}",
        )
        assertTrue("1000 条混合聊天条目解码耗时异常：${medianE2eMs}ms", medianE2eMs < 2_000.0)
    }

    private fun dropZero(element: JsonElement): JsonElement =
        when (element) {
            is JsonObject ->
                JsonObject(
                    element
                        .filterValues { !isZero(it) }
                        .mapValues { (k, v) -> if (k == "input") v else dropZero(v) },
                )
            is JsonArray -> JsonArray(element.map(::dropZero))
            else -> element
        }

    private fun isZero(v: JsonElement): Boolean =
        v is JsonNull ||
            v is JsonArray && v.isEmpty() ||
            v is JsonPrimitive &&
                (v.isString && v.content.isEmpty() || !v.isString && v.booleanOrNull == false)
}
