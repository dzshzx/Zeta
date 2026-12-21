package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.conv.SwarmAlertView
import com.dzshzx.zeta.core.conv.SwarmBoardMemberMeta
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmControl
import com.dzshzx.zeta.core.conv.SwarmEarlierReply
import com.dzshzx.zeta.core.conv.SwarmLineup
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.SwarmTextToken
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.stringList
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull

internal object HubSwarmDecoder {
    fun decodeSwarmState(obj: JsonObject): SwarmState =
        SwarmState(
            title = obj.str("title").orEmpty(),
            members = obj.objectArray("members").map(::decodeSwarmMember),
            workingCount = obj.int("workingCount") ?: 0,
            alertCount = obj.int("alertCount") ?: 0,
            remoteUnsupported = obj.flag("remoteUnsupported"),
            backend = obj.str("backend").orEmpty(),
            readError = obj.str("readError").orEmpty(),
        )

    fun decodeSwarmPage(obj: JsonObject): SwarmPage =
        SwarmPage(
            watched = obj.flag("watched"),
            loaded = obj.flag("loaded"),
            rev = obj.int("rev") ?: 0,
            id = obj.str("id").orEmpty(),
            title = obj.str("title").orEmpty(),
            subtitle = obj.str("subtitle").orEmpty(),
            backend = obj.str("backend").orEmpty(),
            remoteUnsupported = obj.flag("remoteUnsupported"),
            remoteNotice = obj.str("remoteNotice").orEmpty(),
            head = obj.int("head") ?: 0,
            boardEpoch = obj.int("boardEpoch") ?: 0,
            workingCount = obj.int("workingCount") ?: 0,
            alertCount = obj.int("alertCount") ?: 0,
            omitted = obj.int("omitted") ?: 0,
            total = obj.int("total") ?: 0,
            readError = obj.str("readError").orEmpty(),
            readNotice = obj.str("readNotice").orEmpty(),
            stale = obj.flag("stale"),
            lastPostTime = obj.str("lastPostTime").orEmpty(),
            memberFilter = obj.str("memberFilter").orEmpty(),
            filterChoices = obj.stringList("filterChoices"),
            channels = obj.objectArray("channels").map(::decodeChannel),
            visibleChannels = obj.objectArray("visibleChannels").map(::decodeChannel),
            alerts = obj.objectArray("alerts").map(::decodeAlert),
            messages = obj.objectArray("messages").map(::decodeMessage),
            lineup =
                obj.obj("lineup")?.let {
                    HubWireJson.decode(SwarmLineup.serializer(), it, "swarm.lineup")
                } ?: SwarmLineup(),
            members = obj.objectArray("members").map(::decodeMemberMeta),
            dashboardJson = obj.obj("dashboard")?.toString().orEmpty(),
        )

    fun decodeSwarmEarlier(obj: JsonObject): SwarmEarlierReply =
        SwarmEarlierReply(
            omitted = obj.int("omitted") ?: 0,
            total = obj.int("total") ?: 0,
            boardEpoch = obj.int("boardEpoch") ?: 0,
            stale = obj.flag("stale"),
            located = obj.flag("located"),
            found = obj.flag("found"),
            locateSeq = obj.int("locateSeq") ?: 0,
            locateIndex = obj.int("locateIndex") ?: -1,
            board = obj.obj("board")?.let(::decodeSwarmPage) ?: SwarmPage(),
        )

    private fun decodeSwarmMember(obj: JsonObject): SwarmMember =
        SwarmMember(conversationId = obj.str("conversationId").orEmpty())

    private fun decodeAlert(obj: JsonObject): SwarmAlertView =
        SwarmAlertView(
            id = obj.str("id").orEmpty(),
            kind = obj.str("kind").orEmpty(),
            member = obj.str("member").orEmpty(),
            conversationId = obj.str("conversationId").orEmpty(),
            detail = obj.str("detail").orEmpty(),
            since = obj.long("since") ?: 0L,
            text = obj.str("text").orEmpty(),
            severity = obj.str("severity").orEmpty(),
        )

