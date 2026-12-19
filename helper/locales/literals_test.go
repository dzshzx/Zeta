package locales_test

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/locales/literalcheck"
)

// 核心推给客户端的话从文字表来（docs/i18n.md「文字表与生成命令」）：扫对话链路上的包（对话、条目、确认卡、托管进程）的非测试 Go 文件，
// 含汉字的字符串字面量只能是下面例外清单里的。推给客户端的提示和出错用种类码（locales.M、locales.Err）；
// 确实不该翻译的（日志、只在有缺陷时出现的内部错误、认 Claude Code 文字的正则）加一条例外，写明理由。
//
// 这是 hub、windows、app 已有同类检查在核心的延伸：那三处只扫各自的界面代码，核心推给客户端的文字由这里管。

var scanned = []string{"conv", "transcript", "prompt", "host"}

// 例外的理由。
const (
	// whyBadRequest：客户端发来的请求缺参数、方法名不对或重名，只在客户端有缺陷时出现。
	whyBadRequest = literalcheck.WhyInner + "（请求缺参数或不合协议，只在客户端有缺陷时出现）"
	// whyPeerChecked：zeta-peers 投递前已校验过目标、内容和是不是发给自己，走到这里是核心有缺陷。
	whyPeerChecked = literalcheck.WhyInner + "（zeta-peers 投递前已校验过，走到这里是核心有缺陷）"
	// whyMatch：认 Claude Code 或模型写的文字，中英两种写法都认，不显示。
	whyMatch = "认 Claude Code 或模型写的文字的正则（中英两种写法都认），不是给人看的"
	// whyPanic：编解码自己的条目失败时 panic，只在程序有缺陷时出现。
	whyPanic = literalcheck.WhyInner + "（panic）"
	// whyHostInner：托管标识与工作目录由核心自己生成，托管进程的应答不合协议，都只在程序有缺陷时出现。
	whyHostInner = literalcheck.WhyInner + "（托管标识、工作目录由核心生成，或托管进程应答不合协议）"
	// whyHostStderr：写进托管进程的报错文件（运行日志），启动失败时作为原文附在提示后面。
	whyHostStderr = "写进托管进程的报错文件（运行日志），启动失败时作为原文附在提示后面"
	// whyNoWorkDir：对话里换成按语言说的 noticeNoWorkDir（helper/conv 的 startFailedNotice），原文只进报错文件。
	whyNoWorkDir = "对话里换成按语言说的 noticeNoWorkDir（helper/conv 的 startFailedNotice），原文只进托管进程的报错文件"
)

var literalExceptions = []literalcheck.Exception{
	{"conv/agent_tree.go", "缺 key", whyBadRequest},
	{"conv/agent_tree.go", "缺 node_id 或 message_id", whyBadRequest},
	{"conv/commands.go", "记下斜杠命令：", literalcheck.WhyLog},
	{"conv/fork.go", "条目编不成 JSON：%v", whyPanic},
	{"conv/fork.go", "条目解不回来：%v", whyPanic},
	{"conv/fork.go", `^(?:分支|Branch)(?: \d+)? · `, whyMatch},
	{"conv/fork.go", "缺 as", whyBadRequest},
	{"conv/fork.go", "这条连接已经有叫 ", whyBadRequest},
	{"conv/fork.go", " 的对话", whyBadRequest},
	{"conv/manager.go", "缺 conv", whyBadRequest},
	{"conv/manager.go", "不认识的方法 ", whyBadRequest},
	{"conv/manager.go", "这条连接已经有叫 ", whyBadRequest},
	{"conv/manager.go", " 的对话", whyBadRequest},
	{"conv/peer.go", "跨对话消息确认只支持放行、始终放行或丢弃", whyBadRequest},
	{"conv/peer.go", "消息内容不能为空", whyPeerChecked},
	{"conv/peer.go", "不能向当前对话自身发送跨对话消息", whyPeerChecked},
	{"conv/peer.go", "缺目标会话号", whyPeerChecked},
	{"conv/subagent.go", "缺 tool_use_id", whyBadRequest},
	{"conv/swarm.go", "缺 beforeSeq", whyBadRequest},
	{"conv/taskoutput.go", "缺 task", whyBadRequest},
	{"conv/tooldetail.go", "缺 step_id 或 prompt_id", whyBadRequest},
	{"prompt/elicit.go", "这个请求不是 MCP 表单，不能这样回应", whyBadRequest},
	{"prompt/elicit.go", "认不出的回应 %q", whyBadRequest},
	{"prompt/option_display.go", `(?i)^\s*[(\x{FF08}]\s*(?:Recommended|推荐)\s*[)\x{FF09}]\s*`, whyMatch},
	{"prompt/reply.go", "这个请求不是工具确认，不能这样回应", whyBadRequest},
	{"prompt/reply.go", "认不出的回应 %q", whyBadRequest},
	{"prompt/reply.go", "批准计划要带 mode", whyBadRequest},
	{"host/client.go", "托管标识无效：", whyHostInner},
	{"host/client.go", "未返回快照", whyHostInner},
	{"host/client.go", "未返回元信息", whyHostInner},
	{"host/daemon.go", "托管标识无效：", whyHostInner},
	{"host/daemon.go", "缺少工作目录", whyHostInner},
	{"host/daemon.go", "zeta: 托管标识无效", whyHostStderr},
	{"host/daemon.go", "zeta: 启动托管进程失败: %v\n", whyHostStderr},
	{"host/proc.go", "进不去工作目录", whyNoWorkDir},
	{"host/proc.go", "不是目录", whyNoWorkDir},
	{"host/stderr.go", "# zeta: %s 退出码 %d，%s\n", whyHostStderr},
	{"transcript/secret.go", "填的是密码框，内容不显示", whyMatch},
	{"transcript/secret.go", `(?i)密码|口令|password|passwd|passcode|\bpwd\b|_pwd|pwd_|pin_?code|\bcvv\b`, whyMatch},
}

func TestNoHanLiteralsOutsideTheCatalog(t *testing.T) {
	literalcheck.Check(t, "..", scanned, literalExceptions)
}
