package com.dzshzx.zeta.ui.chat

import org.junit.Assert.assertEquals
import org.junit.Test

/** 纯 JVM 单元测试：验证折叠工作组思考单行预览提取函数 [thinkingPreviewLine] 的格式剥离与行/句回退策略。 */
class ThinkingPreviewLineTest {
    @Test
    fun blankAndStructuralOnlyInputReturnsEmpty() {
        assertEquals("", thinkingPreviewLine(""))
        assertEquals("", thinkingPreviewLine("   \n\t  "))
        assertEquals("", thinkingPreviewLine("```kotlin\n```"))
        assertEquals("", thinkingPreviewLine("~~~\n---\n***\n___\n- - -\n| --- | :--- |"))
        assertEquals("", thinkingPreviewLine("> ---\n# \n- \n* \n+ \n1. \n1) \n**  **"))
    }

    @Test
    fun stripsMarkdownBlockPrefixesAndInlineFormatting() {
        assertEquals(
            "检查 QueueStrip.kt 和 ChatItems.kt 里的 wait_mode 字段",
            thinkingPreviewLine(
                "> ### **检查** `[QueueStrip.kt](file:///a)` 和 __ChatItems.kt__ 里的 `wait_mode` 字段",
            ),
        )
        assertEquals(
            "查看流程图确认节点状态",
            thinkingPreviewLine("1. 查看![流程图](https://example.com/flow.png)确认节点状态"),
        )
        assertEquals(
            "先检查配置项， 再核对默认选项",
            thinkingPreviewLine("  1) 先检查配置项，  再核对默认选项"),
        )
        assertEquals(
            "处理 + 号列表前缀与引用嵌套",
            thinkingPreviewLine("> > + 处理 + 号列表前缀与引用嵌套"),
        )
        assertEquals(
            "保留无序列表中的普通文本内容",
            thinkingPreviewLine("- 保留无序列表中的普通文本内容"),
        )
        assertEquals(
            "保留星号列表中的普通文本内容",
            thinkingPreviewLine("* 保留星号列表中的普通文本内容"),
        )
        assertEquals(
            "保留加号列表中的普通文本内容",
            thinkingPreviewLine("+ 保留加号列表中的普通文本内容"),
        )
        assertEquals(
            "加粗列表项",
            thinkingPreviewLine("- **加粗列表项**"),
        )
    }

    @Test
    fun skipsCodeFenceAndDividerLines() {
        val md =
            """
            首先确认 SettingsBackupCore 的规范化行为是否覆盖全部三种模式
            ---
            ```kotlin
            val mode = BusySendModes.AFTER_STEP
            ```
            ~~~
            """
                .trimIndent()
        assertEquals(
            "val mode = BusySendModes.AFTER_STEP",
            thinkingPreviewLine(md),
        )

        val endedWithFence =
            """
            检查 SettingsBackupCore 的规范化行为是否覆盖旧别名
            ```
            """
                .trimIndent()
        assertEquals("检查 SettingsBackupCore 的规范化行为是否覆盖旧别名", thinkingPreviewLine(endedWithFence))
    }

    @Test
    fun picksPreviousLineWhenLastLineIsTooShort() {
        val shortLastLine =
            """
            先检查 SettingsScreen 里的下拉框选项顺序是否正确
            再看一眼
            """
                .trimIndent()
        assertEquals(
            "先检查 SettingsScreen 里的下拉框选项顺序是否正确",
            thinkingPreviewLine(shortLastLine),
        )

        // 恰好 12 个 Unicode 码点时直接取最后一行
        val exact12 =
            """
            上一行完整的思考过程描述
            刚好十二个字符的一行内容
            """
                .trimIndent()
        assertEquals("刚好十二个字符的一行内容", thinkingPreviewLine(exact12))

        // 含 emoji 代理对按码点数计算：11 个码点（< 12）回退上一行
        val emoji11 =
            """
            上一行已经写清楚了接下来的步骤
            🔍1234567890
            """
                .trimIndent()
        assertEquals("上一行已经写清楚了接下来的步骤", thinkingPreviewLine(emoji11))

        // 只有一行时即使不足 12 码点也直接返回该行
        assertEquals("先看文件", thinkingPreviewLine("先看文件"))
    }

    @Test
    fun splitsSentencesAndAvoidsBreakingFilenamesOrNumbers() {
        // 中文句号/叹号/问号切分，末句不足 16 码点时回退上一句
        assertEquals(
            "先核对 BusySendModes 的三种常量与默认导出格式。",
            thinkingPreviewLine("先核对 BusySendModes 的三种常量与默认导出格式。接下来看测试"),
        )
        assertEquals(
            "这一步必须保持单行截断不换行！",
            thinkingPreviewLine("这一步必须保持单行截断不换行！再试试"),
        )
        assertEquals(
            "为什么这里需要处理 can_cancel？",
            thinkingPreviewLine("为什么这里需要处理 can_cancel？因为"),
        )

        // 末句达到 16 码点后切换到新句
        assertEquals(
            "接下来开始补充对应的单元测试与截图用例。",
            thinkingPreviewLine("先核对模型。接下来开始补充对应的单元测试与截图用例。"),
        )

        // 英文 . / ! / ? 仅在后跟空白时分句，不误拆文件名、版本号或 !important
        assertEquals(
            "Inspect ChatItems.kt and v1.2 for !important rules.",
            thinkingPreviewLine("Inspect ChatItems.kt and v1.2 for !important rules. Short"),
        )
        assertEquals(
            "Check QueueStrip.kt next and verify the layout",
            thinkingPreviewLine(
                "First sentence here. Check QueueStrip.kt next and verify the layout",
            ),
        )
    }
}
