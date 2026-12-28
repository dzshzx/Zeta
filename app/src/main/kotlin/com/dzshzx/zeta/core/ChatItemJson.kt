package com.dzshzx.zeta.core

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * 解码 Go 核心推来的 `conv.items` 聊天条目（`helper/transcript/items.go`），缺失字段按零值处理。
 * 认不出的种类读成一条提示（[NoticeItem]），不丢掉：`conv.items` 的增量按下标替换，少一项后面就全对不上了。
 */
fun chatItemOf(o: JsonObject, conv: String = ""): ChatItem {
    val id = o.str("id").orEmpty()
    return when (o.str("kind")) {
        "user" ->
            UserItem(
                id = id,
                text = o.str("text").orEmpty(),
                images = imagesOf(o, conv),
                files = o.arr("files").orEmpty().mapNotNull { (it as? JsonPrimitive)?.content },
                uuid = o.str("uuid")?.ifEmpty { null },
                turnId = o.str("turn_id")?.ifEmpty { null },
                forkable = o.bool("forkable") == true,
                roundLast = o.str("round_last")?.ifEmpty { null },
                peer = o.str("peer")?.ifEmpty { null },
                peerSession = o.str("peer_session")?.ifEmpty { null },
                peerHarness = o.str("peer_harness")?.ifEmpty { null },
            )
        "answer" ->
            AnswerItem(
                id = id,
                text = o.str("text").orEmpty(),
                streaming = o.bool("streaming") == true,
                answerImages = o.obj("answer_images")?.let { answerImagesOf(it, conv) },
                renderedText = o.str("rendered_text")?.ifEmpty { null },
                conversationLinks = conversationLinksOf(o.arr("conversation_links")),
            )
        "thought" ->
            ThoughtItem(
                id = id,
                text = o.str("text").orEmpty(),
                streaming = o.bool("streaming") == true,
                renderedText = o.str("rendered_text")?.ifEmpty { null },
                conversationLinks = conversationLinksOf(o.arr("conversation_links")),
            )
        "work" ->
            WorkItem(
                id,
                o.arr("steps").orEmpty().mapNotNull {
                    (it as? JsonObject)?.let { s -> workStepOf(s, conv) }
                },
            )
        "notice" ->
            NoticeItem(
                id = id,
                text = o.str("text").orEmpty(),
                error = o.bool("error") == true,
                code = o.str("code").orEmpty(),
                args = o["args"] as? JsonObject,
                compaction = o.obj("compaction")?.let(Compaction::of),
            )
        else -> NoticeItem(id, o.str("text").orEmpty(), o.bool("error") == true)
    }
}

/** 一步；认不出的种类是 null（工作组里少一步不影响别的）。 */
internal fun workStepOf(o: JsonObject, conv: String): WorkStep? {
    val id = o.str("id").orEmpty()
    return when (o.str("kind")) {
        "thinking" ->
            ThinkingStep(
                id = id,
                text = o.str("text").orEmpty(),
                running = o.bool("running") == true,
                seconds = o.int("seconds"),
                startedAt = o.long("started_at") ?: 0L,
                preview = o.str("preview").orEmpty(),
                thoughtTokens = o.long("thought_tokens") ?: 0L,
                live = o.bool("live") == true,
            )
        "tool" ->
            ToolStep(
                id = id,
                name = o.str("name").orEmpty(),
                input = o.obj("input"),
                status = toolStatusOf(o.str("status")),
                result = o.str("result"),
                images = imagesOf(o, conv),
                diff = o.obj("diff")?.let(::fileDiffOf),
                diffs = o.objects("diffs").map(::fileDiffOf),
                locations = toolLocationsOf(o),
                terminals =
                    o.objects("terminals").mapNotNull { term ->
                        val tid = term.str("terminal_id").orEmpty()
                        val cmd = term.str("command").orEmpty()
                        val out = term.str("output").orEmpty()
                        val delta = term.str("output_delta").orEmpty()
                        if (tid.isEmpty() && cmd.isEmpty() && out.isEmpty() && delta.isEmpty()) {
                            return@mapNotNull null
                        }
                        ToolTerminalBlock(
                            terminalId = tid,
                            command = cmd,
                            cwd = term.str("cwd").orEmpty(),
                            output = out,
                            outputDelta = delta,
                            truncated = term.bool("truncated") == true,
                            exitCode = term.int("exit_code"),
                            signal = term.str("signal").orEmpty(),
                            running = term.bool("running") == true,
                        )
                    },
                clipped = o.bool("clipped") == true,
                resultCode = o.str("result_code").orEmpty(),
                resultArgs = o["result_args"] as? JsonObject,
                subagent = o.bool("subagent") == true,
                startedAt = o.long("started_at") ?: 0L,
                endedAt = o.long("ended_at") ?: 0L,
                look = ToolLook.of(o),
                fileActivityPreview = o.obj("file_activity_preview")?.let(FileActivityView::of),
            )
        else -> null
    }
}

