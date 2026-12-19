package com.dzshzx.zeta.core

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal fun chatItemJson(item: ChatItem): JsonObject =
    when (item) {
        is UserItem ->
            buildJsonObject {
                put("kind", "user")
                put("id", item.id)
                put("text", item.text)
                put("images", JsonArray(item.images.map(::imageRefJson)))
                put("files", JsonArray(item.files.map(::JsonPrimitive)))
                put("uuid", item.uuid)
                put("turn_id", item.turnId)
                put("rewindable", item.rewindable)
                put("forkable", item.forkable)
                put("round_last", item.roundLast)
                put("peer", item.peer)
                put("peer_session", item.peerSession)
                put("peer_harness", item.peerHarness)
            }
        is AnswerItem ->
            buildJsonObject {
                put("kind", "answer")
                put("id", item.id)
                put("text", item.text)
                put("streaming", item.streaming)
                item.answerImages?.let { ai ->
                    put(
                        "answer_images",
                        buildJsonObject {
                            put("text", ai.text)
                            put(
                                "groups",
                                JsonArray(ai.groups.map { g -> JsonArray(g.map(::imageRefJson)) }),
                            )
                        },
                    )
                }
                put("rendered_text", item.renderedText)
                if (item.conversationLinks.isNotEmpty()) {
                    put(
                        "conversation_links",
                        JsonArray(
                            item.conversationLinks.map { l ->
                                buildJsonObject {
                                    put("id", l.id)
                                    put("label", l.label)
                                    put("exists", l.exists)
                                }
                            },
                        ),
                    )
                }
            }
        is ThoughtItem ->
            buildJsonObject {
                put("kind", "thought")
                put("id", item.id)
                put("text", item.text)
                put("streaming", item.streaming)
                put("rendered_text", item.renderedText)
                if (item.conversationLinks.isNotEmpty()) {
                    put(
                        "conversation_links",
                        JsonArray(
                            item.conversationLinks.map { l ->
                                buildJsonObject {
                                    put("id", l.id)
                                    put("label", l.label)
                                    put("exists", l.exists)
                                }
                            },
                        ),
                    )
                }
            }
        is NoticeItem ->
            buildJsonObject {
                put("kind", "notice")
                put("id", item.id)
                put("text", item.text)
                put("error", item.error)
                put("code", item.code)
                put("args", item.args ?: JsonNull)
                item.compaction?.let { c ->
                    put(
                        "compaction",
                        buildJsonObject {
                            if (c.trigger.isNotEmpty()) put("trigger", c.trigger)
                            c.preTokens?.let { put("pre_tokens", it) }
                            c.postTokens?.let { put("post_tokens", it) }
                            if (c.postTokensExcludesSystem) put("post_tokens_excludes_system", true)
                            if (c.coveredTurns > 0) put("covered_turns", c.coveredTurns)
                            if (c.hasSummary) put("has_summary", true)
                        },
                    )
                }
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
                if (step.startedAt > 0L) put("started_at", step.startedAt)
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
    step.fileActivityPreview?.let { put("file_activity_preview", fileActivityViewJson(it)) }
}

private fun fileActivityViewJson(view: FileActivityView): JsonObject = buildJsonObject {
    put("kind", view.kind.wire)
    if (view.empty) put("empty", true)
    if (view.readLines.isNotEmpty()) {
        put(
            "read_lines",
            JsonArray(
                view.readLines.map { line ->
                    buildJsonObject {
                        if (line.num > 0) put("num", line.num)
                        put("text", line.text)
                    }
                },
            ),
        )
    }
    if (view.grepEntries.isNotEmpty()) {
        put(
            "grep_entries",
            JsonArray(
                view.grepEntries.map { entry ->
                    buildJsonObject {
                        put("path", entry.path)
                        if (entry.line > 0) put("line", entry.line)
                        if (entry.col > 0) put("col", entry.col)
                        if (entry.text.isNotEmpty()) put("text", entry.text)
                    }
                },
            ),
        )
    }
    if (view.globPaths.isNotEmpty()) {
        put("glob_paths", JsonArray(view.globPaths.map(::JsonPrimitive)))
    }
    if (view.dirEntries.isNotEmpty()) {
        put(
            "dir_entries",
            JsonArray(
                view.dirEntries.map { entry ->
                    buildJsonObject {
                        put("name", entry.name)
                        if (entry.isDir) put("is_dir", true)
                        if (entry.meta.isNotEmpty()) put("meta", entry.meta)
                        if (entry.raw.isNotEmpty()) put("raw", entry.raw)
                    }
                },
            ),
        )
    }
    if (view.statFields.isNotEmpty()) {
        put(
            "stat_fields",
            JsonArray(
                view.statFields.map { field ->
                    buildJsonObject {
                        if (field.key.isNotEmpty()) put("key", field.key)
                        put("value", field.value)
                    }
                },
            ),
        )
    }
    if (view.headCount > 0) put("head_count", view.headCount)
    if (view.omitted > 0) put("omitted", view.omitted)
}

private fun JsonObjectBuilder.putLook(look: ToolLook) {
    if (look.icon.isNotEmpty()) put("icon", look.icon)
    if (look.title.isNotEmpty()) put("title", look.title)
    if (look.titleCode.isNotEmpty()) put("title_code", look.titleCode)
    look.titleArgs?.let { put("title_args", it) }
    if (look.phoneTool.isNotEmpty()) put("phone_tool", look.phoneTool)
    if (look.act.isNotEmpty()) put("act", look.act)
    if (look.hint.isNotEmpty()) put("hint", look.hint)
    if (look.outcome.isNotEmpty()) put("outcome", look.outcome)
    look.phoneArgs?.let { put("phone_args", it) }
    if (look.path.isNotEmpty()) put("path", look.path)
    if (look.hasDetail) put("has_detail", true)
    if (look.resultInDetail) put("result_in_detail", true)
    if (look.detailVer.isNotEmpty()) put("detail_ver", look.detailVer)
    look.exitCode?.takeIf { it != 0 }?.let { put("exit_code", it) }
    look.fileActivity?.let { fa ->
        put(
            "file_activity",
            buildJsonObject {
                put("kind", fa.kind.wire)
                if (fa.startLine > 0) put("start_line", fa.startLine)
                if (fa.endLine > 0) put("end_line", fa.endLine)
                if (fa.totalLines > 0) put("total_lines", fa.totalLines)
                if (fa.matchCount > 0) put("match_count", fa.matchCount)
                if (fa.fileCount > 0) put("file_count", fa.fileCount)
                if (fa.entryCount > 0) put("entry_count", fa.entryCount)
                if (fa.truncated) put("truncated", true)
            },
        )
    }
}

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
                if (image.version.isNotEmpty()) put("version", image.version)
            }
        is LocalImage -> error("手机上的文件不会出现在会话条目里")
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
    if (diff.deferred) {
        put("added", diff.added)
        put("removed", diff.removed)
        put("line_count", diff.lineCount)
        put("deferred", true)
    }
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
