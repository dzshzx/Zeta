package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.Strings

/** 各工具共用的标准思考强度档位（从低到高，含 Antigravity 的 xhigh 与 Codex 的 ultra）；null 表示不指定，沿用工具自己的设置。 */
val EffortLevels: List<Pair<String, String>>
    get() =
        listOf(
            "low" to Strings.coreEffortLow(),
            "medium" to Strings.coreEffortMedium(),
            "high" to Strings.coreEffortHigh(),
            "xhigh" to Strings.coreEffortXHigh(),
            "max" to Strings.coreEffortMax(),
            "ultra" to Strings.coreEffortUltra(),
        )

/** 指定工具 [harness] 的默认思考强度档位：工具描述下发了固定档位表时只列那些档位，否则回退标准 6 档。 */
fun defaultEffortLevels(harness: String): List<Pair<String, String>> {
    val caps = Harnesses.desc(harness).caps.effortLevels
    return if (caps.isEmpty()) EffortLevels else filterEffortLevels(caps)
}

/** 将档位值列表按顺序映射为「值 → 本地化显示名」选项，未收录的档位原样显示。 */
fun effortChoices(levels: List<String>): List<Pair<String, String>> = levels.map {
    it to (effortLabel(it) ?: it)
}

/** 按标准思考强度顺序筛出 [allowed] 包含的档位。 */
fun filterEffortLevels(allowed: List<String>): List<Pair<String, String>> = EffortLevels.filter {
    it.first in allowed
}

fun effortLabel(effort: String?): String? = effort?.let { value ->
    EffortLevels.firstOrNull { it.first == value }?.second ?: value
}
