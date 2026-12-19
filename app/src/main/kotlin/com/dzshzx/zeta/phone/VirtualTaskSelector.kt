package com.dzshzx.zeta.phone

/**
 * 虚拟屏任务栈筛选器：过滤 HyperOS `am stack list` 中混入的 `miui-magic-windows` / `unknown` 等空占位栈， 仅保留带有效包名与顶层
 * Activity 的真实应用任务。
 */
internal object VirtualTaskSelector {
    private val PLACEHOLDER_TOKENS = setOf("unknown", "miui-magic-windows")

    fun isRealTask(task: RootTask): Boolean {
        val pkg = task.packageName?.trim()
        val top = task.topActivity?.trim()
        if (pkg.isNullOrEmpty() || top.isNullOrEmpty()) return false
        val lowerPkg = pkg.lowercase()
        val lowerTop = top.lowercase()
        if (lowerPkg in PLACEHOLDER_TOKENS || lowerTop in PLACEHOLDER_TOKENS) return false
        if ("miui-magic-windows" in lowerPkg || "miui-magic-windows" in lowerTop) return false
        return true
    }

    /** 某块屏幕上的真实任务列表（保持 `am stack list` 最上层在前的顺序）。 */
    fun selectTasks(tasks: List<RootTask>, displayId: Int): List<RootTask> = tasks.filter {
        it.displayId == displayId && isRealTask(it)
    }

    /** 某块屏幕最上层的真实任务：优先可见任务，其次首个有效任务。 */
    fun topTask(tasks: List<RootTask>, displayId: Int): RootTask? {
        val candidates = selectTasks(tasks, displayId)
        return candidates.firstOrNull { it.visible } ?: candidates.firstOrNull()
    }

    /** 某块屏幕上是否还有真实应用任务残留。 */
    fun hasRemainingTasks(tasks: List<RootTask>, displayId: Int): Boolean = tasks.any {
        it.displayId == displayId && isRealTask(it)
    }

    /** 某块屏幕上所有真实应用包名（去重、保序）。 */
    fun packagesOnDisplay(tasks: List<RootTask>, displayId: Int): List<String> =
        selectTasks(tasks, displayId)
            .mapNotNull { it.packageName?.trim()?.ifEmpty { null } }
            .distinct()
}
