package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.wire.AnswerImagesWire
import com.dzshzx.zeta.core.hub.wire.ChatImageWire
import com.dzshzx.zeta.core.hub.wire.ChatItemWire
import com.dzshzx.zeta.core.hub.wire.CompactionWire
import com.dzshzx.zeta.core.hub.wire.ConversationLinkWire
import com.dzshzx.zeta.core.hub.wire.DiffLineWire
import com.dzshzx.zeta.core.hub.wire.FileActivityViewWire
import com.dzshzx.zeta.core.hub.wire.FileActivityWire
import com.dzshzx.zeta.core.hub.wire.FileDiffWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ToolLocationWire
import com.dzshzx.zeta.core.hub.wire.ToolLocationsEnvelopeWire
import com.dzshzx.zeta.core.hub.wire.ToolLookWire
import com.dzshzx.zeta.core.hub.wire.ToolTerminalBlockWire
import com.dzshzx.zeta.core.hub.wire.WorkStepWire
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.JsonObject

/**
 * 解码 Go 核心推来的 `conv.items` 聊天条目（`helper/transcript/items.go`），缺失字段按零值处理。
 * 认不出的种类读成一条提示（[NoticeItem]），不丢掉：`conv.items` 的增量按下标替换，少一项后面就全对不上了。
 */
fun chatItemOf(o: JsonObject, conv: String = ""): ChatItem =
    HubWireJson.decode(ChatItemWire.serializer(), o, "chat_item").toChatItem(conv)

/** 直接从 JSON 数组文本一次解码为聊天条目列表，避免构造中间 `JsonObject` 树。 */
internal fun chatItemsFromJson(jsonText: String, conv: String = ""): List<ChatItem> =
    HubWireJson.decodeString(CHAT_ITEM_LIST_SERIALIZER, jsonText, "chat_items").map {
        it.toChatItem(conv)
    }

private val CHAT_ITEM_LIST_SERIALIZER = ListSerializer(ChatItemWire.serializer())

internal fun ChatItemWire.toChatItem(conv: String = ""): ChatItem =
    when (kind) {
        "user" ->
            UserItem(
                id = id,
                text = text,
                images = images.toImageRefs(conv),
                files = files.orEmpty(),
                uuid = uuid?.ifEmpty { null },
                turnId = turnId?.ifEmpty { null },
                forkable = forkable,
                roundLast = roundLast?.ifEmpty { null },
                peer = peer?.ifEmpty { null },
                peerSession = peerSession?.ifEmpty { null },
                peerHarness = peerHarness?.ifEmpty { null },
            )
        "answer" ->
            AnswerItem(
                id = id,
                text = text,
                streaming = streaming,
                answerImages = answerImages?.toAnswerImages(conv),
                renderedText = renderedText?.ifEmpty { null },
                conversationLinks = conversationLinks.toConversationLinks(),
            )
        "thought" ->
            ThoughtItem(
                id = id,
                text = text,
                streaming = streaming,
                renderedText = renderedText?.ifEmpty { null },
                conversationLinks = conversationLinks.toConversationLinks(),
            )
        "work" ->
            WorkItem(
                id = id,
                steps = steps.orEmpty().mapNotNull { it.toWorkStep(conv) },
            )
        "notice" ->
            NoticeItem(
                id = id,
                text = text,
                error = error,
                code = code,
                args = args,
                compaction = compaction?.toCompaction(),
            )
        else -> NoticeItem(id = id, text = text, error = error)
    }

/** 一步；认不出的种类是 null（工作组里少一步不影响别的）。 */
internal fun workStepOf(o: JsonObject, conv: String): WorkStep? =
    HubWireJson.decode(WorkStepWire.serializer(), o, "work_step").toWorkStep(conv)

