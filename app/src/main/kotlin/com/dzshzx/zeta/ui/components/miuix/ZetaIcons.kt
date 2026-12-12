package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.PathBuilder
import androidx.compose.ui.graphics.vector.PathNode
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.graphics.vector.group
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Harnesses
import kotlin.math.cos
import kotlin.math.sin

/**
 * Miuix 没有的图标，照它的画法自己画，和 Miuix 图标放在一起粗细、大小一致。规格只写在这里：
 * - 24×24 的画布，图形落在 2–22 之内（四周留 2，算描边中线，不算线宽）；`ZetaIconsTest` 逐个核对。
 * - 描边默认用 [line]（线宽 1.7，圆头圆角；工具标识等个别图形可按需指定线宽），实心部分用 [solid]；圆角按部件大小取，大框 2.5–3.5，小部件可以更小。
 * - 工具标识（[HarnessClaude]、[HarnessAgy]、[HarnessCodex]）与 Windows
 *   `windows/internal/ui/widget/icons/harness-*.svg` 保持同一套 24×24 路径。
 * - 路径用 SVG 的写法。颜色由 Icon 的 tint 决定；淡的部分（刻度表没亮的格）用半透明，tint 以后仍是淡的。 新图标写成 `val 名字 by lazy { icon { …
 *   } }`，`ZetaIconsTest` 按反射列出来，不用登记。
 */
object ZetaIcons {
    val Ultra by lazy {
        icon {
            line(
                "M15 19v-1.2c0-2.7-2.9-4.3-6.5-4.3S2 15.1 2 17.8V19 M12 7.5a3.5 3.5 0 1 1-7 0a3.5 3.5 0 1 1 7 0 M15 4.3a3.4 3.4 0 0 1 0 6.5 M17 13.7c2.9.4 5 2 5 4.1V19",
            )
        }
    }
    val Persistent by lazy {
        icon {
            line(
                "M12 12C9.8 9.1 8.4 7 6.2 7C3.7 7 2 9.1 2 12C2 14.9 3.7 17 6.2 17C10.4 17 13.6 7 17.8 7C20.3 7 22 9.1 22 12C22 14.9 20.3 17 17.8 17C15.6 17 14.2 14.9 12 12Z",
                2f,
            )
        }
    }

    /** 品牌标 ζ：和启动图标、通知小图标（app 的 res/drawable/ic_stat_zeta.xml）同一笔，线比别的图标粗。 */
    val Brand: ImageVector by lazy {
        icon {
            addPath(
                addPathNodes(
                    "M7.1,2.78 L16.1,2.78 C10.7,5.48 7.64,8.9 7.64,12.5 C7.64,15.38 9.8,16.82 13.04,16.82 " +
                        "C15.56,16.82 16.82,18.08 16.39,19.56 C16.03,20.78 14.52,21.43 12.65,21",
                ),
                stroke = SolidColor(Color.Black),
                strokeLineWidth = 2.3f,
                strokeLineCap = StrokeCap.Round,
                strokeLineJoin = StrokeJoin.Round,
            )
        }
    }

    /** 向上的箭头：发送、上移。 */
    val ArrowUp: ImageVector by lazy {
        icon {
            line("M12 21.15V2.85M5 9.85l7-7 7 7")
        }
    }

    /** 向下的箭头：下移、回到底部。 */
    val ArrowDown: ImageVector by lazy {
        icon {
            line("M12 2.85v18.3M5 14.15l7 7 7-7")
        }
    }

    /** 向下的折角：展开、下一个。 */
    val ChevronDown: ImageVector by lazy {
        icon {
            line("M3.5 7.75 12 16.25 20.5 7.75")
        }
    }

    /** 向上的折角：收起、上一个。 */
    val ChevronUp: ImageVector by lazy {
        icon {
            line("M3.5 16.25 12 7.75 20.5 16.25")
        }
    }

    /** 实心圆角方块：停止。 */
    val Stop: ImageVector by lazy {
        icon {
            solid(
                "M7.5 4h9A3.5 3.5 0 0 1 20 7.5v9a3.5 3.5 0 0 1-3.5 3.5h-9A3.5 3.5 0 0 1 4 16.5v-9A3.5 3.5 0 0 1 7.5 4Z",
            )
        }
    }

    /** 回形针：附加文件。 */
    val Paperclip: ImageVector by lazy {
        icon {
            line(
                "M20.3 11.4 12.3 19.4a5.3 5.3 0 0 1-7.5-7.5L12.9 3.8a3.55 3.55 0 0 1 5.02 5.02L9.9 16.85a1.8 1.8 0 0 1-2.55-2.55L14.7 7",
            )
        }
    }

    /** 相机：拍照。 */
    val Camera: ImageVector by lazy {
        icon {
            line(
                "M5.85 6.75H7.6L8.75 4.9a1.7 1.7 0 0 1 1.45-.8h3.6a1.7 1.7 0 0 1 1.45.8L16.4 6.75h1.75a3 3 0 0 1 3 3v7.15a3 3 0 0 1-3 3H5.85a3 3 0 0 1-3-3V9.75a3 3 0 0 1 3-3ZM12 9.75a3.35 3.35 0 1 0 0 6.7a3.35 3.35 0 1 0 0-6.7Z",
            )
        }
    }

    /** 归档。 */
    val Archive: ImageVector by lazy {
        icon {
            line(
                "M4.6 3.35h14.8a1.75 1.75 0 0 1 1.75 1.75v1.6a1.75 1.75 0 0 1-1.75 1.75H4.6A1.75 1.75 0 0 1 2.85 6.7V5.1A1.75 1.75 0 0 1 4.6 3.35ZM4.35 8.45v9.2a3 3 0 0 0 3 3h9.3a3 3 0 0 0 3-3v-9.2M12 11.5v5.5M9.5 14.5 12 17l2.5-2.5",
            )
        }
    }

    /** 取消归档。 */
    val Unarchive: ImageVector by lazy {
        icon {
            line(
                "M4.6 3.35h14.8a1.75 1.75 0 0 1 1.75 1.75v1.6a1.75 1.75 0 0 1-1.75 1.75H4.6A1.75 1.75 0 0 1 2.85 6.7V5.1A1.75 1.75 0 0 1 4.6 3.35ZM4.35 8.45v9.2a3 3 0 0 0 3 3h9.3a3 3 0 0 0 3-3v-9.2M12 17v-5.5M9.5 14 12 11.5l2.5 2.5",
            )
        }
    }

