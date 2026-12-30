package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.conv.AgentTreeAlert
import com.dzshzx.zeta.core.conv.AgentTreeEntrySummary
import com.dzshzx.zeta.core.conv.AgentTreeFailure
import com.dzshzx.zeta.core.conv.AgentTreeFilterChoice
import com.dzshzx.zeta.core.conv.AgentTreeMessage
import com.dzshzx.zeta.core.conv.AgentTreeMessageContent
import com.dzshzx.zeta.core.conv.AgentTreeNode
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.core.conv.BoostPipeline
import com.dzshzx.zeta.core.conv.BoostRound
import com.dzshzx.zeta.core.conv.ChatAgentTree
import com.dzshzx.zeta.core.conv.ChatAgentTreeRoot
import com.dzshzx.zeta.core.conv.agentTreeWorktreeOf
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.wire.AgentTreeEntrySummaryWire
import com.dzshzx.zeta.core.hub.wire.ChatAgentTreeRootWire
import com.dzshzx.zeta.core.hub.wire.ChatAgentTreeWire
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.JsonObject

internal object HubAgentTreeDecoder {
    fun decodeChatAgentTree(wire: ChatAgentTreeWire): ChatAgentTree =
        ChatAgentTree(
            mode = wire.mode,
            boostKind = wire.boostKind,
            title = wire.title,
            hasNonSwarm = wire.hasNonSwarm,
            totalNodes = wire.totalNodes,
            activeCount = wire.activeCount,
            alertCount = wire.alertCount,
            activeLabel = wire.activeLabel,
            activeAction = wire.activeAction,
            roots = wire.roots.orEmpty().map(::decodeChatAgentTreeRoot),
            entry = wire.entry?.let(::decodeEntrySummary),
            fallback = wire.fallback?.let(::decodeAgentTreePage),
        )

    private fun decodeEntrySummary(wire: AgentTreeEntrySummaryWire): AgentTreeEntrySummary =
        AgentTreeEntrySummary(
            title = wire.title,
            primaryRootTitle = wire.primaryRootTitle,
            running = wire.running,
            activeDetail = wire.activeDetail,
            idleDetail = wire.idleDetail,
            cardSubtitle = wire.cardSubtitle,
            entrySummary = wire.entrySummary,
            entryEndText = wire.entryEndText,
            entryEndTone = wire.entryEndTone,
        )

    private fun decodeChatAgentTreeRoot(wire: ChatAgentTreeRootWire): ChatAgentTreeRoot =
        ChatAgentTreeRoot(
            id = wire.id,
            typeName = wire.typeName,
            role = wire.role,
            label = wire.label,
            activity = wire.activity,
            activeCount = wire.activeCount,
            startedAt = wire.startedAt,
            endedAt = wire.endedAt,
            statusText = wire.statusText,
            groupStatusText = wire.groupStatusText,
            tone = wire.tone,
            pureSwarm = wire.pureSwarm,
            ongoing = wire.ongoing,
            waiting = wire.waiting,
            stageKind = wire.stageKind,
            hasWritableWorktree = wire.hasWritableWorktree,
            dirtyWorktrees = wire.dirtyWorktrees,
        )

    fun decodeAgentTreePage(obj: JsonObject): AgentTreePage =
        AgentTreePage(
            watched = obj.flag("watched"),
            loaded = obj.flag("loaded"),
            rev = obj.int("rev") ?: 0,
            sessionId = obj.str("sessionId").orEmpty(),
            mode = obj.str("mode").orEmpty(),
            boostKind = obj.str("boostKind").orEmpty(),
            title = obj.str("title").orEmpty(),
            subtitle = obj.str("subtitle").orEmpty(),
            totalNodes = obj.int("totalNodes") ?: 0,
            activeCount = obj.int("activeCount") ?: 0,
            totalMessages = obj.int("totalMessages") ?: 0,
            readError = obj.str("readError").orEmpty(),
            readNotice = obj.str("readNotice").orEmpty(),
            stale = obj.flag("stale"),
            setback = obj.flag("setback"),
            nodeFilter = obj.str("nodeFilter").orEmpty(),
            filterChoices = obj.objectArray("filterChoices").map(::decodeFilterChoice),
            nodes = obj.objectArray("nodes").map(::decodeNode),
            pipelines = obj.objectArray("pipelines").map(::decodePipeline),
            messages = obj.objectArray("messages").map(::decodeMessage),
            alerts = obj.objectArray("alerts").map(::decodeAlert),
        )

    fun decodeAgentTreeMessageContent(obj: JsonObject): AgentTreeMessageContent =
        AgentTreeMessageContent(
            id = obj.str("id").orEmpty(),
            nodeId = obj.str("nodeId").orEmpty(),
            fromId = obj.str("fromId").orEmpty(),
            fromLabel = obj.str("fromLabel").orEmpty(),
            toId = obj.str("toId").orEmpty(),
            toLabel = obj.str("toLabel").orEmpty(),
            title = obj.str("title").orEmpty(),
            content = obj.str("content").orEmpty(),
            truncated = obj.flag("truncated"),
            timestamp = obj.long("timestamp") ?: 0L,
            time = obj.str("time").orEmpty(),
        )

    private fun decodeFilterChoice(obj: JsonObject): AgentTreeFilterChoice =
        AgentTreeFilterChoice(
            id = obj.str("id").orEmpty(),
            label = obj.str("label").orEmpty(),
        )

