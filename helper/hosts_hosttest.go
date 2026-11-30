//go:build hosttest

package main

// 只给 helper/hosttest 用（它的 TestMain 带 -tags hosttest 编 zeta-helper）：从外面对照 zeta_host.sh 看核心眼里的托管进程，
// 一行一个 conv.Hosted；live 是会话列表的 live、external 标记（sessionMarks），一行一个在跑的会话 {session, external}，只读。
// 正式构建里没有这两个子命令；hosttest 不再这样编时删掉这个文件。
func init() {
	noArgCommands["hosts"] = func(e *env, o *emitter) error {
		for _, h := range hostedProcesses(e) {
			o.out(h)
		}
		return nil
	}
	noArgCommands["live"] = func(e *env, o *emitter) error {
		marks := e.sessionMarks()
		for id := range marks.live {
			o.out(obj{"session": id, "external": marks.external[id]})
		}
		return nil
	}
}