    /** 星光：技能。 */
    val Sparkle: ImageVector by lazy {
        icon {
            line(
                "M10.2 6 Q11.57 12.23 17.8 13.6 Q11.57 14.97 10.2 21.2 Q8.83 14.97 2.6 13.6 Q8.83 12.23 10.2 6Z",
            )
            line(
                "M18.2 2.6 Q18.74 5.06 21.2 5.6 Q18.74 6.14 18.2 8.6 Q17.66 6.14 15.2 5.6 Q17.66 5.06 18.2 2.6Z",
            )
        }
    }

    /** 闪电：立即插话。 */
    val Bolt: ImageVector by lazy {
        icon {
            line("M13.6 2.85 5.2 13.4h6.4l-1.2 7.75 8.4-10.55h-6.4l1.2-7.75Z")
        }
    }

    /** 划掉的图片：图片无法显示。 */
    val ImageOff: ImageVector by lazy {
        icon {
            line(
                "M20.9 17.3V7.35a3.5 3.5 0 0 0-3.5-3.5H7.2M3.6 5.2A3.5 3.5 0 0 0 3.1 7.35v9.3a3.5 3.5 0 0 0 3.5 3.5h11.1M3.2 15.6l4.2-4.2 4 4M3.35 3.35l17.3 17.3",
            )
        }
    }

    /** 扳手：没有专门图标的工具。 */
    val Wrench: ImageVector by lazy {
        icon {
            // 先竖着画（头朝上、开口朝上），再转 45° 让头朝右上
            group(rotate = 45f, pivotX = 12f, pivotY = 12f) {
                line(
                    "M9.9 12.69V19.9A2.1 2.1 0 0 0 14.1 19.9V12.69A5.6 5.6 0 0 0 13.7 2.16V5.7A1.7 1.7 0 0 1 10.3 5.7V2.16A5.6 5.6 0 0 0 9.9 12.69Z",
                )
            }
        }
    }

    /** 分支：从这里分到新对话。 */
    val Branch: ImageVector by lazy {
        icon {
            line("M6.6 8.2v7.6M17.4 9.5c0 4.1-3.3 5.9-8.3 7.6")
            line(
                "M6.6 3.05a2.55 2.55 0 1 0 0 5.1 2.55 2.55 0 1 0 0-5.1ZM6.6 15.85a2.55 2.55 0 1 0 0 5.1 2.55 2.55 0 1 0 0-5.1ZM17.4 4.35a2.55 2.55 0 1 0 0 5.1 2.55 2.55 0 1 0 0-5.1Z",
            )
        }
    }

    /** 拼图：MCP 工具。 */
    val Puzzle: ImageVector by lazy {
        icon {
            line(
                "M5.35 6.75H8.4A2.3 2.3 0 1 1 11.7 6.75H14.75A2.5 2.5 0 0 1 17.25 9.25V12.3A2.3 2.3 0 1 1 17.25 15.6V18.65A2.5 2.5 0 0 1 14.75 21.15H5.35A2.5 2.5 0 0 1 2.85 18.65V9.25A2.5 2.5 0 0 1 5.35 6.75Z",
            )
        }
    }

    /** 打开的文件夹：上级目录、看项目。 */
    val FolderOpen: ImageVector by lazy {
        icon {
            line(
                "M3.4 18.6V6.6a2.75 2.75 0 0 1 2.75-2.75h2.7a1.7 1.7 0 0 1 1.27.57l1.3 1.48h5.7a2.75 2.75 0 0 1 2.75 2.75v1.2M3.4 18.6l2.3-6.7a2.3 2.3 0 0 1 2.17-1.55H20a1.3 1.3 0 0 1 1.23 1.72l-2.2 6.4a2.75 2.75 0 0 1-2.6 1.86H5.1a1.7 1.7 0 0 1-1.7-1.73Z",
            )
        }
    }

    /** 带星的文件夹：工作目录。 */
    val FolderStar: ImageVector by lazy {
        icon {
            line(
                "M2.85 7.1a3 3 0 0 1 3-3h3.1a1.8 1.8 0 0 1 1.35.6l1.4 1.6h6.45a3 3 0 0 1 3 3v7.6a3 3 0 0 1-3 3H5.85a3 3 0 0 1-3-3Z",
            )
            line(
                "M12 9.4 L13.03 11.88 L15.71 12.09 L13.66 13.84 L14.29 16.46 L12 15.05 L9.71 16.46 L10.34 13.84 L8.29 12.09 L10.97 11.88Z",
            )
        }
    }

    /** 带向上箭头的文件夹：远程目录选择器的上级目录。 */
    val FolderUp: ImageVector by lazy {
        icon {
            line(
                "M2.85 7.1a3 3 0 0 1 3-3h3.1a1.8 1.8 0 0 1 1.35.6l1.4 1.6h6.45a3 3 0 0 1 3 3v7.6a3 3 0 0 1-3 3H5.85a3 3 0 0 1-3-3Z",
            )
            line("M12 16.6V10.6M9.4 13.2 12 10.6l2.6 2.6")
        }
    }

    /** 地球：网页。 */
    val Globe: ImageVector by lazy {
        icon {
            line(
                "M12 2.85a9.15 9.15 0 1 0 0 18.3 9.15 9.15 0 1 0 0-18.3ZM12 2.85c-2.6 2.5-3.9 5.55-3.9 9.15s1.3 6.65 3.9 9.15M12 2.85c2.6 2.5 3.9 5.55 3.9 9.15s-1.3 6.65-3.9 9.15M2.85 12h18.3",
            )
        }
    }

    /** 灯泡：思考、提示。 */
    val Lightbulb: ImageVector by lazy {
        icon {
            line(
                "M9.1 16.6c0-1.5-.7-2.4-1.7-3.5A6.4 6.4 0 0 1 12 2.85a6.4 6.4 0 0 1 4.6 10.25c-1 1.1-1.7 2-1.7 3.5ZM9.3 18.85h5.4M10.4 21.15h3.2",
            )
        }
    }

