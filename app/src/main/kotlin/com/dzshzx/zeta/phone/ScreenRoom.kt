package com.dzshzx.zeta.phone

/** 全应用的后台屏幕有上限（对话的和外部客户端的一起算），要新建一块时先腾出哪些。纯函数，登记处（AndroidHubPlatform.makeRoom）照它收屏。 */
internal object ScreenRoom {
    /**
     * 要新建一块后台屏幕，[others] 是别的已有后台屏幕的手机工具，加上新的这块最多 [max] 块：超出几块就腾几块。
     * 只挑不在忙的（[busy]：对话在进行、外部客户端有调用在处理）， 用户正看着的 [watching] 放最后，其余按 [lastUse] 最久没用的先腾；都在忙就照样建、不腾。
     */
    fun <T> toFree(
        others: List<T>,
        max: Int,
        busy: (T) -> Boolean,
        watching: Any?,
        lastUse: (T) -> Long,
    ): List<T> {
        val excess = others.size - max + 1
        if (excess <= 0) return emptyList()
        return others
            .filter { !busy(it) }
            .sortedWith(compareBy<T> { it === watching }.thenBy(lastUse))
            .take(excess)
    }
}