internal fun WorkStepWire.toWorkStep(conv: String = ""): WorkStep? =
    when (kind) {
        "thinking" ->
            ThinkingStep(
                id = id,
                text = text,
                running = running,
                seconds = seconds,
                startedAt = startedAt,
                preview = preview,
                thoughtTokens = thoughtTokens,
                live = live,
            )
        "tool" ->
            ToolStep(
                id = id,
                name = name,
                input = input,
                status = toolStatusOf(status),
                result = result,
                images = images.toImageRefs(conv),
                diff = diff?.toFileDiff(),
                diffs = diffs.orEmpty().map(FileDiffWire::toFileDiff),
                locations = locations.toToolLocations(),
                terminals = terminals.orEmpty().mapNotNull(ToolTerminalBlockWire::toDomainOrNull),
                clipped = clipped,
                resultCode = resultCode,
                resultArgs = resultArgs,
                subagent = subagent,
                startedAt = startedAt,
                endedAt = endedAt,
                look = toToolLook(),
                fileActivityPreview = fileActivityPreview?.toFileActivityViewOrNull(),
            )
        else -> null
    }

internal fun toolLocationsOf(o: JsonObject): List<ToolLocation> =
    HubWireJson.decode(ToolLocationsEnvelopeWire.serializer(), o, "tool_locations")
        .locations
        .toToolLocations()

internal fun List<ToolLocationWire>?.toToolLocations(): List<ToolLocation> =
    orEmpty().mapNotNull { loc ->
        val path = loc.path.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        ToolLocation(path = path, line = loc.line)
    }

internal fun ToolLookWire.toToolLook(): ToolLook =
    ToolLook(
        icon = icon,
        title = title,
        titleCode = titleCode,
        titleArgs = titleArgs,
        phoneTool = phoneTool,
        phoneArgs = phoneArgs,
        path = path,
        act = act,
        hint = hint,
        outcome = outcome,
        hasDetail = hasDetail,
        resultInDetail = resultInDetail,
        detailVer = detailVer,
        liveOutput = liveOutput,
        exitCode = exitCode?.takeIf { it != 0 },
        fileActivity = fileActivity?.toFileActivityOrNull(),
        guiNeedsUser = guiNeedsUser,
        guiStandbyId = guiStandbyId,
        guiStandbyName = guiStandbyName,
    )

private fun WorkStepWire.toToolLook(): ToolLook =
    ToolLook(
        icon = icon,
        title = title,
        titleCode = titleCode,
        titleArgs = titleArgs,
        phoneTool = phoneTool,
        phoneArgs = phoneArgs,
        path = path,
        act = act,
        hint = hint,
        outcome = outcome,
        hasDetail = hasDetail,
        resultInDetail = resultInDetail,
        detailVer = detailVer,
        liveOutput = liveOutput,
        exitCode = exitCode?.takeIf { it != 0 },
        fileActivity = fileActivity?.toFileActivityOrNull(),
        guiNeedsUser = guiNeedsUser,
        guiStandbyId = guiStandbyId,
        guiStandbyName = guiStandbyName,
    )

internal fun CompactionWire.toCompaction(): Compaction =
    Compaction(
        trigger = trigger,
        preTokens = preTokens,
        postTokens = postTokens,
        postTokensExcludesSystem = postTokensExcludesSystem,
        coveredTurns = coveredTurns,
        hasSummary = hasSummary,
    )

internal fun FileActivityWire.toFileActivityOrNull(): FileActivity? {
    val resolvedKind = FileActivityKind.fromWire(kind) ?: return null
    return FileActivity(
        kind = resolvedKind,
        startLine = startLine,
        endLine = endLine,
        totalLines = totalLines,
        matchCount = matchCount,
        fileCount = fileCount,
        entryCount = entryCount,
        truncated = truncated,
    )
}

internal fun FileActivityViewWire.toFileActivityViewOrNull(): FileActivityView? {
    val resolvedKind = FileActivityKind.fromWire(kind) ?: return null
    if (empty) return FileActivityView(kind = resolvedKind, empty = true)
    return when (resolvedKind) {
        FileActivityKind.Read ->
            FileActivityView(
                kind = resolvedKind,
                readLines = readLines.orEmpty().map { FileActivityReadLine(it.num, it.text) },
                headCount = headCount,
                omitted = omitted,
            )
        FileActivityKind.Grep ->
            FileActivityView(
                kind = resolvedKind,
                grepEntries =
                    grepEntries.orEmpty().map {
                        FileActivityGrepEntry(it.path, it.line, it.col, it.text)
                    },
                headCount = headCount,
                omitted = omitted,
            )
        FileActivityKind.Glob ->
            FileActivityView(
                kind = resolvedKind,
                globPaths = globPaths.orEmpty(),
                headCount = headCount,
                omitted = omitted,
            )
        FileActivityKind.ListDirectory ->
            FileActivityView(
                kind = resolvedKind,
                dirEntries =
                    dirEntries.orEmpty().map {
                        FileActivityDirEntry(it.name, it.isDir, it.meta, it.raw)
                    },
                headCount = headCount,
                omitted = omitted,
            )
        FileActivityKind.Stat ->
            FileActivityView(
                kind = resolvedKind,
                statFields = statFields.orEmpty().map { FileActivityStatField(it.key, it.value) },
                headCount = headCount,
                omitted = omitted,
            )
    }
}