    /** 断开的链接：失效的符号链接。 */
    val LinkOff: ImageVector by lazy {
        icon {
            line(
                "M10.6 6.2l1.7-1.7a4.45 4.45 0 0 1 6.3 6.3l-1.7 1.7M13.4 17.8l-1.7 1.7a4.45 4.45 0 0 1-6.3-6.3l1.7-1.7M3.35 3.35l17.3 17.3",
            )
        }
    }

    /** 在文字里查找：Grep、Glob。 */
    val SearchText: ImageVector by lazy {
        icon {
            line(
                "M2.85 5.2h18.3M2.85 11.2h5.6M2.85 17.2h4.6M15.3 9.9a4.4 4.4 0 1 0 0 8.8 4.4 4.4 0 1 0 0-8.8ZM18.5 17.5l2.65 2.65",
            )
        }
    }

    /** 带加号的气泡：新对话。 */
    val NewChat: ImageVector by lazy {
        icon {
            line(
                "M12 2.85c5.1 0 9.15 3.8 9.15 8.55S17.1 19.95 12 19.95c-1.25 0-2.45-.22-3.55-.63L3.3 20.8l1.35-4.2A8.2 8.2 0 0 1 2.85 11.4C2.85 6.65 6.9 2.85 12 2.85ZM12 7.6v7.6M8.2 11.4h7.6",
            )
        }
    }

    /** 门框加向外的箭头：结束对话（终端里的 /exit）。 */
    val Exit: ImageVector by lazy {
        icon {
            line(
                "M10 2.85H6.35a3.5 3.5 0 0 0-3.5 3.5v11.3a3.5 3.5 0 0 0 3.5 3.5H10M9.5 12h11.65M16.4 7.25 21.15 12l-4.75 4.75",
            )
        }
    }

    /** 加号：添加。Miuix 的加号线细，放在输入栏底栏上和别的图标粗细不一，底栏用这个。 */
    val Plus: ImageVector by lazy { icon { line("M12 4.5v15M4.5 12h15") } }

    /** 盾牌里一个 A：权限模式「自动判断」。 */
    val ShieldA: ImageVector by lazy { shield("M9 15.55 12 7.95 15 15.55M10.2 13.05h3.6") }

    /** 盾牌里一个 P：权限模式「计划模式」。 */
    val ShieldP: ImageVector by lazy { shield("M9.3 15.55V7.95h3.4a2.2 2.2 0 0 1 0 4.4H9.3") }

    /** 盾牌里一个 M：权限模式「逐项确认」。 */
    val ShieldM: ImageVector by lazy { shield("M8.6 15.55V7.95l3.4 4.55 3.4-4.55V15.55") }

    /** 盾牌里一个 E：权限模式「自动接受编辑」。 */
    val ShieldE: ImageVector by lazy { shield("M15 7.95H9.3V15.55H15M9.3 11.75h5.1") }

    /** 盾牌里一个感叹号：权限模式「完全放行」。 */
    val ShieldAlert: ImageVector by lazy { shield("M12 7.95v5M12 15.55v0.01") }

    /** 盾牌里一个对勾：权限健康。 */
    val ShieldCheck: ImageVector by lazy { shield("M8.7 12.45l2.3 2.3 4.3-4.5") }

    private fun shield(mark: String): ImageVector = icon {
        line(
            "M12 3.4 4.1 6.65c-0.2 2.2-0.2 4.3 0 6.1 0.5 4.4 3.6 7.4 7.9 8.95 4.3-1.55 7.4-4.55 7.9-8.95 0.2-1.8 0.2-3.9 0-6.1Z",
        )
        line(mark)
    }

    /** 手机：手机工具。 */
    val Phone: ImageVector by lazy {
        icon {
            line(
                "M8.85 2.85h6.3a3 3 0 0 1 3 3v12.3a3 3 0 0 1-3 3h-6.3a3 3 0 0 1-3-3V5.85a3 3 0 0 1 3-3ZM10.6 18h2.8",
            )
        }
    }

    /** 存储：存储空间与根目录。 */
    val Storage: ImageVector by lazy {
        icon {
            line(
                "M4 6.2a8 2.8 0 1 0 16 0a8 2.8 0 1 0 -16 0" +
                    "M4 6.2v11.6a8 2.8 0 0 0 16 0V6.2" +
                    "M4 12a8 2.8 0 0 0 16 0",
            )
        }
    }

    /** 上下滑动。 */
    val Swipe: ImageVector by lazy {
        icon {
            line(
                "M12 2.85v5.4M8.6 6.25 12 2.85l3.4 3.4M12 21.15v-5.4M8.6 17.75 12 21.15l3.4-3.4M12 9.6a2.4 2.4 0 1 0 0 4.8 2.4 2.4 0 1 0 0-4.8Z",
            )
        }
    }

    /** 点按。 */
    val Tap: ImageVector by lazy {
        icon {
            solid("M12 14.6m-2.6 0a2.6 2.6 0 1 0 5.2 0 2.6 2.6 0 1 0-5.2 0Z")
            line("M12 8.4a6.2 6.2 0 1 0 0 12.4 6.2 6.2 0 1 0 0-12.4Z")
            line("M4.4 9.1A8.6 8.6 0 0 1 19.6 9.1")
        }
    }

    /** 终端：执行命令。 */
    val Terminal: ImageVector by lazy {
        icon {
            line(
                "M5.85 3.85h12.3a3 3 0 0 1 3 3v10.3a3 3 0 0 1-3 3H5.85a3 3 0 0 1-3-3V6.85a3 3 0 0 1 3-3ZM7.2 9l3 3-3 3M12.6 15h4.4",
            )
        }
    }

    /** 服务器：远程主机。 */
    val Server: ImageVector by lazy {
        icon {
            line(
                "M5.85 3.35h12.3a3 3 0 0 1 3 3v1.3a3 3 0 0 1-3 3H5.85a3 3 0 0 1-3-3V6.35a3 3 0 0 1 3-3Z" +
                    "M5.85 13.35h12.3a3 3 0 0 1 3 3v1.3a3 3 0 0 1-3 3H5.85a3 3 0 0 1-3-3v-1.3a3 3 0 0 1 3-3Z",
            )
            solid(
                "M7.4 7m-1.1 0a1.1 1.1 0 1 0 2.2 0 1.1 1.1 0 1 0-2.2 0ZM7.4 17m-1.1 0a1.1 1.1 0 1 0 2.2 0 1.1 1.1 0 1 0-2.2 0Z",
            )
        }
    }