    private fun decodeChannel(obj: JsonObject): SwarmChannel =
        SwarmChannel(
            name = obj.str("name").orEmpty(),
            topic = obj.str("topic").orEmpty(),
            createdBy = obj.str("createdBy").orEmpty(),
            archived = obj.flag("archived"),
        )

    private fun decodeControl(obj: JsonObject): SwarmControl =
        SwarmControl(
            op = obj.str("op").orEmpty(),
            channel = obj.str("channel").orEmpty(),
            topic = obj.str("topic").orEmpty(),
            members = obj.stringList("members"),
            prev = decodeControlMembershipMap(obj.obj("prev")),
            next = decodeControlMembershipMap(obj.obj("next")),
        )

    private fun decodeControlMembershipMap(obj: JsonObject?): Map<String, List<String>?> {
        if (obj == null) return emptyMap()
        return buildMap {
            for ((k, v) in obj) {
                when (v) {
                    is JsonNull -> put(k, null)
                    is JsonArray -> put(k, v.mapNotNull { (it as? JsonPrimitive)?.contentOrNull })
                    else -> Unit
                }
            }
        }
    }

    private fun decodeMemberMeta(obj: JsonObject): SwarmBoardMemberMeta =
        SwarmBoardMemberMeta(
            name = obj.str("name").orEmpty(),
            role = obj.str("role").orEmpty(),
            identity = obj.str("identity").orEmpty(),
            kind = obj.str("kind").orEmpty(),
            model = obj.str("model").orEmpty(),
            desiredModel = obj.str("desiredModel").orEmpty(),
            appliedModel = obj.str("appliedModel").orEmpty(),
            status = obj.str("status").orEmpty(),
            phase = obj.str("phase").orEmpty(),
            desiredState = obj.str("desiredState").orEmpty(),
            workspaceMode = obj.str("workspaceMode").orEmpty(),
            workspace = obj.str("workspace").orEmpty(),
            wakeMode = obj.str("wakeMode").orEmpty(),
            killed = obj.flag("killed") || obj.flag("terminated"),
            isRoleWorker = obj.flag("isRoleWorker"),
            channels = obj.stringList("channels"),
            posts = obj.int("posts") ?: 0,
            lastPostSeq = obj.int("lastPostSeq") ?: 0,
            lastPostTime = obj.str("lastPostTime").orEmpty(),
            unread = obj.int("unread") ?: 0,
            steps = obj.int("steps") ?: 0,
            conversationId = obj.str("conversationId").orEmpty(),
            activity = obj.str("activity").orEmpty(),
            activityKind = obj.str("activityKind").orEmpty(),
        )

    private fun decodeToken(obj: JsonObject): SwarmTextToken =
        SwarmTextToken(
            kind = obj.str("kind").orEmpty(),
            text = obj.str("text").orEmpty(),
            seq = obj.int("seq") ?: 0,
        )

    private fun decodeMessage(obj: JsonObject): SwarmMessage =
        SwarmMessage(
            seq = obj.int("seq") ?: 0,
            agent = obj.str("agent").orEmpty(),
            text = obj.str("text").orEmpty(),
            time = obj.str("time").orEmpty(),
            shortTime = obj.str("shortTime").orEmpty(),
            timestamp = obj.long("timestamp") ?: 0L,
            kind = obj.str("kind").orEmpty(),
            requestId = obj.str("requestId").orEmpty(),
            channel = obj.str("channel").orEmpty(),
            control = obj.obj("control")?.let(::decodeControl),
            mentions = obj.stringList("mentions"),
            all = obj.flag("all"),
            channelMentions = obj.stringList("channelMentions"),
            viaChannel = obj.stringList("viaChannel"),
            seqRefs = obj.intArray("seqRefs"),
            tokens = obj.objectArray("tokens").map(::decodeToken),
        )

    private fun JsonObject.objectArray(key: String): List<JsonObject> =
        arr(key).orEmpty().filterIsInstance<JsonObject>()

    private fun JsonObject.intArray(key: String): List<Int> =
        arr(key).orEmpty().mapNotNull { (it as? JsonPrimitive)?.intOrNull }
}
