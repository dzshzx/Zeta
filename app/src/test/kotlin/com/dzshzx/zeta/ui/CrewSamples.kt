package com.dzshzx.zeta.ui

import com.dzshzx.zeta.core.conv.SwarmCrew
import com.dzshzx.zeta.core.conv.SwarmCrewMember
import com.dzshzx.zeta.core.conv.SwarmKind
import com.dzshzx.zeta.core.conv.SwarmLineup
import com.dzshzx.zeta.core.conv.SwarmLineupGroup
import com.dzshzx.zeta.core.conv.WorkflowAgent
import com.dzshzx.zeta.core.conv.WorkflowMark
import com.dzshzx.zeta.core.conv.WorkflowPage
import com.dzshzx.zeta.core.conv.WorkflowPageGroup
import com.dzshzx.zeta.core.conv.WorkflowPhase
import com.dzshzx.zeta.core.conv.WorkflowRun

/** 界面测试共用的工作流和协同队伍：一次审查到一半、有一个失败的工作流；一支两个人在工作、一个出错的队伍。 */
internal object CrewSamples {
    val run =
        WorkflowRun(
            id = "wf-1",
            toolUseId = "tu-wf",
            title = "按清单清理四个仓并审查返修",
            name = "history-cleanup",
            mark = WorkflowMark.Running,
            startedAt = TestNow - 226_000,
            ended = 7,
            failed = 1,
            total = 10,
            summary = "2 个运行中",
            failures = "1 个失败",
            tokens = "共 715K Token",
            record = "进行中",
            now = "审查 3/6",
            phases =
                listOf(
                    WorkflowPhase("修改", WorkflowMark.Done, 4, 0, 4, "4/4"),
                    WorkflowPhase("审查", WorkflowMark.Running, 3, 1, 6, "3/6"),
                    WorkflowPhase("返修", WorkflowMark.Pending, progress = "未开始"),
                ),
            current = 1,
        )

    val finished =
        run.copy(
            mark = WorkflowMark.Done,
            endedAt = TestNow,
            summary = "",
            record = "11 个子代理 · 1 个失败 · 5 分 20 秒",
            now = "11 个子代理 · 1 个失败 · 5 分 20 秒",
            current = -1,
        )

    private fun agent(
        id: String,
        label: String,
        mark: WorkflowMark,
        status: String,
        detail: String,
    ) =
        WorkflowAgent(
            id,
            label,
            mark,
            detail,
            if (id.isEmpty()) "" else "Haiku 5.5 · 38 秒 · 41K Token",
            status,
        )

    val page =
        WorkflowPage(
            run = run,
            loaded = true,
            groups =
                listOf(
                    WorkflowPageGroup(
                        title = "审查",
                        mark = WorkflowMark.Running,
                        progress = "3/6",
                        expanded = true,
                        agents =
                            listOf(
                                agent(
                                    "a1",
                                    "审查:文档配置一致",
                                    WorkflowMark.Failed,
                                    "失败",
                                    "接口返回 400：请求内容过长",
                                ),
                                agent(
                                    "a2",
                                    "审查:迁移代码",
                                    WorkflowMark.Running,
                                    "运行中",
                                    "运行 go test ./...",
                                ),
                                agent(
                                    "a3",
                                    "审查:代码与机制",
                                    WorkflowMark.Running,
                                    "运行中",
                                    "读取 internal/storage/migrate.go",
                                ),
                                agent("", "审查:保留期安全", WorkflowMark.Pending, "排队中", ""),
                                agent("a5", "审查:手册", WorkflowMark.Done, "已完成", "没有发现要返修的问题"),
                                agent("a6", "审查:指纹契约", WorkflowMark.Done, "已完成", "一处注释过时，其余通过"),
                            ),
                    ),
                    WorkflowPageGroup(
                        title = "修改",
                        mark = WorkflowMark.Done,
                        progress = "4/4",
                        elapsed = "1 分 55 秒",
                        agents = listOf(agent("b1", "修改:甲仓", WorkflowMark.Done, "已完成", "已提交")),
                    ),
                    WorkflowPageGroup("返修", WorkflowMark.Pending, "未开始"),
                ),
        )

    val coordinator =
        SwarmCrewMember(name = "coordinator", identity = "协调者", kind = SwarmKind.Coordinator)
    private val bgPower =
        SwarmCrewMember(
            "bg-power",
            "后台耗电治理作者",
            SwarmKind.Build,
            "c-bg",
            task = "收窄唤醒锁、常亮、WebView 与账号空转",
        )
    private val hubDelta =
        SwarmCrewMember(
            "hub-delta",
            "Go 中枢与流式协议减负作者",
            SwarmKind.Build,
            "c-hub",
            working = true,
            activity = "正在运行 go test ./helper/conv",
            task = "消除中枢 JSON 放大与流式重传",
        )
    private val scout =
        SwarmCrewMember(
            "scout",
            "竞品做法调研",
            SwarmKind.Research,
            "c-scout",
            alert = "额度用完",
            alertSeverity = "warning",
            task = "查三家同类客户端怎么省电",
        )
    private val verifier =
        SwarmCrewMember(
            "verifier",
            "验证、代码审查与真机性能基准员",
            SwarmKind.Review,
            "c-ver",
            working = true,
            activity = "正在读取 ui/chat/ChatGlass.kt",
            task = "测真机基线、审查改动并验证前后对照",
        )
    private val deployer = SwarmCrewMember("deployer", "部署运维", SwarmKind.Ops, "c-ops")
    private val helper = SwarmCrewMember("helper", kind = SwarmKind.Member, id = "c-helper")
    private val monitor = SwarmCrewMember("monitor", "巡检员", SwarmKind.Monitor, "c-mon")

    val crew =
        SwarmCrew(
            title = "前后台耗电治理与渲染优化",
            live = true,
            members =
                listOf(coordinator, bgPower, hubDelta, scout, verifier, deployer, helper, monitor),
            record = "进行中",
        )

    val lineup =
        SwarmLineup(
            coordinator = coordinator,
            assigned = "已交办 6 个成员",
            goal = "降后台唤醒与协议放大，保玻璃观感压渲染功耗并真机实测",
            groups =
                listOf(
                    SwarmLineupGroup("后台休眠与通信减负", members = listOf(bgPower, hubDelta, scout)),
                    SwarmLineupGroup("审查与真机实测", members = listOf(verifier, monitor)),
                    SwarmLineupGroup(
                        "已结束 · 2",
                        collapsed = true,
                        members = listOf(deployer, helper),
                    ),
                ),
        )
}