    /** 三角警告。 */
    val Warning: ImageVector by lazy {
        icon {
            line(
                "M10.3 4.1a1.95 1.95 0 0 1 3.4 0l7.15 12.6a1.95 1.95 0 0 1-1.7 2.9H4.85a1.95 1.95 0 0 1-1.7-2.9ZM12 9.2v4.3",
            )
            solid("M12 16.4m-1.1 0a1.1 1.1 0 1 0 2.2 0 1.1 1.1 0 1 0-2.2 0Z")
        }
    }

    /** 线条的房子：主目录（Miuix 的 Home 是实心的，和一排线条图标放不到一起）。 */
    val Home: ImageVector by lazy {
        icon {
            line(
                "M2.85 10.9 10.3 4.5a2.6 2.6 0 0 1 3.4 0l7.45 6.4M4.6 9.4v8.95a2.8 2.8 0 0 0 2.8 2.8h9.2a2.8 2.8 0 0 0 2.8-2.8V9.4M9.6 21.15v-4.4a2.4 2.4 0 0 1 4.8 0v4.4",
            )
        }
    }

    /** 钟面：定时任务。 */
    val Clock: ImageVector by lazy {
        icon {
            line("M12 2.85a9.15 9.15 0 1 0 0 18.3 9.15 9.15 0 1 0 0-18.3ZM12 7v5l3.3 2.2")
        }
    }

    /** 铃铛：通知。 */
    val Bell: ImageVector by lazy {
        icon {
            line(
                "M12 3.15a5.9 5.9 0 0 0-5.9 5.9v4.6L4.35 16.9h15.3l-1.75-3.25v-4.6A5.9 5.9 0 0 0 12 3.15ZM9.9 19.4q2.1 2.6 4.2 0",
            )
        }
    }

    /** 太阳：屏幕常亮、亮度。 */
    val Sun: ImageVector by lazy {
        icon {
            line(
                "M12 8.4a3.6 3.6 0 1 0 0 7.2 3.6 3.6 0 1 0 0-7.2ZM12 2.85v2.85M12 18.3v2.85M2.85 12h2.85M18.3 12h2.85" +
                    "M5.53 5.53l2.01 2.01M16.46 16.46l2.01 2.01M5.53 18.47l2.01-2.01M16.46 7.54l2.01-2.01",
            )
        }
    }

    /** 心电线：诊断。 */
    val Pulse: ImageVector by lazy {
        icon {
            line("M2.85 12.6h3.6l2.4-6.6 4.4 12.4 2.6-5.8h5.3")
        }
    }

    /** 工作流：一处分出三路。 */
    val Workflow: ImageVector by lazy {
        icon {
            line(
                "M8 12a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0ZM21 5.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0Z" +
                    "M21 12a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0ZM21 18.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0Z",
            )
            line("M8 12h8M8 12c5 0 3-6.5 8-6.5M8 12c5 0 3 6.5 8 6.5")
        }
    }

    // 协同队伍和成员身份的图标：路径取自 Lucide（许可见 core/about/ThirdParty.kt），线宽照这里的规格；桌面版是
    // windows/internal/ui/widget/icons/lucide-*.svg。

    /** 协同队伍（Lucide users-round）。 */
    val SwarmTeam: ImageVector by lazy {
        icon {
            line(
                "M18 21a8 8 0 0 0-16 0M15 8a5 5 0 1 1-10 0 5 5 0 1 1 10 0ZM22 20c0-3.37-2-6.5-4-8a5 5 0 0 0-.45-8.3",
            )
        }
    }

    /** 身份：协调（Lucide network）。 */
    val SwarmCoordinator: ImageVector by lazy {
        icon {
            line(
                "M17 16h4a1 1 0 0 1 1 1v4a1 1 0 0 1-1 1h-4a1 1 0 0 1-1-1v-4a1 1 0 0 1 1-1Z" +
                    "M3 16h4a1 1 0 0 1 1 1v4a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1v-4a1 1 0 0 1 1-1Z" +
                    "M10 2h4a1 1 0 0 1 1 1v4a1 1 0 0 1-1 1h-4a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1Z" +
                    "M5 16v-3a1 1 0 0 1 1-1h12a1 1 0 0 1 1 1v3M12 12V8",
            )
        }
    }

    /** 身份：实现（Lucide square-pen）。 */
    val SwarmBuild: ImageVector by lazy {
        icon {
            line(
                "M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7M18.375 2.625a1 1 0 0 1 3 3l-9.013 9.014" +
                    "a2 2 0 0 1-.853.505l-2.873.84a.5.5 0 0 1-.62-.62l.84-2.873a2 2 0 0 1 .506-.852z",
            )
        }
    }

    /** 身份：调研（Lucide telescope）。 */
    val SwarmResearch: ImageVector by lazy {
        icon {
            line(
                "m10.065 12.493-6.18 1.318a.934.934 0 0 1-1.108-.702l-.537-2.15a1.07 1.07 0 0 1 .691-1.265l13.504-4.44" +
                    "M13.56 11.747l4.332-.924M16 21l-3.105-6.21" +
                    "M16.485 5.94a2 2 0 0 1 1.455-2.425l1.09-.272a1 1 0 0 1 1.212.727l1.515 6.06a1 1 0 0 1-.727 1.213" +
                    "l-1.09.272a2 2 0 0 1-2.425-1.455zM6.158 8.633l1.114 4.456M8 21l3.105-6.21" +
                    "M14 13a2 2 0 1 1-4 0 2 2 0 1 1 4 0Z",
            )
        }
    }

    /** 身份：审查（Lucide clipboard-check）。 */
    val SwarmReview: ImageVector by lazy {
        icon {
            line(
                "M9 2h6a1 1 0 0 1 1 1v2a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1Z" +
                    "M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2M9 14l2 2 4-4",
            )
        }
    }

    /** 身份：运维（Lucide server）。 */
    val SwarmOps: ImageVector by lazy {
        icon {
            line(
                "M4 2h16a2 2 0 0 1 2 2v4a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2Z" +
                    "M4 14h16a2 2 0 0 1 2 2v4a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-4a2 2 0 0 1 2-2ZM6 6h.01M6 18h.01",
            )
        }
    }

