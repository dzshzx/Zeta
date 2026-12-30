package com.dzshzx.zeta.core.hub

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
import com.dzshzx.zeta.core.conv.toAgentTreeWorktree
import com.dzshzx.zeta.core.hub.wire.AgentTreeAlertWire
import com.dzshzx.zeta.core.hub.wire.AgentTreeEntrySummaryWire
import com.dzshzx.zeta.core.hub.wire.AgentTreeFailureWire
import com.dzshzx.zeta.core.hub.wire.AgentTreeFilterChoiceWire
import com.dzshzx.zeta.core.hub.wire.AgentTreeMessageContentWire
import com.dzshzx.zeta.core.hub.wire.AgentTreeMessageWire
import com.dzshzx.zeta.core.hub.wire.AgentTreeNodeWire
import com.dzshzx.zeta.core.hub.wire.AgentTreePageWire
import com.dzshzx.zeta.core.hub.wire.BoostPipelineWire
import com.dzshzx.zeta.core.hub.wire.BoostRoundWire
import com.dzshzx.zeta.core.hub.wire.ChatAgentTreeRootWire
import com.dzshzx.zeta.core.hub.wire.ChatAgentTreeWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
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
        decodeAgentTreePage(
            HubWireJson.decode(AgentTreePageWire.serializer(), obj, "agent_tree_page"),
        )

    fun decodeAgentTreePage(wire: AgentTreePageWire): AgentTreePage =
        AgentTreePage(
            watched = wire.watched,
            loaded = wire.loaded,
            rev = wire.rev,
            sessionId = wire.sessionId,
            mode = wire.mode,
            boostKind = wire.boostKind,
            title = wire.title,
            subtitle = wire.subtitle,
            totalNodes = wire.totalNodes,
            activeCount = wire.activeCount,
            totalMessages = wire.totalMessages,
            readError = wire.readError,
            readNotice = wire.readNotice,
            stale = wire.stale,
            setback = wire.setback,
            nodeFilter = wire.nodeFilter,
            filterChoices = wire.filterChoices.orEmpty().map(::decodeFilterChoice),
            nodes = wire.nodes.orEmpty().map(::decodeNode),
            pipelines = wire.pipelines.orEmpty().map(::decodePipeline),
            messages = wire.messages.orEmpty().map(::decodeMessage),
            alerts = wire.alerts.orEmpty().map(::decodeAlert),
        )

    fun decodeAgentTreeMessageContent(obj: JsonObject): AgentTreeMessageContent =
        decodeAgentTreeMessageContent(
            HubWireJson.decode(
                AgentTreeMessageContentWire.serializer(),
                obj,
                "agent_tree_message",
            ),
        )

    fun decodeAgentTreeMessageContent(wire: AgentTreeMessageContentWire): AgentTreeMessageContent =
        AgentTreeMessageContent(
            id = wire.id,
            nodeId = wire.nodeId,
            fromId = wire.fromId,
            fromLabel = wire.fromLabel,
            toId = wire.toId,
            toLabel = wire.toLabel,
            title = wire.title,
            content = wire.content,
            truncated = wire.truncated,
            timestamp = wire.timestamp,
            time = wire.time,
        )

    private fun decodeFilterChoice(wire: AgentTreeFilterChoiceWire): AgentTreeFilterChoice =
        AgentTreeFilterChoice(id = wire.id, label = wire.label)

    private fun decodePipeline(wire: BoostPipelineWire): BoostPipeline =
        BoostPipeline(
            kind = wire.kind,
            title = wire.title,
            tokens = wire.tokens,
            tokensText = wire.tokensText,
            coordinator = wire.coordinator?.let(::decodeNode) ?: AgentTreeNode(id = ""),
            rounds = wire.rounds.orEmpty().map(::decodeRound),
        )

    private fun decodeRound(wire: BoostRoundWire): BoostRound =
        BoostRound(
            index = wire.index,
            label = wire.label,
            tokens = wire.tokens,
            tokensText = wire.tokensText,
            stages = wire.stages.orEmpty().map(::decodeNode),
        )

    private fun decodeNode(wire: AgentTreeNodeWire): AgentTreeNode =
        AgentTreeNode(
            id = wire.id,
            sessionId = wire.sessionId,
            parentId = wire.parentId,
            depth = wire.depth,
            typeName = wire.typeName,
            role = wire.role,
            label = wire.label,
            harness = wire.harness,
            delegated = wire.delegated,
            round = wire.round,
            accessMode = wire.accessMode,
            worktree = wire.worktree?.toAgentTreeWorktree(),
            worktreeLabel = wire.worktreeLabel,
            model = wire.model,
            modelName = wire.modelName,
            displayStatusText = wire.displayStatusText,
            groupStatusText = wire.groupStatusText,
            branchActive = wire.branchActive,
            ongoing = wire.ongoing,
            waiting = wire.waiting,
            swarmMember = wire.swarmMember,
            stageKind = wire.stageKind,
            stageLabel = wire.stageLabel,
            stageTag = wire.stageTag,
            primaryTitle = wire.primaryTitle,
            secondaryTitle = wire.secondaryTitle,
            displayTitle = wire.displayTitle,
            detailText = wire.detailText,
            metaLine = wire.metaLine,
            tone = wire.tone,
            steps = wire.steps,
            toolUses = wire.toolUses,
            tokens = wire.tokens,
            tokensText = wire.tokensText,
            activity = wire.activity,
            activityKind = wire.activityKind,
            summary = wire.summary,
            failure = wire.failure?.let(::decodeFailure),
            spawnStepIndex = wire.spawnStepIndex,
            startedAt = wire.startedAt,
            updatedAt = wire.updatedAt,
            transcriptMtime = wire.transcriptMtime,
            durationMs = wire.durationMs,
        )

    private fun decodeFailure(wire: AgentTreeFailureWire): AgentTreeFailure =
        AgentTreeFailure(kind = wire.kind, text = wire.text)

    private fun decodeMessage(wire: AgentTreeMessageWire): AgentTreeMessage =
        AgentTreeMessage(
            id = wire.id,
            nodeId = wire.nodeId,
            fromId = wire.fromId,
            fromLabel = wire.fromLabel,
            toId = wire.toId,
            toLabel = wire.toLabel,
            kind = wire.kind,
            kindText = wire.kindText,
            kindTone = wire.kindTone,
            title = wire.title,
            preview = wire.preview,
            truncated = wire.truncated,
            read = wire.read,
            timestamp = wire.timestamp,
            time = wire.time,
            shortTime = wire.shortTime,
        )

    private fun decodeAlert(wire: AgentTreeAlertWire): AgentTreeAlert =
        AgentTreeAlert(
            id = wire.id,
            kind = wire.kind,
            nodeId = wire.nodeId,
            label = wire.label,
            detail = wire.detail,
            since = wire.since,
            text = wire.text,
            severity = wire.severity,
        )
}
