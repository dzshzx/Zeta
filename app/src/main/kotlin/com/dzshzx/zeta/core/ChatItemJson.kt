package com.dzshzx.zeta.core

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/*
 * 聊天条目的 JSON：Go 核心推来的 conv.items 里每项的写法（helper/transcript/items.go）。[chatItemJson] 写出全部字段（没有的写成 null、
 * false、空数组），Go 一侧省掉零值；[chatItemOf] 两种都认，没写出的字段当零值。归约器的对照用例（helper/testdata/transcript 的
 * <名字>.items.json）也是 [chatItemJson] 写的。
 */

/** 条目写成 JSON，字段名和 Go 核心的一样。 */
fun chatItemJson(item: ChatItem): JsonObject =
    when (item) {
        is UserItem ->
            buildJsonObject {
                put("kind", "user")
                put("id", item.id)
                put("text", item.text)
                put("images", JsonArray(item.images.map(::imageRefJson)))
                put("files", JsonArray(item.files.map(::JsonPrimitive)))
                put("uuid", item.uuid)
                put("rewindable", item.rewindable)
                put("forkable", item.forkable)
                put("round_last", item.roundLast)
                put("peer", item.peer)
            }
        is AnswerItem ->
            buildJsonObject {
                put("kind", "answer")
                put("id", item.id)
                put("text", item.text)
                put("streaming", item.streaming)
            }
        is ThoughtItem ->
            buildJsonObject {
                put("kind", "thought")
                put("id", item.id)
                put("text", item.text)
                put("streaming", item.streaming)
            }
        is NoticeItem ->
            buildJsonObject {
                put("kind", "notice")
                put("id", item.id)
                put("text", item.text)
                put("error", item.error)
                put("code", item.code)
                put("args", item.args ?: JsonNull)
            }
        is WorkItem ->
            buildJsonObject {
                put("kind", "work")
                put("id", item.id)
                put("steps", JsonArray(item.steps.map(::workStepJson)))
            }
    }

private fun workStepJson(step: WorkStep): JsonObject =
    when (step) {
        is ThinkingStep ->
            buildJsonObject {
                put("kind", "thinking")
                put("id", step.id)
                put("text", step.text)
                put("running", step.running)
                put("seconds", step.seconds)
            }
        is ToolStep -> toolStepJson(step)
    }

private fun toolStepJson(step: ToolStep): JsonObject = buildJsonObject {
    put("kind", "tool")
    put("id", step.id)
    put("name", step.name)
    put("input", step.input ?: JsonNull)
    put("status", step.status.name.lowercase())
    put("result", step.result)
    put("images", JsonArray(step.images.map(::imageRefJson)))
    put("diff", step.diff?.let(::fileDiffJson) ?: JsonNull)
    if (step.clipped) put("clipped", true)
    if (step.subagent) put("subagent", true)
    if (step.startedAt > 0L) put("started_at", step.startedAt)
    if (step.endedAt > 0L) put("ended_at", step.endedAt)
    if (step.resultCode.isNotEmpty()) put("result_code", step.resultCode)
    step.resultArgs?.let { put("result_args", it) }
    putLook(step.look)
}

/** 图片：Go 核心只出 inline（带数据）和 session（会话记录里的位置）两种；file、remote 是界面里 Markdown 引用的，写出来只为读得回。 */
private fun imageRefJson(image: ImageRef): JsonObject {
    val extra =
        listOfNotNull(
            image.original?.let { "original" to JsonPrimitive(it) },
            image.readFrom?.let { "read_from" to JsonPrimitive(it) },
        )
    return JsonObject(imageRefBody(image) + extra)
}

private fun imageRefBody(image: ImageRef): JsonObject =
    when (image) {
        is InlineImage ->
            buildJsonObject {
                put("kind", "inline")
                put("key", image.key)
                put("data", image.base64)
            }
        is CoreImage ->
            buildJsonObject {
                put("kind", "inline")
                put("key", image.image)
                put("data", "")
            }
        is SessionImage ->
            buildJsonObject {
                put("kind", "session")
                put("file", image.file)
                put("ref", image.ref)
            }
        is FileImage ->
            buildJsonObject {
                put("kind", "file")
                put("path", image.path)
            }
        is RemoteImage ->
            buildJsonObject {
                put("kind", "remote")
                put("url", image.url)
            }
    }

