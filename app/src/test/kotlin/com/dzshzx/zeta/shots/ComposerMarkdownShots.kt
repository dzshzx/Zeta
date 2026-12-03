package com.dzshzx.zeta.shots

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.requestFocus
import org.junit.Test

/** 输入框里的 Markdown 显示样式：标记符调淡，内容按加粗、斜体、代码等显示。 */
class ComposerMarkdownShots : ShotTest() {
    @Test
    fun inline() =
        shootComposer(
            "composer-markdown-inline",
            TextFieldState(
                "## 改一下登录页\n帮我把 **超时时间** 改成 *30 秒*，不要动 `retry_count`\n" +
                    "- 旧逻辑 ~~每次重连~~ 删掉\n> 参考上周的讨论",
            ),
        )

    @Test
    fun codeBlock() =
        shootComposer(
            "composer-markdown-code",
            TextFieldState("这段为什么报错：\n```go\nfunc main() {\n    fmt.Println(x)\n}\n```"),
        )

    /** 行内代码的底块：上下两行都有代码时各是一块、不连成一片；字多得输入框滚到了底，底块跟着字走。 */
    @Test
    fun inlineCodeScrolled() =
        shootComposer(
            "composer-markdown-inline-scrolled",
            TextFieldState(
                "先看这几处：\n" +
                    (1..5).joinToString("\n") { "第 $it 处在 `src/page$it.kt`" } +
                    "\n`./gradlew` 换成 `tools/gradle`\n`README.md` 和 `CLAUDE.md` 都改",
            ),
            prepare = {
                onNode(hasSetTextAction()).requestFocus()
                waitForIdle()
            },
        )
}