    /** 身份：没有归进别的一类的普通成员（Lucide circle-user-round）。 */
    val SwarmMember: ImageVector by lazy {
        icon {
            line(
                "M17.925 20.056a6 6 0 0 0-11.851.001M16 11a4 4 0 1 1-8 0 4 4 0 1 1 8 0Z" +
                    "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0Z",
            )
        }
    }

    /** 没勾的复选框。 */
    val CheckboxBlank: ImageVector by lazy {
        icon {
            line(
                "M7.35 3.85h9.3a3.5 3.5 0 0 1 3.5 3.5v9.3a3.5 3.5 0 0 1-3.5 3.5h-9.3a3.5 3.5 0 0 1-3.5-3.5v-9.3a3.5 3.5 0 0 1 3.5-3.5Z",
            )
        }
    }

    /** Claude Code 工具标识。 */
    val HarnessClaude: ImageVector by lazy {
        icon {
            solid(
                "M7.81 2.60L8.64 2.70L8.93 2.99L12.10 9.81L12.73 3.96L13.02 3.28L13.46 2.94" +
                    "L14.05 3.09L14.39 3.57L13.46 9.22L17.41 4.79L18.33 4.69L18.87 5.47" +
                    "L18.67 6.45L16.19 9.66L15.51 10.88L20.67 10.00L21.30 10.34L21.11 11.17" +
                    "L15.02 12.68L20.43 13.02L21.40 14.00L21.35 14.29L20.23 14.73L14.92 13.51" +
                    "L19.35 17.80L19.40 18.19L19.16 18.48L18.92 18.43L14.92 15.26L17.07 18.67" +
                    "L17.02 19.84L16.58 19.99L15.99 19.79L12.97 15.12L12.78 15.51L12.29 20.96" +
                    "L11.56 21.40L11.03 21.01L10.83 20.28L11.95 14.58L7.96 19.55L7.37 19.99" +
                    "L6.79 19.74L6.98 18.96L10.83 13.90L5.86 17.11L4.89 17.21L4.60 16.92" +
                    "L4.79 16.14L10.05 12.97L10.00 12.73L9.52 12.68L3.28 12.44L2.60 11.85" +
                    "L2.99 11.32L10.10 11.81L4.16 7.47L4.06 6.64L4.40 6.25L5.38 6.20" +
                    "L9.71 9.52L10.00 9.47L7.13 4.45L6.93 3.53L7.47 2.75Z",
            )
        }
    }

    /** Antigravity 工具标识。 */
    val HarnessAgy: ImageVector by lazy {
        icon {
            solid(
                "M12 3.9C8.75 3.9 7.45 7.85 6.5 12.6C5.6 16.9 4.15 18.7 2.75 20" +
                    "C2.3 20.43 2.68 21 3.45 21C5.6 21 7.2 18 8.55 15.55" +
                    "C9.6 13.7 10.65 13 12 13C13.35 13 14.4 13.7 15.45 15.55" +
                    "C16.8 18 18.4 21 20.55 21C21.32 21 21.7 20.43 21.25 20" +
                    "C19.85 18.7 18.4 16.9 17.5 12.6C16.55 7.85 15.25 3.9 12 3.9Z",
            )
        }
    }

    /** Codex 工具标识。 */
    val HarnessCodex: ImageVector by lazy {
        icon {
            line(
                "M19.43 10.01C21.72 12.46 20.65 16.46 17.44 17.44" +
                    "C16.46 20.65 12.46 21.72 10.01 19.43" +
                    "C6.74 20.19 3.81 17.26 4.57 13.99" +
                    "C2.28 11.54 3.35 7.54 6.56 6.56" +
                    "C7.54 3.35 11.54 2.28 13.99 4.57" +
                    "C17.26 3.81 20.19 6.74 19.43 10.01Z",
                width = 1.95f,
            )
            line("M8.8 9.6L10.7 12L8.8 14.4", width = 1.95f)
            line("M12.8 14.4H15.8", width = 1.95f)
        }
    }

    /** 工具 [harness]（[Harnesses] 的工具名）的标识；认不出的工具名按默认工具画。 */
    fun harness(harness: String): ImageVector =
        when (Harnesses.normalize(harness)) {
            Harnesses.AGY -> HarnessAgy
            Harnesses.CODEX -> HarnessCodex
            else -> HarnessClaude
        }

    /** 自动折行：文本自动折行与取消折行切换。 */
    val WrapText: ImageVector by lazy {
        icon {
            line("M3.5 6h17")
            line("M3.5 12h13.5a3 3 0 0 1 0 6h-4.5")
            line("M14.5 15.5L12 18l2.5 2.5")
            line("M3.5 18h5")
        }
    }

    /** 思考强度菜单里的 Ultracode 开着：实心闪电。 */
    val UltracodeOn: ImageVector by lazy {
        icon {
            // 和 [Bolt] 同一道闪电（顶尖、左折角外、左折角内、下尖、右折角外、右折角内），填实后描一圈同色的边让尖角圆一点
            addPath(
                addPathNodes("M13.6 2.85 5.2 13.4h6.4l-1.2 7.75 8.4-10.55h-6.4l1.2-7.75Z"),
                fill = SolidColor(Color.Black),
                stroke = SolidColor(Color.Black),
                strokeLineWidth = BOLT_STROKE,
                strokeLineJoin = StrokeJoin.Round,
            )
        }
    }

    /**
     * 思考强度菜单里的 Ultracode 关着：[UltracodeOn] 那道闪电的虚线轮廓。Compose 的矢量图不支持虚线，按边切好一段段： 每条边空隙 1.8，实线按边长分成最接近
     * 2.2 的几段，两头都是实线。
     */
    val UltracodeOff: ImageVector by lazy {
        icon {
            line(
                "M13.6 2.85L12.34 4.43M11.22 5.84L9.96 7.42M8.84 8.83L7.58 10.41M6.46 11.82L5.2 13.4" +
                    "M5.2 13.4L7.5 13.4M9.3 13.4L11.6 13.4" +
                    "M11.6 13.4L11.14 16.39M10.86 18.16L10.4 21.15" +
                    "M10.4 21.15L11.66 19.57M12.78 18.16L14.04 16.58M15.16 15.17L16.42 13.59M17.54 12.18L18.8 10.6" +
                    "M18.8 10.6L16.5 10.6M14.7 10.6L12.4 10.6" +
                    "M12.4 10.6L12.86 7.61M13.14 5.84L13.6 2.85",
                width = 1.5f,
            )
        }
    }