private fun ToolTerminalBlockWire.toDomainOrNull(): ToolTerminalBlock? {
    if (terminalId.isEmpty() && command.isEmpty() && output.isEmpty() && outputDelta.isEmpty()) {
        return null
    }
    return ToolTerminalBlock(
        terminalId = terminalId,
        command = command,
        cwd = cwd,
        output = output,
        outputDelta = outputDelta,
        truncated = truncated,
        exitCode = exitCode,
        signal = signal,
        running = running,
    )
}

private fun toolStatusOf(status: String): ToolStatus =
    when (status) {
        "success",
        "completed" -> ToolStatus.Success
        "failed",
        "cancelled" -> ToolStatus.Failed
        "in_progress" -> ToolStatus.InProgress
        else -> ToolStatus.Running
    }

private fun List<ChatImageWire>?.toImageRefs(conv: String): List<ImageRef> =
    orEmpty().mapNotNull { it.toImageRefOrNull(conv) }

private fun ChatImageWire.toImageRefOrNull(conv: String): ImageRef? {
    val orig = original.ifEmpty { null }
    val rf = readFrom.ifEmpty { null }
    return when (kind) {
        "inline" ->
            if (data.isEmpty() && conv.isNotEmpty()) CoreImage(conv, key, orig, rf)
            else InlineImage(key, data, orig, rf)
        "session" -> SessionImage(file, ref, orig, readFrom = rf)
        "file" -> FileImage(path, version, original = orig)
        "remote" -> RemoteImage(url)
        else -> null
    }
}

private fun AnswerImagesWire.toAnswerImages(conv: String): AnswerImages =
    AnswerImages(
        text = text,
        groups =
            groups.orEmpty().mapNotNull { group ->
                group.mapNotNull { it.toImageRefOrNull(conv) }.takeIf { it.isNotEmpty() }
            },
    )

private fun List<ConversationLinkWire>?.toConversationLinks(): List<ConversationLink> =
    orEmpty().mapNotNull { link ->
        val id = link.id.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        ConversationLink(id = id, label = link.label, exists = link.exists)
    }

internal fun fileDiffOf(o: JsonObject): FileDiff =
    HubWireJson.decode(FileDiffWire.serializer(), o, "file_diff").toFileDiff()

internal fun FileDiffWire.toFileDiff(): FileDiff {
    val mappedHunks = hunks.orEmpty().map { hunk -> DiffHunk(hunk.lines.orEmpty().map(::diffLine)) }
    val useCounts =
        deferred ||
            (mappedHunks.isEmpty() &&
                ((added ?: 0) > 0 || (removed ?: 0) > 0 || (lineCount ?: 0) > 0))
    return FileDiff(
        created = created,
        path = path,
        overwrite = overwrite,
        numbered = numbered,
        truncated = truncated,
        replaceAll = replaceAll,
        hunks = mappedHunks,
        deferred = deferred,
        addedCount = if (useCounts) added else null,
        removedCount = if (useCounts) removed else null,
        totalLineCount = if (useCounts) lineCount else null,
    )
}

/** 对比里的一行；Go 核心把不适用的行号（0）省掉，读成 null。 */
private fun diffLine(wire: DiffLineWire): DiffLine {
    val kind =
        when (wire.kind) {
            "added" -> DiffKind.Added
            "removed" -> DiffKind.Removed
            else -> DiffKind.Context
        }
    return DiffLine(kind, wire.text, wire.old, wire.new)
}
