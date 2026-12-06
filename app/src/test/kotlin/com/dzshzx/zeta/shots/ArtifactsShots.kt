package com.dzshzx.zeta.shots

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasScrollToKeyAction
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToKey
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.ArtifactContent
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ArtifactDocumentPage
import com.dzshzx.zeta.ui.chat.ArtifactsPage
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Test
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled

/** 对话产物：聊天页「更多」菜单里的入口、产物页（一排大图、带正文预览的文档卡片、不能预览的文件）、点开一份 Markdown 和一份文字产物。 */
class ArtifactsShots : ShotTest() {
    private fun image(name: String, size: Long) =
        ArtifactInfo(
            name,
            updatedAt = STAMP,
            size = size,
            kind = ArtifactKind.IMAGE,
            group = ArtifactGroup.IMAGE,
        )

    private val artifacts =
        listOf(
            image("mockup_android.png", 368_771),
            image("mockup_android_v2.png", 402_118),
            image("mockup_windows.png", 512_904),
            ArtifactInfo(
                "implementation_plan.md",
                summary = "产物页改成整页列表：图片排缩略图，文档点开按 Markdown 显示。",
                updatedAt = STAMP,
                size = 6_420,
                kind = ArtifactKind.MARKDOWN,
                group = ArtifactGroup.DOCUMENT,
                preview = PLAN.lineSequence().take(14).joinToString("\n"),
            ),
            ArtifactInfo(
                "task.md",
                summary = "任务清单",
                updatedAt = STAMP,
                size = 1_180,
                kind = ArtifactKind.MARKDOWN,
                group = ArtifactGroup.DOCUMENT,
                preview = TASKS,
            ),
            ArtifactInfo(
                "build.log",
                updatedAt = STAMP,
                size = 48_300,
                kind = ArtifactKind.TEXT,
                group = ArtifactGroup.DOCUMENT,
                preview = LOG.lineSequence().take(14).joinToString("\n"),
            ),
            ArtifactInfo(
                "trace.perfetto",
                updatedAt = STAMP,
                size = 2_310_000,
                kind = ArtifactKind.BINARY,
            ),
        )

    /** 截图测试里没有会话记录可取图：图片产物换成手边就有数据的图。 */
    private val pictures =
        mapOf(
            "mockup_android.png" to picture(720, 1560, 0xFF3D7BF7.toInt(), "A"),
            "mockup_android_v2.png" to picture(720, 1560, 0xFFF08A24.toInt(), "B"),
            "mockup_windows.png" to picture(1600, 1000, 0xFF2EAD6B.toInt(), "C"),
        )

    private fun picture(width: Int, height: Int, color: Int, label: String) =
        InlineImage(
            "artifact-$label",
            testPicture(width, height, color, label).substringAfter("base64,"),
        )

    private fun read(name: String): ArtifactContent? =
        when (name) {
            "implementation_plan.md" ->
                ArtifactContent(name, content = PLAN, size = 6_420, kind = ArtifactKind.MARKDOWN)
            "build.log" ->
                ArtifactContent(name, content = LOG, size = 48_300, kind = ArtifactKind.TEXT)
            else -> null
        }

    private fun page(): @androidx.compose.runtime.Composable () -> Unit = {
        ArtifactsPage(
            artifacts = artifacts,
            read = ::read,
            onBack = {},
            imageOf = { pictures[it.name] },
        )
    }

    @Test
    fun list() {
        shoot("artifacts-list", prepare = { awaitImages() }, content = page())
    }

    /** 页面末尾：文字产物的卡片和不能预览的文件那排小标签。两个列表（整页、那排图）都能按键滚，整页的在前。 */
    @Test
    fun listEnd() {
        shoot(
            "artifacts-list-end",
            prepare = {
                awaitImages()
                onAllNodes(hasScrollToKeyAction()).onFirst().performScrollToKey("others")
            },
            content = page(),
        )
    }

    @Test
    fun markdown() {
        val doc = artifacts.first { it.name == "implementation_plan.md" }
        shoot("artifacts-markdown") {
            CompositionLocalProvider(LocalSquircleEnabled provides false) {
                ArtifactDocumentPage(doc, ::read, onBack = {})
            }
        }
    }

    @Test
    fun markdownMenu() {
        val doc = artifacts.first { it.name == "implementation_plan.md" }
        shoot(
            "artifacts-markdown-menu",
            prepare = {
                tapNode(onNodeWithContentDescription(Strings.componentsMore()))
            },
        ) {
            CompositionLocalProvider(LocalSquircleEnabled provides false) {
                ArtifactDocumentPage(doc, ::read, onBack = {})
            }
        }
    }

    @Test
    fun markdownWrap() {
        val doc = artifacts.first { it.name == "implementation_plan.md" }
        shoot(
            "artifacts-markdown-wrap",
            prepare = {
                tapNode(onNodeWithContentDescription(Strings.componentsMore()))
                tap(Strings.markdownWrapLines())
            },
        ) {
            CompositionLocalProvider(LocalSquircleEnabled provides false) {
                ArtifactDocumentPage(doc, ::read, onBack = {})
            }
        }
    }

    @Test
    fun text() {
        val doc = artifacts.first { it.name == "build.log" }
        shoot("artifacts-text") { ArtifactDocumentPage(doc, ::read, onBack = {}) }
    }

    @Test
    fun menuEntry() {
        val runtime =
            Fixtures.readyRuntime(app).apply {
                showChat(
                    "产物页示意图",
                    listOf(
                        UserItem("u1", "给产物页出两版示意图"),
                        AnswerItem("a1", "两版都画好了，放在对话产物里。", streaming = false),
                    ),
                )
                conversations.current.core {
                    it.copy(harness = Harnesses.AGY, artifacts = artifacts)
                }
            }
        shoot(
            "artifacts-menu-entry",
            prepare = { onNodeWithContentDescription(Strings.componentsMore()).performClick() },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    private companion object {
        const val STAMP = "2026-11-29T05:10:45.720942077Z"

        val PLAN =
            """
            # 产物页改版

            产物入口收进聊天页右上角的菜单，点开是一整页，正文始终按页面宽度自动折行。

            ## 要改的地方

            1. 图片排成一排大图，点开全屏看
            2. 文档点开按 **Markdown** 显示
            3. 认不出的文件只列名字

            ## 验收

            | 情形 | 期望 |
            | --- | --- |
            | 四张图片 | 都能看到缩略图 |
            | 长文档 | 滚动不卡 |

            ```kotlin
            fun kindOf(name: String): String = "artifact-preview-long-code-line-for-wrap-toggle:" + name
            ```
            """
                .trimIndent()

        val TASKS =
            """
            # 任务

            - [x] 核心按内容认产物的种类
            - [x] 手机版产物页
            - [ ] 桌面版产物页
            """
                .trimIndent()

        val LOG =
            (1..80).joinToString("\n") { line ->
                "%02d:%02d:%02d  compile step %d".format(9, line / 60, line % 60, line)
            }
    }
}