    /** 速度档菜单里的 Ultrafast：左边一道完整的 [UltracodeOn]，右上方叠着同一道露出来的半道，两道之间留一条等宽的缝。 */
    val BoltDouble: ImageVector by lazy {
        icon {
            addPath(
                addPathNodes(
                    "M10.69 5.28 3.36 14.49h5.59L7.9 21.25 15.23 12.04H9.64Z" +
                        "M12.39 9.69h2.84A2.36 2.36 0 0 1 17.07 13.51L13.4 18.12 13.31 18.72 20.64 9.51H15.05L16.1 2.75 12.83 6.86Z",
                ),
                fill = SolidColor(Color.Black),
                stroke = SolidColor(Color.Black),
                strokeLineWidth = 1.3f,
                strokeLineJoin = StrokeJoin.Round,
            )
        }
    }

    /** 代码与配置文件（`</>`）：按 Miuix 线条符号的视觉比例收紧边界。 */
    val Code: ImageVector by lazy {
        icon {
            line("M8.6 8.2 4.6 12l4 3.8")
            line("M15.4 8.2 19.4 12l-4 3.8")
            line("M13.2 6.6l-2.4 10.8")
        }
    }

    /** 表格文件（xlsx / csv）：外框尺寸与圆角贴合 Miuix 的 Image / Video / Ppt。 */
    val Sheet: ImageVector by lazy {
        icon {
            line("M7 5.4h10a3 3 0 0 1 3 3v7.2a3 3 0 0 1-3 3H7a3 3 0 0 1-3-3V8.4a3 3 0 0 1 3-3Z")
            line("M4.2 10h15.6M4.2 14.3h15.6M9.6 10v8.4")
        }
    }

    /**
     * 刻度表：240° 的仪表弧上 [steps] 格刻度，亮几格是第几档（从 1 数），指针指着当前那格；[level] 为 0 是不知道档位，刻度全暗、指针朝上。
     * 弧从左下（150°）经正上方到右下（30°）。圆心就在画布正中，和外面的圆形按钮同心（圆弧按圆心对齐，不按外接框）； 连线宽的外径是
     * [ROUND_OUTER]，和输入栏的上下文圆环（UsageControls 的 ContextRing）一样大。每次调用都新建，调用方自己缓存（思考强度按钮按档位建好一组）。
     * [ultracode] 时表盘压在一道描边大闪电上：闪电只从表盘下方开口露出下半截（[ULTRACODE_UNDER_GAUGE]）。
     */
    fun gauge(level: Int, steps: Int, ultracode: Boolean = false): ImageVector = icon {
        if (ultracode) line(ULTRACODE_UNDER_GAUGE, width = BOLT_STROKE)
        val count = steps.coerceAtLeast(1)
        val cx = 12f
        val cy = 12f
        val radius = (ROUND_OUTER - STROKE) / 2
        val span = 240f
        val first = 150f
        val step = span / count
        val gap = maxOf(6f * 5 / count, 6.8f)
        repeat(count) { i ->
            val start = first + i * step + gap
            val end = first + (i + 1) * step - gap
            val (x0, y0) = polar(cx, cy, radius, start)
            val (x1, y1) = polar(cx, cy, radius, end)
            val arc =
                PathBuilder()
                    .moveTo(x0, y0)
                    .arcTo(
                        radius,
                        radius,
                        0f,
                        isMoreThanHalf = (end - start) > 180f,
                        isPositiveArc = true,
                        x1,
                        y1,
                    )
                    .nodes
            line(arc, alpha = if (i < level) 1f else 0.4f)
        }
        val angle = if (level <= 0) 270f else first + (level.coerceAtMost(count) - 0.5f) * step
        val (nx, ny) = polar(cx, cy, 5.5f, angle)
        line(PathBuilder().moveTo(cx, cy).lineTo(nx, ny).nodes)
        solid("M$cx ${cy}m-1.7 0a1.7 1.7 0 1 0 3.4 0a1.7 1.7 0 1 0-3.4 0Z")
    }

    // ── 输入栏底栏模型按钮的图标（按中枢的模型图标键选，见 ModelIconKey）。路径取自 2026-12 的模型图标定稿。

    /** Codex 群星（gpt-*-astra）：主星、次星、小菱星和两点星光。 */
    val ModelCodexAstra: ImageVector by lazy {
        icon {
            line(
                "M14.8 3.45Q15.45 8.3 20.3 8.95Q15.45 9.6 14.8 14.45Q14.15 9.6 9.3 8.95Q14.15 8.3 14.8 3.45Z",
                width = 1.6f,
            )
            line(
                "M7.8 12.95Q8.25 16.2 11.5 16.65Q8.25 17.1 7.8 20.35Q7.35 17.1 4.1 16.65Q7.35 16.2 7.8 12.95Z",
                width = 1.5f,
            )
            solid(
                "M17.2 16.15Q17.5 18.05 19.4 18.35Q17.5 18.65 17.2 20.55Q16.9 18.65 15 18.35Q16.9 18.05 17.2 16.15Z",
            )
            solid("M5.1 6.95a1.1 1.1 0 1 0 2.2 0a1.1 1.1 0 1 0-2.2 0Z")
            solid("M18.75 13.75a0.85 0.85 0 1 0 1.7 0a0.85 0.85 0 1 0-1.7 0Z", alpha = 0.75f)
        }
    }

    /** Codex 烈日（gpt-*-sol）：日轮加长短交替八芒。 */
    val ModelCodexSol: ImageVector by lazy {
        icon {
            line("M7.8 12a4.2 4.2 0 1 0 8.4 0a4.2 4.2 0 1 0 -8.4 0Z", width = 1.75f)
            line(addPathNodes("M10.2 10.2a2.5 2.5 0 0 1 2.4-.6"), alpha = 0.45f, width = 1.2f)
            line("M12 2.6v2.7M12 18.7v2.7M2.6 12h2.7M18.7 12h2.7", width = 1.75f)
            line(
                "M5.75 5.75l1.55 1.55M16.7 16.7l1.55 1.55M18.25 5.75l-1.55 1.55M7.3 16.7l-1.55 1.55",
                width = 1.6f,
            )
        }
    }