    private fun decodePipeline(obj: JsonObject): BoostPipeline =
        BoostPipeline(
            kind = obj.str("kind").orEmpty(),
            title = obj.str("title").orEmpty(),
            tokens = obj.long("tokens") ?: 0L,
            tokensText = obj.str("tokensText").orEmpty(),
            coordinator = obj.obj("coordinator")?.let(::decodeNode) ?: AgentTreeNode(id = ""),
            rounds = obj.objectArray("rounds").map(::decodeRound),
        )

    private fun decodeRound(obj: JsonObject): BoostRound =
        BoostRound(
            index = obj.int("index") ?: 0,
            label = obj.str("label").orEmpty(),
            tokens = obj.long("tokens") ?: 0L,
            tokensText = obj.str("tokensText").orEmpty(),
            stages = obj.objectArray("stages").map(::decodeNode),
        )

    private fun decodeNode(obj: JsonObject): AgentTreeNode =
        AgentTreeNode(
            id = obj.str("id").orEmpty(),
            sessionId = obj.str("sessionId").orEmpty(),
            parentId = obj.str("parentId").orEmpty(),
            depth = obj.int("depth") ?: 0,
            typeName = obj.str("typeName").orEmpty(),
            role = obj.str("role").orEmpty(),
            label = obj.str("label").orEmpty(),
            harness = obj.str("harness").orEmpty(),
            delegated = obj.flag("delegated"),
            round = obj.int("round") ?: 0,
            accessMode = obj.str("access_mode").orEmpty(),
            worktree = obj.obj("worktree")?.let(::agentTreeWorktreeOf),
            worktreeLabel = obj.str("worktreeLabel").orEmpty(),
            model = obj.str("model").orEmpty(),
            modelName = obj.str("modelName").orEmpty(),
            displayStatusText = obj.str("displayStatusText").orEmpty(),
            groupStatusText = obj.str("groupStatusText").orEmpty(),
            branchActive = obj.flag("branchActive"),
            ongoing = obj.flag("ongoing"),
            waiting = obj.flag("waiting"),
            swarmMember = obj.flag("swarmMember"),
            stageKind = obj.str("stageKind").orEmpty(),
            stageLabel = obj.str("stageLabel").orEmpty(),
            stageTag = obj.str("stageTag").orEmpty(),
            primaryTitle = obj.str("primaryTitle").orEmpty(),
            secondaryTitle = obj.str("secondaryTitle").orEmpty(),
            displayTitle = obj.str("displayTitle").orEmpty(),
            detailText = obj.str("detailText").orEmpty(),
            metaLine = obj.str("metaLine").orEmpty(),
            tone = obj.str("tone").orEmpty(),
            steps = obj.int("steps") ?: 0,
            toolUses = obj.int("toolUses") ?: 0,
            tokens = obj.long("tokens") ?: 0L,
            tokensText = obj.str("tokensText").orEmpty(),
            activity = obj.str("activity").orEmpty(),
            activityKind = obj.str("activityKind").orEmpty(),
            summary = obj.str("summary").orEmpty(),
            failure = obj.obj("failure")?.let(::decodeFailure),
            spawnStepIndex = obj.int("spawnStepIndex") ?: 0,
            startedAt = obj.long("startedAt") ?: 0L,
            updatedAt = obj.long("updatedAt") ?: 0L,
            transcriptMtime = obj.long("transcriptMtime") ?: 0L,
            durationMs = obj.long("durationMs") ?: 0L,
        )

    private fun decodeFailure(obj: JsonObject): AgentTreeFailure =
        AgentTreeFailure(kind = obj.str("kind").orEmpty(), text = obj.str("text").orEmpty())

    private fun decodeMessage(obj: JsonObject): AgentTreeMessage =
        AgentTreeMessage(
            id = obj.str("id").orEmpty(),
            nodeId = obj.str("nodeId").orEmpty(),
            fromId = obj.str("fromId").orEmpty(),
            fromLabel = obj.str("fromLabel").orEmpty(),
            toId = obj.str("toId").orEmpty(),
            toLabel = obj.str("toLabel").orEmpty(),
            kind = obj.str("kind").orEmpty(),
            kindText = obj.str("kindText").orEmpty(),
            kindTone = obj.str("kindTone").orEmpty(),
            title = obj.str("title").orEmpty(),
            preview = obj.str("preview").orEmpty(),
            truncated = obj.flag("truncated"),
            read = obj.flag("read"),
            timestamp = obj.long("timestamp") ?: 0L,
            time = obj.str("time").orEmpty(),
            shortTime = obj.str("shortTime").orEmpty(),
        )

    private fun decodeAlert(obj: JsonObject): AgentTreeAlert =
        AgentTreeAlert(
            id = obj.str("id").orEmpty(),
            kind = obj.str("kind").orEmpty(),
            nodeId = obj.str("nodeId").orEmpty(),
            label = obj.str("label").orEmpty(),
            detail = obj.str("detail").orEmpty(),
            since = obj.long("since") ?: 0L,
            text = obj.str("text").orEmpty(),
            severity = obj.str("severity").orEmpty(),
        )

    private fun JsonObject.objectArray(key: String): List<JsonObject> =
        arr(key).orEmpty().filterIsInstance<JsonObject>()
}
