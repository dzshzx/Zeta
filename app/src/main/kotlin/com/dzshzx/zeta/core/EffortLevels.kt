package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.CoreStrings

/**
 * 认得的全部思考强度档位与显示名（从低到高，含 Antigravity 的 none，同核心的 KnownEffortLevels）： 认档位、按它排序和过滤模型声明的档位都用这份；null
 * 表示不指定，沿用工具自己的设置。
 */
val EffortLevels: List<Pair<String, String>>
    get() =
        listOf(
            "none" to CoreStrings.effortNone(),
            "low" to CoreStrings.effortLow(),
            "medium" to CoreStrings.effortMedium(),
            "high" to CoreStrings.effortHigh(),
            "xhigh" to CoreStrings.effortXHigh(),
            "max" to CoreStrings.effortMax(),
        )

/** FastGUI 支持的思考强度档位 ID 集合（排除协议不接受的 `max`）。 */
val FastGuiEffortIds: Set<String> = setOf("none", "low", "medium", "high", "xhigh")

/** FastGUI 支持的思考强度档位（排除协议不接受的 `max`，顺序与本地化显示名同 [EffortLevels]）。 */
val FastGuiEffortLevels: List<Pair<String, String>>
    get() = EffortLevels.filter { it.first in FastGuiEffortIds }

/** 工具 [harness] 的工具级思考强度菜单（工具描述的 effortMenu，核心按工具算好），还不知道是哪个模型、或模型没声明档位时用；先后照核心给的，本版不认得的档位照原值显示。 */
fun defaultEffortLevels(harness: String): List<Pair<String, String>> =
    effortChoices(Harnesses.desc(harness).effortMenu)

/** 将档位值列表按顺序映射为「值 → 本地化显示名」选项，未收录的档位原样显示。 */
fun effortChoices(levels: List<String>): List<Pair<String, String>> = levels.map {
    it to (effortLabel(it) ?: it)
}

/** 按认得的思考强度顺序筛出 [allowed] 包含的档位。 */
fun filterEffortLevels(allowed: List<String>): List<Pair<String, String>> = EffortLevels.filter {
    it.first in allowed
}

fun effortLabel(effort: String?): String? = effort?.let { value ->
    EffortLevels.firstOrNull { it.first == value }?.second ?: value
}