internal fun toolLocationsOf(o: JsonObject): List<ToolLocation> =
    o.objects("locations").mapNotNull { loc ->
        val path = loc.str("path")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        ToolLocation(path = path, line = loc.int("line"))
    }

private fun toolStatusOf(status: String?): ToolStatus =
    when (status) {
        "success",
        "completed" -> ToolStatus.Success
        "failed",
        "cancelled" -> ToolStatus.Failed
        "in_progress" -> ToolStatus.InProgress
        else -> ToolStatus.Running
    }

private fun imagesOf(o: JsonObject, conv: String): List<ImageRef> =
    o.arr("images").orEmpty().mapNotNull { (it as? JsonObject)?.let { im -> imageRefOf(im, conv) } }

private fun imageRefOf(o: JsonObject, conv: String): ImageRef? {
    val original = o.str("original")?.ifEmpty { null }
    val readFrom = o.str("read_from")?.ifEmpty { null }
    return when (o.str("kind")) {
        "inline" -> {
            val data = o.str("data").orEmpty()
            if (data.isEmpty() && conv.isNotEmpty())
                CoreImage(conv, o.str("key").orEmpty(), original, readFrom)
            else InlineImage(o.str("key").orEmpty(), data, original, readFrom)
        }
        "session" ->
            SessionImage(
                o.str("file").orEmpty(),
                o.str("ref").orEmpty(),
                original,
                readFrom = readFrom,
            )
        "file" ->
            FileImage(o.str("path").orEmpty(), o.str("version").orEmpty(), original = original)
        "remote" -> RemoteImage(o.str("url").orEmpty())
        else -> null
    }
}

private fun answerImagesOf(o: JsonObject, conv: String): AnswerImages {
    val groups =
        o.arr("groups").orEmpty().mapNotNull { g ->
            (g as? JsonArray)
                ?.mapNotNull { (it as? JsonObject)?.let { im -> imageRefOf(im, conv) } }
                ?.takeIf { it.isNotEmpty() }
        }
    return AnswerImages(text = o.str("text").orEmpty(), groups = groups)
}

private fun conversationLinksOf(arr: JsonArray?): List<ConversationLink> =
    arr.orEmpty().mapNotNull { el ->
        val o = el as? JsonObject ?: return@mapNotNull null
        val id = o.str("id")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        ConversationLink(
            id = id,
            label = o.str("label").orEmpty(),
            exists = o.bool("exists") == true,
        )
    }

internal fun fileDiffOf(o: JsonObject): FileDiff {
    val deferred = o.bool("deferred") == true
    val hunks =
        o.arr("hunks").orEmpty().mapNotNull { hunk ->
            (hunk as? JsonObject)?.let {
                DiffHunk(it.arr("lines").orEmpty().mapNotNull(::diffLineOf))
            }
        }
    val added = o.int("added")
    val removed = o.int("removed")
    val lineCount = o.int("line_count")
    val useCounts =
        deferred ||
            (hunks.isEmpty() && ((added ?: 0) > 0 || (removed ?: 0) > 0 || (lineCount ?: 0) > 0))
    return FileDiff(
        created = o.bool("created") == true,
        path = o.str("path").orEmpty(),
        overwrite = o.bool("overwrite") == true,
        numbered = o.bool("numbered") == true,
        truncated = o.bool("truncated") == true,
        replaceAll = o.bool("replace_all") == true,
        hunks = hunks,
        deferred = deferred,
        addedCount = if (useCounts) added else null,
        removedCount = if (useCounts) removed else null,
        totalLineCount = if (useCounts) lineCount else null,
    )
}

/** 对比里的一行；Go 核心把不适用的行号（0）省掉，读成 null。 */
private fun diffLineOf(element: JsonElement): DiffLine? {
    val o = element as? JsonObject ?: return null
    val kind =
        when (o.str("kind")) {
            "added" -> DiffKind.Added
            "removed" -> DiffKind.Removed
            else -> DiffKind.Context
        }
    return DiffLine(kind, o.str("text").orEmpty(), o.int("old"), o.int("new"))
}