    /** Codex 地球（gpt-*-terra）：球面加海陆轮廓。 */
    val ModelCodexTerra: ImageVector by lazy {
        icon {
            line("M3.2 12a8.8 8.8 0 1 0 17.6 0a8.8 8.8 0 1 0 -17.6 0Z")
            line(
                "M5.2 9.2c1.6-.4 2.9.4 3.4 1.6c.5 1.1-.4 2.1.4 3.1c.7.8 2.1.6 2.5 1.8c.3 1-.4 2.5-1.2 4.6",
                width = 1.55f,
            )
            line(
                "M13.6 3.5c-.6 1.5-.3 3 .9 3.8c1.1.7 2.4.3 3.2 1.2c.7.8.5 2 1.4 2.7c.6.5 1.1.5 1.6.5",
                width = 1.55f,
            )
            line("M14.3 13.6c1.2-.5 2.6-.1 3.3.9c.7 1 .4 2.5-.5 3.6", width = 1.55f)
        }
    }

    /** Codex 新月（gpt-*-luna）：弯月加一颗伴星。 */
    val ModelCodexLuna: ImageVector by lazy {
        icon {
            line("M19.4 14.6A7.9 7.9 0 1 1 11.1 3.3A6.45 6.45 0 0 0 19.4 14.6Z")
            solid(
                "M16.9 5.9Q17.25 7.85 19.2 8.2Q17.25 8.55 16.9 10.5Q16.55 8.55 14.6 8.2Q16.55 7.85 16.9 5.9Z",
            )
        }
    }

    /** Antigravity Orchestrator 的外框（方案 C）：两侧弧括加上下菱星，中间由调用方写元素符号。 */
    val ModelOrchestratorHalo: ImageVector by lazy {
        icon {
            line(addPathNodes("M4.6 8A8.6 8.6 0 0 0 4.6 16"), alpha = 0.78f, width = 1.5f)
            line(addPathNodes("M19.4 8A8.6 8.6 0 0 1 19.4 16"), alpha = 0.78f, width = 1.5f)
            solid("M12 2.4L13.4 4.1L12 5.8L10.6 4.1Z")
            solid("M12 18.2L13.4 19.9L12 21.6L10.6 19.9Z")
        }
    }

    /** Claude Fable：花体 F。 */
    val ModelClaudeFable: ImageVector by lazy {
        icon {
            solid(
                "M13.6 6.2C12.1 10 10.4 15 9 18.8C8.4 20.5 7.2 21.4 5.7 21.2C4.5 21 4 20.1 4.4 19.2C4.7 18.5 5.6 18.4 6 18.9" +
                    "C5.6 19.4 5.8 20 6.5 19.9C7.2 19.8 7.6 18.9 8 17.6C9.2 13.8 10.6 9.4 11.7 6.2Z",
            )
            solid(
                "M6.4 8.8C6 7.5 7 5.9 9.3 5.3C11.9 4.6 15 5.6 17.4 5.4C18.6 5.3 19.4 4.8 19.7 4.2C20.2 4.8 19.8 6.2 18.2 6.9" +
                    "C16.2 7.7 13 6.5 10 6.9C8.2 7.1 7.3 8 7.5 9.1C7 9.3 6.6 9.2 6.4 8.8Z",
            )
            solid(
                "M7.6 13.5C9.4 12.8 12.4 12.7 14.7 12.6C15.5 12.55 16 12.1 16.3 11.6C16.6 12.2 16.1 13.3 14.9 13.7" +
                    "C13 14.2 10.1 13.9 8 14.3C7.5 14.4 7.2 13.7 7.6 13.5Z",
            )
        }
    }

    /** Claude Opus：花体 O。 */
    val ModelClaudeOpus: ImageVector by lazy {
        icon {
            addPath(
                addPathNodes(
                    "M13.8 3.9C17.5 3.9 19.6 6.8 19 11.2C18.4 16.1 14.8 20.6 10.1 20.6C6.3 20.6 4.4 17.6 5 13.2" +
                        "C5.6 8.3 9.2 3.9 13.8 3.9ZM13.5 5.3C10.6 5.3 7.8 9 7.2 13.2C6.7 16.7 8 19.2 10.5 19.2" +
                        "C13.5 19.2 16.2 15.5 16.8 11.3C17.3 7.8 16 5.3 13.5 5.3Z",
                ),
                fill = SolidColor(Color.Black),
                pathFillType = PathFillType.EvenOdd,
            )
            solid(
                "M15.8 5.7C14.2 5.7 12.5 7.1 12 8.8C11.6 10.1 12.2 11 13.3 11C14.3 11 15.1 10.2 15.1 9.3" +
                    "C14.5 9.8 13.8 10 13.3 9.7C12.8 9.4 13 8.4 13.8 7.5C14.6 6.6 15.7 6.2 16.6 6.6Z",
            )
        }
    }

    /** Claude Sonnet：花体 S。 */
    val ModelClaudeSonnet: ImageVector by lazy {
        icon {
            solid(
                "M16.9 6.8C17.2 5.4 16.2 4.3 14.3 4.3C12.1 4.3 10.3 5.7 10.1 7.4C9.9 9 11.3 10.1 13.4 11.2" +
                    "C15.9 12.5 17.5 13.9 17.1 16.2C16.7 18.6 14.1 20.4 10.6 20.4C7.6 20.4 5.6 18.9 5.7 16.9" +
                    "C5.8 15.6 6.8 14.8 7.9 15.1C8.8 15.3 9.1 16.2 8.6 16.9C8.2 17.4 7.4 17.4 7.1 17" +
                    "C7.1 18.3 8.6 19.2 10.6 19.2C12.9 19.2 14.7 17.8 15 16C15.2 14.3 14 13.3 11.8 12.2" +
                    "C9.4 11 7.9 9.6 8.2 7.4C8.5 5.1 11 3.3 14.3 3.3C16.9 3.3 18.5 4.6 18.3 6.5" +
                    "C18.2 7.5 17.3 8.1 16.5 7.8C16 7.6 16 7 16.9 6.8Z",
            )
        }
    }

