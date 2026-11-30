package com.dzshzx.zeta.core

/** 会话列表里一个会话眼下的状态；[tasks] 是还在跑的后台任务数。只是历史记录、进程不在且无新回答的会话没有状态。 */
data class SessionStatus(val activity: Activity, val tasks: Int = 0) {
    enum class Activity {
        /** 等用户批准一次工具调用。 */
        Waiting,
        /** 这一轮正在回答。 */
        Answering,
        /** 这一轮答完了，还有后台任务在跑。 */
        Background,
        /** 不在眼前时答完了一轮，用户还没点开看。 */
        Unread,
        /** 进程还开着，没在干活。 */
        Idle,
    }
}