private fun fileDiffJson(diff: FileDiff): JsonObject = buildJsonObject {
    put("path", diff.path)
    put("created", diff.created)
    put("overwrite", diff.overwrite)
    put("numbered", diff.numbered)
    put("truncated", diff.truncated)
    put("replace_all", diff.replaceAll)
    put("hunks", JsonArray(diff.hunks.map { JsonObject(mapOf("lines" to diffLinesJson(it))) }))
}

private fun diffLinesJson(hunk: DiffHunk): JsonArray =
    JsonArray(
        hunk.lines.map { line ->
            buildJsonObject {
                put("kind", line.kind.name.lowercase())
                put("text", line.text)
                put("old", line.oldLine)
                put("new", line.newLine)
            }
        },
    )

/**
 * [chatItemJson] 的逆操作，也读 Go 核心省掉零值的写法。认不出的种类读成一条提示（[NoticeItem]），不丢掉：conv.items
 * 的增量按下标替换，少一项后面就全对不上了。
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
                rewindable = o.bool("rewindable") == true,
                forkable = o.bool("forkable") == true,
                roundLast = o.str("round_last")?.ifEmpty { null },
                peer = o.str("peer")?.ifEmpty { null },
            )
        "answer" -> AnswerItem(id, o.str("text").orEmpty(), o.bool("streaming") == true)
        "thought" -> ThoughtItem(id, o.str("text").orEmpty(), o.bool("streaming") == true)
        "work" ->
            WorkItem(
                id,
                o.arr("steps").orEmpty().mapNotNull {
                    (it as? JsonObject)?.let { s -> workStepOf(s, conv) }
                },
            )
        "notice" ->
            NoticeItem(
                id,
                o.str("text").orEmpty(),
                o.bool("error") == true,
                code = o.str("code").orEmpty(),
                args = o["args"] as? JsonObject,
            )
        else -> NoticeItem(id, o.str("text").orEmpty(), o.bool("error") == true)
    }
}

/** 一步；认不出的种类是 null（工作组里少一步不影响别的）。 */
private fun workStepOf(o: JsonObject, conv: String): WorkStep? {
    val id = o.str("id").orEmpty()
    return when (o.str("kind")) {
        "thinking" ->
            ThinkingStep(id, o.str("text").orEmpty(), o.bool("running") == true, o.int("seconds"))
        "tool" ->
            ToolStep(
                id = id,
                name = o.str("name").orEmpty(),
                input = o.obj("input"),
                status = toolStatusOf(o.str("status")),
                result = o.str("result"),
                images = imagesOf(o, conv),
                diff = o.obj("diff")?.let(::fileDiffOf),
                clipped = o.bool("clipped") == true,
                resultCode = o.str("result_code").orEmpty(),
                resultArgs = o["result_args"] as? JsonObject,
                subagent = o.bool("subagent") == true,
                startedAt = o.long("started_at") ?: 0L,
                endedAt = o.long("ended_at") ?: 0L,
                look = ToolLook.of(o),
            )
        else -> null
    }
}

private fun toolStatusOf(status: String?): ToolStatus =
    when (status) {
        "success" -> ToolStatus.Success
        "failed" -> ToolStatus.Failed
        else -> ToolStatus.Running
    }

private fun imagesOf(o: JsonObject, conv: String): List<ImageRef> =
    o.arr("images").orEmpty().mapNotNull { (it as? JsonObject)?.let { im -> imageRefOf(im, conv) } }

/** [conv] 是条目所在的对话在核心里的标识：只带了键没带数据的实时图（[CoreImage]）要靠它去取。 */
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
        "file" -> FileImage(o.str("path").orEmpty())
        "remote" -> RemoteImage(o.str("url").orEmpty())
        else -> null
    }
}

private fun fileDiffOf(o: JsonObject): FileDiff =
    FileDiff(
        created = o.bool("created") == true,
        path = o.str("path").orEmpty(),
        overwrite = o.bool("overwrite") == true,
        numbered = o.bool("numbered") == true,
        truncated = o.bool("truncated") == true,
        replaceAll = o.bool("replace_all") == true,
        hunks =
            o.arr("hunks").orEmpty().mapNotNull { hunk ->
                (hunk as? JsonObject)?.let {
                    DiffHunk(it.arr("lines").orEmpty().mapNotNull(::diffLineOf))
                }
            },
    )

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
