import Foundation
import Testing
@testable import Zeta

/// 聊天域契约解码：别处运行接管卡片、协同工作板整理与正文词法片段、回答内 Markdown 图片分组与取图参数。
@Suite struct ChatDomainDecodingTests {
    private var sampleSwarmJSON: String {
        #"""
        {"watched":true,"loaded":true,"rev":3,"id":"sw-1","title":"协同发布","subtitle":"1 出错 · 最新消息 12-05 21:53",
         "head":12,"omitted":5,"total":12,"lastPostTime":"2026-12-05 21:53:10",
         "plan":{"goal":{"title":"发布","line":"完成四端修复"},
                 "tasks":{"ios-fix":"补齐 iOS 工作板","extra-task":"收尾"},
                 "threads":[{"id":"t1","title":"客户端","goal":"同步体验","tasks":["ios-fix"]}]},
         "channels":[{"name":"main"},{"name":"ios","topic":"iOS 同步"}],
         "visibleChannels":[{"name":"ios","topic":"iOS 同步"}],
         "alerts":[{"id":"a1","kind":"error","member":"ios-fix","conversationId":"conv-1",
                    "severity":"error","text":"ios-fix 出错"}],
         "members":[{"name":"ios-fix","status":"working","statusText":"工作中","displayStatusText":"出错",
                     "alertSeverity":"error","modelName":"Pro","conversationId":"conv-1",
                     "steps":4,"posts":2,"unread":1},
                    {"name":"done-bot","status":"killed","statusText":"已结束","displayStatusText":"已结束",
                     "terminated":true}],
         "activeMembers":[{"name":"ios-fix","status":"working","statusText":"工作中","displayStatusText":"出错",
                           "alertSeverity":"error","modelName":"Pro","conversationId":"conv-1",
                           "steps":4,"posts":2,"unread":1}],
         "terminatedMembers":[{"name":"done-bot","status":"killed","statusText":"已结束",
                               "displayStatusText":"已结束","terminated":true}],
         "messages":[{"seq":12,"agent":"ios-fix","text":"@coordinator 看 `foo` 和 #6","time":"21:53:10",
                      "shortTime":"21:53","channel":"ios","mentions":["coordinator"],"seqRefs":[6],
                      "tokens":[{"kind":"mention","text":"@coordinator"},{"kind":"plain","text":" 看 "},
                                {"kind":"code","text":"foo"},{"kind":"plain","text":" 和 "},
                                {"kind":"seq_ref","text":"#6","seq":6}]}]}
        """#
    }

    /// 协同工作板快照与翻页回包解码，含中枢预整理的副摘要、分组名册、可见频道、告警严重度与正文词法片段。
    @Test func swarmPageAndEarlierDecoding() throws {
        let json = sampleSwarmJSON
        let page = try JSONDecoder().decode(SwarmPage.self, from: Data(json.utf8))
        #expect(page.watched && page.loaded && page.omitted == 5)
        #expect(page.subtitle == "1 出错 · 最新消息 12-05 21:53")
        #expect(page.plan?.sections.count == 2)
        #expect(page.visibleChannels.map(\.name) == ["ios"])
        #expect(page.alerts[0].severity == "error")
        #expect(page.alerts[0].conversationId == "conv-1")
        #expect(page.activeMembers.map(\.name) == ["ios-fix"])
        #expect(page.activeMembers[0].displayStatusLabel == "出错")
        #expect(page.activeMembers[0].alertSeverity == "error")
        #expect(page.terminatedMembers.map(\.name) == ["done-bot"])
        #expect(page.terminatedMembers[0].terminated)
        #expect(page.messages[0].recipientsText == "@coordinator")
        #expect(page.messages[0].shortTime == "21:53")
        #expect(page.messages[0].seqRefs == [6])
        #expect(page.messages[0].tokens.count == 5)
        #expect(page.messages[0].tokens[2].kind == "code" && page.messages[0].tokens[2].text == "foo")
        #expect(page.messages[0].tokens[4].kind == "seq_ref" && page.messages[0].tokens[4].seq == 6)

        let earlierJSON = #"""
            {"messages":[],"omitted":0,"total":12,"located":true,"found":true,
             "locateSeq":6,"locateIndex":0,"board":\#(json)}
            """#
        let earlier = try JSONDecoder().decode(SwarmEarlierReply.self, from: Data(earlierJSON.utf8))
        #expect(earlier.located && earlier.found && earlier.locateSeq == 6 && earlier.locateIndex == 0)
        #expect(earlier.board.id == "sw-1")
    }

    /// 别处运行接管卡片与中枢确认应答解码：blocked 时读取 handoff 与 can_end，ActionReply 解析 confirm。
    @Test func handoffCardDecoding() throws {
        let base = #"""
            {"conv_id":"c-1","backend":"dev-1","session":"s-1","title":"对话","device":"box","cwd":"/w",
             "opening":false,"problem":"","link_problem":"","connected":true,"busy":false,
             "status":"","model":"","earlier":0,"items":[],"process":true,"finished":[]
            """#
        let blockedJSON = base + #"""
            ,"blocked":true,"can_end":true,"handoff":{"title":"对话正在本机终端中运行","summary":"当前空闲。",
             "button":"接管对话","enabled":true,"place":"本机终端中"}}
            """#
        let blocked = try JSONDecoder().decode(ChatState.self, from: Data(blockedJSON.utf8))
        let card = try #require(blocked.handoff)
        #expect(blocked.canEnd == true)
        #expect(card.title == "对话正在本机终端中运行")
        #expect(card.summary == "当前空闲。")
        #expect(card.button == "接管对话")
        #expect(card.enabled)
        #expect(card.place == "本机终端中")

        let free = try JSONDecoder().decode(ChatState.self, from: Data((base + #","blocked":false}"#).utf8))
        #expect(free.handoff == nil)

        let replyJSON = #"""
            {"ok":false,"confirm":{"title":"结束这个对话？","summary":"该对话仍在进行。","button":"结束"}}
            """#
        let reply = try JSONDecoder().decode(ActionReply.self, from: Data(replyJSON.utf8))
        #expect(!reply.accepted)
        #expect(reply.confirm == ActionConfirm(title: "结束这个对话？", summary: "该对话仍在进行。", button: "结束"))
    }

    /// 回答内 Markdown 图片分组解码、文件版本缓存键与 subagent_id 取图参数。
    @Test func answerImagesAndChatImageParams() throws {
        let json = #"""
            {"kind":"answer","id":"a-1","text":"原正文\n![图](/tmp/a.png)",
             "answer_images":{"text":"原正文","groups":[
               [{"kind":"file","path":"/tmp/a.png","version":"1700:128"},
                {"kind":"file","path":"/tmp/b.png"}],
               [{"kind":"remote","url":"https://example.com/p.png"}]
             ]}}
            """#
        let item = try JSONDecoder().decode(Item.self, from: Data(json.utf8))
        #expect(item.displayText == "原正文")
        let answerImages = try #require(item.answerImages)
        #expect(answerImages.groups.count == 2)

        let versioned = answerImages.groups[0][0]
        #expect(versioned.cacheKey == "file:/tmp/a.png@1700:128")
        #expect(!versioned.remote)
        let subParams = versioned.params(subagentID: "tu-1")
        #expect(subParams["kind"] as? String == "file")
        #expect(subParams["path"] as? String == "/tmp/a.png")
        #expect(subParams["subagent_id"] as? String == "tu-1")
        #expect(versioned.params()["subagent_id"] == nil)

        let plainFile = answerImages.groups[0][1]
        #expect(plainFile.cacheKey == "file:/tmp/b.png")

        let remote = answerImages.groups[1][0]
        #expect(remote.cacheKey == "remote:https://example.com/p.png")
        #expect(remote.remote)
        #expect(remote.params()["kind"] as? String == "remote")
        #expect(remote.params()["url"] as? String == "https://example.com/p.png")
    }

    private var sampleAgentTreePageJSON: String {
        #"""
        {"watched":true,"loaded":true,"rev":4,"sessionId":"sess-root","mode":"boost","boostKind":"coding",
         "title":"深度编码","subtitle":"1 运行中 · 1 告警","totalNodes":3,"activeCount":1,"alertCount":1,
         "totalMessages":2,"readError":"","readNotice":"","stale":false,"nodeFilter":"",
         "filterChoices":[{"id":"coord-1","label":"协调调度"},{"id":"arch-1","label":"架构规划"},
                          {"id":"impl-1","label":"代码实现"}],
         "nodes":[{"id":"coord-1","depth":1,"typeName":"deep_coder_coordinator","role":"DeepCoder",
                   "label":"协调调度","displayTitle":"DeepCoder","metaLine":"Pro · 3 步 · 12 秒",
                   "model":"pro","modelName":"Pro","status":"waiting","statusText":"等待中",
                   "displayStatusText":"等待中","steps":3,"toolUses":2,"durationMs":12000},
                  {"id":"arch-1","parentId":"coord-1","depth":2,"typeName":"architect","role":"架构规划",
                   "stageKind":"architect","stageLabel":"架构规划","displayTitle":"架构规划","detailText":"输出方案",
                   "metaLine":"Pro · 5 步 · 32 秒","modelName":"Pro","status":"completed",
                   "statusText":"已完成","displayStatusText":"已完成","summary":"输出方案","steps":5,"durationMs":32000},
                  {"id":"impl-1","parentId":"coord-1","depth":2,"typeName":"implementer","role":"代码实现",
                   "stageKind":"implementer","stageLabel":"代码实现","displayTitle":"代码实现","detailText":"编辑路由",
                   "metaLine":"Flash · 2 步 · 8 秒","modelName":"Flash","status":"running",
                   "statusText":"运行中","displayStatusText":"出错","alertSeverity":"error",
                   "activity":"编辑路由","failure":{"kind":"error","text":"构建失败"},"steps":2,"durationMs":8000}],
         "pipelines":[{"kind":"coding","title":"深度编码",
                       "coordinator":{"id":"coord-1","depth":1,"role":"DeepCoder","status":"waiting",
                                      "statusText":"等待中","displayStatusText":"等待中"},
                       "rounds":[{"index":1,"label":"第 1 轮",
                                  "stages":[{"id":"arch-1","parentId":"coord-1","depth":2,"role":"架构规划",
                                             "stageLabel":"架构规划","status":"completed","statusText":"已完成",
                                             "displayStatusText":"已完成"},
                                            {"id":"impl-1","parentId":"coord-1","depth":2,"role":"代码实现",
                                             "stageLabel":"代码实现","status":"running","statusText":"运行中",
                                             "displayStatusText":"出错","alertSeverity":"error"}]}]}],
         "messages":[{"id":"m1","nodeId":"coord-1","fromId":"arch-1","fromLabel":"架构规划",
                      "toId":"coord-1","toLabel":"DeepCoder","kind":"report","kindText":"汇报",
                      "title":"方案完成","preview":"已输出架构方案摘要…","truncated":true,"read":true,
                      "timestamp":1733500000,"time":"12:00:00","shortTime":"12:00"}],
         "alerts":[{"id":"al-1","kind":"error","nodeId":"impl-1","label":"代码实现",
                    "detail":"构建失败","since":1733500100,"text":"代码实现：构建失败","severity":"error"}]}
        """#
    }

    /// 多代理执行树慢变摘要、完整看板快照、按需全文消息与子代理失败/通用状态字段解码。
    @Test func agentTreeAndMessageContentDecoding() throws {
        let summaryJSON = #"""
            {"mode":"boost","boostKind":"coding","title":"深度编码","hasNonSwarm":true,"totalNodes":3,
             "activeCount":1,"alertCount":1,"activeLabel":"代码实现","activeAction":"编辑路由",
             "roots":[{"id":"coord-1","typeName":"deep_coder_coordinator","role":"DeepCoder",
                       "label":"协调调度","status":"running","killed":false,"swarm":false,
                       "statusText":"运行中","stageKind":"coordinator"}],
             "entry":{"title":"深度编码","primaryRootTitle":"DeepCoder","nodeCount":3,"running":true,
                      "activeCount":1,"alertCount":1,"activeDetail":"代码实现 · 编辑路由",
                      "idleDetail":"DeepCoder","stripHeadline":"深度编码 · 1 项运行中",
                      "stripDetail":"代码实现 · 编辑路由 · 1 条告警","stripTone":"warning",
                      "entrySummary":"共 3 个节点 · 代码实现 · 编辑路由","entryEndText":"1 条告警",
                      "entryEndTone":"warning"},
             "fallback":{"mode":"boost","boostKind":"coding","title":"深度编码","subtitle":"正在读取执行树…",
                         "totalNodes":3,"filterChoices":[{"id":"coord-1","label":"协调调度"}],
                         "nodes":[{"id":"coord-1","displayTitle":"DeepCoder"}]}}
            """#
        let summary = try JSONDecoder().decode(ChatAgentTree.self, from: Data(summaryJSON.utf8))
        #expect(summary.mode == "boost" && summary.boostKind == "coding")
        #expect(summary.hasNonSwarm && summary.hasBoard)
        #expect(summary.totalNodes == 3 && summary.activeCount == 1 && summary.alertCount == 1)
        #expect(summary.entry?.activeDetail == "代码实现 · 编辑路由")
        #expect(summary.entry?.stripHeadline == "深度编码 · 1 项运行中")
        #expect(summary.fallback?.subtitle == "正在读取执行树…")
        #expect(summary.roots.count == 1 && summary.roots[0].id == "coord-1")

        let page = try JSONDecoder().decode(AgentTreePage.self, from: Data(sampleAgentTreePageJSON.utf8))
        #expect(page.watched && page.loaded && page.rev == 4 && page.mode == "boost")
        #expect(page.filterChoices.map(\.label) == ["协调调度", "架构规划", "代码实现"])
        #expect(page.nodes.count == 3 && page.pipelines.count == 1)
        #expect(page.nodes[2].detailText == "编辑路由" && page.nodes[2].metaLine == "Flash · 2 步 · 8 秒")
        #expect(page.pipelines[0].rounds.count == 1 && page.pipelines[0].rounds[0].stages.count == 2)
        #expect(page.nodes[2].failure?.kind == "error" && page.nodes[2].failure?.text == "构建失败")
        #expect(page.messages.count == 1 && page.messages[0].uniqueKey == "coord-1:m1")
        #expect(page.messages[0].truncated && page.messages[0].kindLabel == "汇报")
        #expect(page.alerts.count == 1 && page.alerts[0].id == "al-1" && page.alerts[0].severity == "error")

        let contentJSON = #"""
            {"id":"m1","nodeId":"coord-1","fromId":"arch-1","fromLabel":"架构规划",
             "toId":"coord-1","toLabel":"DeepCoder","title":"方案完成",
             "content":"完整的架构方案正文","truncated":false,"timestamp":1733500000,"time":"12:00:00"}
            """#
        let content = try JSONDecoder().decode(AgentTreeMessageContent.self, from: Data(contentJSON.utf8))
        #expect(content.id == "m1" && content.nodeId == "coord-1")
        #expect(content.content == "完整的架构方案正文" && !content.truncated)

        let subagentJSON = #"""
            {"meta":{"agent_type":"implementer","description":"代码实现","model":"flash","failed":true},
             "state":"failed","swarm_status":"waiting","swarmStatusText":"等待","prompt":"修单测",
             "tool_uses":2,"running":false,"failure":"","items":[],"rev":2,"watched":true,"modelName":"Flash"}
            """#
        let subagent = try JSONDecoder().decode(SubagentPage.self, from: Data(subagentJSON.utf8))
        #expect(subagent.meta?.failed == true)
        #expect(subagent.swarmStatus == "waiting" && subagent.swarmStatusText == "等待")
    }

    /// 无存活进程时，dedupActiveTasks 不回退计入执行树与协同工作板的未收口活跃数；有存活进程时正常回退。
    @Test func dedupActiveTasksIgnoresTreeAndSwarmWhenProcessDead() throws {
        let basePrefix = #"""
            {"conv_id":"c-1","backend":"dev-1","session":"s-1","title":"历史会话","device":"box","cwd":"/w",
             "opening":false,"problem":"","link_problem":"","connected":true,"busy":false,"blocked":false,
             "status":"","model":"","earlier":0,"items":[],"finished":[],
             "agent_tree":{"mode":"boost","boostKind":"coding","title":"深度编码","hasNonSwarm":true,
                           "totalNodes":2,"activeCount":1,"roots":[{"id":"n-1","role":"DeepCoder","status":"running"}]},
             "swarm":{"title":"Demo","workingCount":2,"members":[{"name":"alpha","status":"working"}]}
            """#
        let dead = try JSONDecoder().decode(ChatState.self, from: Data((basePrefix + #","process":false}"#).utf8))
        #expect(dead.activeTasks == 0)
        #expect(dead.dedupActiveTasks == 0)

        let alive = try JSONDecoder().decode(ChatState.self, from: Data((basePrefix + #","process":true}"#).utf8))
        #expect(alive.dedupActiveTasks == 3)
    }

    /// 纯 /swarm 会话且 tasks 含成员任务时，extraBackgroundTasks 排除 swarm 成员与执行树根节点，仅保留额外任务。
    @Test func extraBackgroundTasksExcludesSwarmAndTreeMembers() throws {
        let json = #"""
            {"conv_id":"c-2","backend":"dev-1","session":"s-2","title":"Swarm","device":"box","cwd":"/w",
             "opening":false,"problem":"","link_problem":"","connected":true,"busy":false,"blocked":false,
             "status":"","model":"","earlier":0,"items":[],"process":true,"finished":[],
             "agent_tree":{"mode":"swarm","hasNonSwarm":false,"totalNodes":2,"activeCount":1,
                           "roots":[{"id":"root-gamma","role":"gamma","status":"completed","swarm":true}]},
             "swarm":{"title":"Pure Swarm","workingCount":1,
                      "members":[{"name":"alpha","status":"working","conversationId":"conv-alpha"},
                                 {"name":"beta","status":"waiting","conversationId":"conv-beta"}]},
             "tasks":[
               {"id":"conv-alpha","kind":"agent","description":"alpha","started_at":1000,
                "state":"running","running":true,"readable":false},
               {"id":"task-beta","kind":"agent","description":"beta","tool_use_id":"conv-beta",
                "started_at":1100,"state":"running","running":true,"readable":false},
               {"id":"root-gamma","kind":"agent","description":"gamma","started_at":1200,
                "state":"completed","running":false,"readable":false}
             ]}
            """#
        let pureSwarm = try JSONDecoder().decode(ChatState.self, from: Data(json.utf8))
        #expect(pureSwarm.extraBackgroundTasks.isEmpty)

        let extraTaskJSON = #"""
            ,{"id":"cmd-1","kind":"command","description":"go test","started_at":1300,
              "state":"running","running":true,"readable":true}]}
            """#
        let withCmdJSON = json.replacingOccurrences(of: "]}", with: extraTaskJSON)
        let withCmd = try JSONDecoder().decode(ChatState.self, from: Data(withCmdJSON.utf8))
        #expect(withCmd.extraBackgroundTasks.map(\.id) == ["cmd-1"])
    }
}
