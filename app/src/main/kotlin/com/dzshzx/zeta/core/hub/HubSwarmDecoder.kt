package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.conv.SwarmAlertView
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmControl
import com.dzshzx.zeta.core.conv.SwarmEarlierReply
import com.dzshzx.zeta.core.conv.SwarmLineup
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmRawDashboard
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.SwarmTextToken
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SwarmAlertViewWire
import com.dzshzx.zeta.core.hub.wire.SwarmChannelWire
import com.dzshzx.zeta.core.hub.wire.SwarmControlWire
import com.dzshzx.zeta.core.hub.wire.SwarmEarlierReplyWire
import com.dzshzx.zeta.core.hub.wire.SwarmMemberWire
import com.dzshzx.zeta.core.hub.wire.SwarmMessageWire
import com.dzshzx.zeta.core.hub.wire.SwarmPageWire
import com.dzshzx.zeta.core.hub.wire.SwarmStateWire
import com.dzshzx.zeta.core.hub.wire.SwarmTextTokenWire
import kotlinx.serialization.json.JsonObject

internal object HubSwarmDecoder {
    fun decodeSwarmState(obj: JsonObject): SwarmState =
        decodeSwarmState(HubWireJson.decode(SwarmStateWire.serializer(), obj, "swarm"))

    fun decodeSwarmState(wire: SwarmStateWire): SwarmState =
        SwarmState(
            title = wire.title,
            members = wire.members.orEmpty().map(::decodeSwarmMember),
            workingCount = wire.workingCount,
            alertCount = wire.alertCount,
            remoteUnsupported = wire.remoteUnsupported,
            backend = wire.backend,
            readError = wire.readError,
        )

    fun decodeSwarmPage(obj: JsonObject): SwarmPage =
        decodeSwarmPage(HubWireJson.decode(SwarmPageWire.serializer(), obj, "swarm_page"))

    fun decodeSwarmPage(wire: SwarmPageWire): SwarmPage =
        SwarmPage(
            watched = wire.watched,
            loaded = wire.loaded,
            rev = wire.rev,
            id = wire.id,
            title = wire.title,
            subtitle = wire.subtitle,
            backend = wire.backend,
            remoteUnsupported = wire.remoteUnsupported,
            remoteNotice = wire.remoteNotice,
            head = wire.head,
            boardEpoch = wire.boardEpoch,
            workingCount = wire.workingCount,
            alertCount = wire.alertCount,
            omitted = wire.omitted,
            total = wire.total,
            readError = wire.readError,
            readNotice = wire.readNotice,
            stale = wire.stale,
            lastPostTime = wire.lastPostTime,
            memberFilter = wire.memberFilter,
            filterChoices = wire.filterChoices.orEmpty(),
            channels = wire.channels.orEmpty().map(::decodeChannel),
            visibleChannels = wire.visibleChannels.orEmpty().map(::decodeChannel),
            alerts = wire.alerts.orEmpty().map(::decodeAlert),
            messages = wire.messages.orEmpty().map(::decodeMessage),
            lineup = wire.lineup ?: SwarmLineup(),
            rawDashboard = wire.dashboard?.let { SwarmRawDashboard(wire.rev, it) },
        )

    fun decodeSwarmEarlier(obj: JsonObject): SwarmEarlierReply =
        decodeSwarmEarlier(
            HubWireJson.decode(SwarmEarlierReplyWire.serializer(), obj, "swarm_earlier"),
        )

    fun decodeSwarmEarlier(wire: SwarmEarlierReplyWire): SwarmEarlierReply =
        SwarmEarlierReply(
            omitted = wire.omitted,
            total = wire.total,
            boardEpoch = wire.boardEpoch,
            stale = wire.stale,
            located = wire.located,
            found = wire.found,
            locateSeq = wire.locateSeq,
            locateIndex = wire.locateIndex,
            board = wire.board?.let(::decodeSwarmPage) ?: SwarmPage(),
        )

    private fun decodeSwarmMember(wire: SwarmMemberWire): SwarmMember =
        SwarmMember(conversationId = wire.conversationId)

    private fun decodeAlert(wire: SwarmAlertViewWire): SwarmAlertView =
        SwarmAlertView(
            id = wire.id,
            kind = wire.kind,
            member = wire.member,
            conversationId = wire.conversationId,
            detail = wire.detail,
            since = wire.since,
            text = wire.text,
            severity = wire.severity,
        )

    private fun decodeChannel(wire: SwarmChannelWire): SwarmChannel =
        SwarmChannel(
            name = wire.name,
            topic = wire.topic,
            createdBy = wire.createdBy,
            archived = wire.archived,
        )

    private fun decodeControl(wire: SwarmControlWire): SwarmControl =
        SwarmControl(
            op = wire.op,
            channel = wire.channel,
            topic = wire.topic,
            members = wire.members.orEmpty(),
        )

    private fun decodeToken(wire: SwarmTextTokenWire): SwarmTextToken =
        SwarmTextToken(
            kind = wire.kind,
            text = wire.text,
            seq = wire.seq,
        )

    private fun decodeMessage(wire: SwarmMessageWire): SwarmMessage =
        SwarmMessage(
            seq = wire.seq,
            agent = wire.agent,
            text = wire.text,
            time = wire.time,
            shortTime = wire.shortTime,
            timestamp = wire.timestamp,
            kind = wire.kind,
            requestId = wire.requestId,
            channel = wire.channel,
            control = wire.control?.let(::decodeControl),
            mentions = wire.mentions.orEmpty(),
            all = wire.all,
            channelMentions = wire.channelMentions.orEmpty(),
            viaChannel = wire.viaChannel.orEmpty(),
            seqRefs = wire.seqRefs.orEmpty(),
            tokens = wire.tokens.orEmpty().map(::decodeToken),
        )
}
