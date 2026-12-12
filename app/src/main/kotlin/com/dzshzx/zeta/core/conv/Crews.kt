package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// 工作流和协同队伍（hub/chat 的 workflow.go、swarmcrew.go）：中枢算好、字已按界面语言出好，两端照着画。

/** 一次运行、一个阶段或一个子代理的状态图标。 */
@Serializable
enum class WorkflowMark {
    @SerialName("pending") Pending,
    @SerialName("running") Running,
    @SerialName("done") Done,
    @SerialName("failed") Failed,
    @SerialName("stopped") Stopped,
}

/** 一次工作流的进度。[phases] 按脚本里的先后，[current] 是正在做的那个的下标，没有时为 -1。 */
@Immutable
@Serializable
data class WorkflowRun(
    val id: String = "",
    val toolUseId: String = "",
    val title: String = "",
    val name: String = "",
    val mark: WorkflowMark = WorkflowMark.Pending,
    val stopping: Boolean = false,
    val startedAt: Long = 0,
    /** 还在跑时为 0。 */
    val endedAt: Long = 0,
    val ended: Int = 0,
    val failed: Int = 0,
    val total: Int = 0,
    val summary: String = "",
    val failures: String = "",
    val tokens: String = "",
    /** 聊天里那行记录行尾的字。 */
    val record: String = "",
    /** 列表里那一行的字：在跑时是正在做的阶段和进度，结束后同 [record]。 */
    val now: String = "",
    val phases: List<WorkflowPhase> = emptyList(),
    val current: Int = -1,
) {
    val running: Boolean
        get() = mark == WorkflowMark.Running

    val currentPhase: WorkflowPhase?
        get() = phases.getOrNull(current)
}

@Immutable
@Serializable
data class WorkflowPhase(
    val title: String = "",
    val mark: WorkflowMark = WorkflowMark.Pending,
    val ended: Int = 0,
    val failed: Int = 0,
    val total: Int = 0,
    val progress: String = "",
    /** 在页面上一开始要不要展开。 */
    val expanded: Boolean = false,
)

/** 一次工作流的页面（中枢的 `workflow`）：[run] 之外是各阶段连同子代理，次序中枢排好。 */
@Immutable
data class WorkflowPage(
    val run: WorkflowRun = WorkflowRun(),
    val loaded: Boolean = false,
    val groups: List<WorkflowPageGroup> = emptyList(),
)

/** [WorkflowPage] 里除 [WorkflowRun] 以外的字段：中枢把两份并在同一个对象里。 */
@Serializable
internal data class WorkflowPageRest(
    val loaded: Boolean = false,
    val groups: List<WorkflowPageGroup> = emptyList(),
)

@Immutable
@Serializable
data class WorkflowPageGroup(
    val title: String = "",
    val mark: WorkflowMark = WorkflowMark.Pending,
    val progress: String = "",
    val expanded: Boolean = false,
    val elapsed: String = "",
    val agents: List<WorkflowAgent> = emptyList(),
)

/** 工作流派出的一个子代理；还没开始的没有 [id]，打不开。 */
@Immutable
@Serializable
data class WorkflowAgent(
    val id: String = "",
    val label: String = "",
    val mark: WorkflowMark = WorkflowMark.Pending,
    val detail: String = "",
    val meta: String = "",
    val status: String = "",
)

/** 对话里的协同队伍此刻的样子；[live] 是队伍还在，输入框上方要显示。 */
@Immutable
@Serializable
data class SwarmCrew(
    val title: String = "",
    val live: Boolean = false,
    val members: List<SwarmCrewMember> = emptyList(),
    val record: String = "",
)

/** 成员身份的归类，决定头像画哪种。 */
@Serializable
enum class SwarmKind {
    @SerialName("member") Member,
    @SerialName("coordinator") Coordinator,
    @SerialName("monitor") Monitor,
    @SerialName("build") Build,
    @SerialName("research") Research,
    @SerialName("review") Review,
    @SerialName("ops") Ops,
}

/** 队伍里的一个成员。[id] 用来打开它的完整步骤，协调者就是主对话、没有；[task] 是计划里给它的任务，只有工作板总览里有。 */
@Immutable
@Serializable
data class SwarmCrewMember(
    val name: String = "",
    val identity: String = "",
    val kind: SwarmKind = SwarmKind.Member,
    val id: String = "",
    val working: Boolean = false,
    val activity: String = "",
    val alert: String = "",
    val alertSeverity: String = "",
    val task: String = "",
)

/** 工作板总览：协调者单列，其余按计划里的分组。 */
@Immutable
@Serializable
data class SwarmLineup(
    val coordinator: SwarmCrewMember? = null,
    val assigned: String = "",
    val goal: String = "",
    val groups: List<SwarmLineupGroup> = emptyList(),
)

@Immutable
@Serializable
data class SwarmLineupGroup(
    val title: String = "",
    val collapsed: Boolean = false,
    val members: List<SwarmCrewMember> = emptyList(),
)

@Immutable
@Serializable
data class CrewGroup(
    val workflows: List<String> = emptyList(),
    val swarm: Boolean = false,
    val hidden: List<String> = emptyList(),
)
