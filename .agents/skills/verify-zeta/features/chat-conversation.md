# Chat conversation and work steps

Chat conversation lets a user start a blank conversation on a connected remote host, send a prompt, watch the assistant reply with collapsible thinking and tool steps, search inside the conversation, and verify that the turn persisted on the host.

## Sub-features

- `chat-new` opens a blank conversation ready for input on the active host.
- `chat-send-reply` submits a user prompt and renders the assistant's streamed response.
- `chat-steps-toggle` expands and collapses the work-timeline group (`>= 2` steps) to inspect thinking and tool details.
- `chat-find` opens the in-conversation search bar on a non-empty conversation, verifies query match count, and closes cleanly.
- `chat-host-persist` persists the completed turn record (`turn_result`) in the remote host's managed log.

## How to get to it (user POV)

- Launch Zeta with a connected remote host to land directly on the blank chat workspace (`开始新对话`; without a usable host, Zeta shows `连接远程设备` / disconnected states instead).
- Tap the top-right `更多` menu and choose `新对话`.
- Open the left `历史对话` drawer and tap `新对话`.
- Share or open content from another Android app into Zeta (`ACTION_SEND`, `ACTION_SEND_MULTIPLE`, `ACTION_VIEW`).
- Press hardware keyboard shortcuts `Ctrl/Meta+N` (new chat) or `Ctrl/Meta+F` (in-conversation find on a non-empty chat).

## Driving it with verify-zeta

Preconditions:

- Session launched with `.agents/skills/verify-zeta/scripts/verify-zeta.sh launch` and `.agents/skills/verify-zeta/scripts/verify-zeta.sh doctor` exits `0`.
- Baseline default 2-turn `fake-agy` scenario is active (`verify-zeta.sh reset`).

- **Blank chat entry.** Start from a clean chat and capture the empty state. Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh reset` and `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture chat-empty "^开始新对话$" "^历史对话$"`. Both screenshot and semantic JSON show the greeting `开始新对话` and the `历史对话` drawer button.
- **Send first turn.** Mark the turn baseline and send a prompt. Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh mark-turn` and `.agents/skills/verify-zeta/scripts/verify-zeta.sh send "检查 demo/route.go 阈值分流"`. The composer clears and the prompt appears as a user message.
- **Verify host-side persistence.** Wait for the remote host's managed log to finish turn 1. Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-turn 1 30`. Exit code `0` prints `LOG=.../out.jsonl` and a JSON `RESULT=` line containing `"kind":"turn_result"`.
- **Confirm rendered reply.** Wait for the streamed answer and capture the completed turn. Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "Verification reply from fake-agy" 20` and `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture chat-reply "Verification reply from fake-agy" "思考 1 次 · 调用 1 个工具"`. The reply text and collapsed multi-step summary row are visible.
- **Expand and collapse work steps.** Tap the collapsed summary row (`思考.*调用`) to reveal thinking and edit details, capture it, then tap the summary row again to collapse. Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "思考.*调用" 1`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "编辑 route\.go" 10`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture chat-steps-expanded "思考已完成" "编辑 route\.go"`, and `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "思考.*调用" 0`. The timeline expands to show `思考已完成` and `编辑 route.go`, then collapses back cleanly.
- **In-conversation search.** On this non-empty conversation, open `更多` → `在对话中查找`, type an ASCII query, verify both the find bar and match count (`1/1`), and close. Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^更多$" 0`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^在对话中查找$" 5`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^在对话中查找$" 0`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^关闭查找$" 10`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh text "Verification"`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^1/1$" 5`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh capture chat-find-active "^关闭查找$" "^1/1$"`, and `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^关闭查找$" 0`. The find bar matches `Verification` (`1/1`) and dismisses back to the conversation.
- **New chat from More menu.** Open `更多` and tap `新对话`. Run `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^更多$" 0`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^新对话$" 5`, `.agents/skills/verify-zeta/scripts/verify-zeta.sh tap-node "^新对话$" 0`, and `.agents/skills/verify-zeta/scripts/verify-zeta.sh wait-node "^开始新对话$" 15`. The screen returns to an empty chat without deleting the first conversation.

## Gotchas

- `verify-zeta.sh text` uses Android `input text`, which drops non-ASCII characters; always use `verify-zeta.sh send` or `share` for Chinese text.
- `在对话中查找` is disabled on an empty chat and searches user prompts and non-streaming answers/thoughts (not tool outputs); send at least one completed turn before opening find.
- `选择目标对话` pops up on `share` when the current conversation is non-empty **or** when another parked background conversation is still active; `verify-zeta.sh send` automatically taps `继续当前对话`.
- Waiting only for UI text does not prove host persistence; always pair `capture` with `wait-turn` so the remote `out.jsonl` side effect is verified.
- While a turn is running (`busy`), the right action button becomes `停止` only when the composer is empty with no attachments (`!canSend`); do not double-tap the action slot after clearing the composer or you will interrupt the turn.
- Edit tool steps render localized titles (`编辑 route.go`), not raw JSON `title` strings, and a work group collapses to `思考 N 次 · 调用 M 个工具` only when it contains `>= 2` steps.
