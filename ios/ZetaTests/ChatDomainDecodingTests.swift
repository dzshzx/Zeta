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

    /// 别处运行接管卡片 JSON 解码：blocked 时读取中枢下发的 handoff，未占用时为 nil。
    @Test func handoffCardDecoding() throws {
        let base = #"""
            {"conv_id":"c-1","backend":"dev-1","session":"s-1","title":"对话","device":"box","cwd":"/w",
             "opening":false,"problem":"","link_problem":"","connected":true,"busy":false,
             "status":"","model":"","earlier":0,"items":[],"process":true,"finished":[]
            """#
        let blockedJSON = base + #"""
            ,"blocked":true,"handoff":{"title":"对话正在本机终端中运行","summary":"当前空闲。",
             "button":"接管对话","enabled":true,"place":"本机终端中","end_summary":"结束将停止对方进程。"}}
            """#
        let blocked = try JSONDecoder().decode(ChatState.self, from: Data(blockedJSON.utf8))
        let card = try #require(blocked.handoff)
        #expect(card.title == "对话正在本机终端中运行")
        #expect(card.summary == "当前空闲。")
        #expect(card.button == "接管对话")
        #expect(card.enabled)
        #expect(card.place == "本机终端中")
        #expect(card.endSummary == "结束将停止对方进程。")

        let free = try JSONDecoder().decode(ChatState.self, from: Data((base + #","blocked":false}"#).utf8))
        #expect(free.handoff == nil)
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
}