    /** Claude Haiku：花体 H。 */
    val ModelClaudeHaiku: ImageVector by lazy {
        icon {
            solid(
                "M5.4 6.35C5.9 4.65 7.5 3.55 9.2 3.75C10.1 3.85 10.5 4.45 10.3 5.25C9.2 9.05 7.8 14.05 6.8 17.75" +
                    "C6.4 19.05 5.6 19.75 4.7 19.65C4.1 19.55 3.8 19.05 4 18.55C4.4 18.75 4.8 18.35 5.1 17.35" +
                    "C6.2 13.65 7.5 8.75 8.5 5.25C8.6 4.85 8.3 4.65 7.8 4.75C7 4.95 6.3 5.65 6 6.55C5.7 6.75 5.3 6.65 5.4 6.35Z",
            )
            solid(
                "M18.1 3.85C18.7 3.85 19 4.35 18.8 5.15C17.8 8.85 16.4 13.85 15.5 17.25C15.3 18.05 15.6 18.55 16.3 18.55" +
                    "C17.2 18.55 18.2 17.75 19 16.45C19.3 16.35 19.5 16.65 19.3 17.15C18.5 18.85 17.1 19.85 15.5 19.85" +
                    "C14.1 19.85 13.4 18.85 13.8 17.15C14.8 13.55 16.2 8.55 17.1 4.95C17.3 4.25 17.6 3.85 18.1 3.85Z",
            )
            solid(
                "M7.6 12.25C9.9 11.05 13.4 10.85 16.5 11.15C16.8 11.55 16.5 12.25 15.9 12.25C13.2 12.05 10.1 12.25 7.9 13.15" +
                    "C7.4 13.25 7.2 12.55 7.6 12.25Z",
            )
        }
    }

    /** Claude Mythos：粗细笔画交替的斜体 M。 */
    val ModelClaudeMythos: ImageVector by lazy {
        icon {
            line("M3.6 18.45C3.3 19.15 3.9 19.65 4.6 19.35", width = 1.1f)
            line("M4.6 19.35C5.8 15.25 7.6 8.35 9.2 4.55", width = 1.1f)
            line("M9.2 4.55C9.8 7.95 10.6 11.35 11.6 14.35", width = 2.1f)
            line("M11.6 14.35C13.2 10.95 15 7.35 16.6 4.55", width = 1.1f)
            line(
                "M16.6 4.55C15.9 8.75 15 13.15 14.7 16.55C14.5 18.55 15.6 19.35 17 18.55C17.8 18.05 18.6 17.15 19.2 16.15",
                width = 2f,
            )
        }
    }

    /** 模型选「默认」时：一粗两细的三笔星号。 */
    val ModelDefault: ImageVector by lazy {
        icon {
            line("M12 3.6V20.4", width = 2.1f)
            line("M4.8 7.8L19.2 16.2", width = 1.1f)
            line("M19.2 7.8L4.8 16.2", width = 1.1f)
        }
    }

    /** 认不出的模型：带两侧系带的面具。 */
    val ModelGeneric: ImageVector by lazy {
        icon {
            line(
                "M3.3 9.7c2.7-1.7 5.9-1.8 8.7 0 2.8-1.8 6-1.7 8.7 0 0.2 4.3-1.9 6.9-4.8 6.9 -1.8 0-3-1.2-3.9-2.8 -0.9 1.6-2.1 2.8-3.9 2.8 -2.9 0-5-2.6-4.8-6.9Z",
                width = 1.6f,
            )
            val eyes =
                "M5.9 11.7c0.7-1 2.6-1.1 3.6 0 -0.9 1-2.8 1.1-3.6 0ZM14.5 11.7c0.7-1 2.6-1.1 3.6 0 -0.9 1-2.8 1.1-3.6 0Z"
            solid(eyes)
            line(eyes, width = 0.8f)
            line("M3.3 9.7 2.6 7.9M20.7 9.7l0.7-1.8", width = 1.3f)
        }
    }

    private fun polar(cx: Float, cy: Float, r: Float, degrees: Float): Pair<Float, Float> {
        val rad = Math.toRadians(degrees.toDouble())
        return (cx + r * cos(rad)).toFloat() to (cy + r * sin(rad)).toFloat()
    }

    private const val STROKE = 1.7f

    /** 闪电的线宽：比默认细一点，压在表盘下面时不和刻度抢。 */
    private const val BOLT_STROKE = 1.5f

    /**
     * 表盘下面那道大闪电露出来的下半截（左上斜边、左折角、下尖、右斜边），斜率同 [UltracodeOn] 那道闪电；上端截在表盘下方开口的上沿（y 14.4）， 和指针的轴心隔开。桌面版
     * widget.gaugeSVG 用同一组数（TestGaugeUltracodeBoltMatchesAndroid 核对）。
     */
    private const val ULTRACODE_UNDER_GAUGE = "M7.71 14.4L6.6 16.3L11.4 16.3L9.8 21.9L15.01 14.4"

    /** 圆形图形（刻度表、输入栏的上下文圆环）连线宽的外径，在 24 的画布里：和盾牌这类图标看上去一样大。 */
    const val ROUND_OUTER = 19.5f

    /** 描边：默认线宽 1.7，圆头圆角。 */
    private fun ImageVector.Builder.line(d: String, width: Float = STROKE) =
        line(addPathNodes(d), width = width)

    private fun ImageVector.Builder.line(
        nodes: List<PathNode>,
        alpha: Float = 1f,
        width: Float = STROKE,
    ) {
        addPath(
            nodes,
            stroke = SolidColor(Color.Black),
            strokeAlpha = alpha,
            strokeLineWidth = width,
            strokeLineCap = StrokeCap.Round,
            strokeLineJoin = StrokeJoin.Round,
        )
    }

    /** 填充：实心的部分（停止键的方块、圆点）。 */
    private fun ImageVector.Builder.solid(d: String, alpha: Float = 1f) {
        addPath(addPathNodes(d), fill = SolidColor(Color.Black), fillAlpha = alpha)
    }

    private fun icon(block: ImageVector.Builder.() -> Unit): ImageVector =
        ImageVector.Builder(
                defaultWidth = 24.dp,
                defaultHeight = 24.dp,
                viewportWidth = 24f,
                viewportHeight = 24f,
            )
            .apply(block)
            .build()
}
