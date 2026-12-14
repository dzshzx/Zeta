package com.dzshzx.zeta.ui.setup

import kotlinx.coroutines.Job
import kotlinx.coroutines.withTimeout

internal suspend fun Job.settle() =
    withTimeout(10_000) {
        while (true) {
            // 已取到的任务可能正好结束，并在回调里启动了后续任务。等完这一批后重新枚举。
            val batch = children.toList()
            if (batch.isEmpty()) return@withTimeout
            batch.forEach { it.join() }
        }
    }
