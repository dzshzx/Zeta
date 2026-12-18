package com.dzshzx.zeta.phone

/** 不截屏的原因。 */
internal enum class CaptureBlock {
    /** 主屏锁着。 */
    Locked,

    /** 最上面的应用不许截屏（安全窗口：支付、银行、隐私模式）。 */
    Secure,

    /** 正在输入密码。 */
    Password,
}

/** 能不能把当前画面截给 Claude。锁着屏、应用禁止截屏、正在输密码时都不截，也不换 root 的截屏绕过去：说清原因，让用户自己来。 后台屏幕和锁屏无关，手机锁着也能照常用。 */
internal object CaptureGuard {
    fun check(
        onAgentDisplay: Boolean,
        locked: Boolean,
        secure: Boolean,
        password: Boolean,
    ): CaptureBlock? =
        when {
            locked && !onAgentDisplay -> CaptureBlock.Locked
            secure -> CaptureBlock.Secure
            password -> CaptureBlock.Password
            else -> null
        }

    fun explain(block: CaptureBlock, onAgentDisplay: Boolean): String {
        val why =
            when (block) {
                CaptureBlock.Locked -> "手机锁着屏，没有截图"
                CaptureBlock.Secure -> "这个界面不许截屏（安全窗口），没有截图，也不要用别的办法截"
                CaptureBlock.Password -> "正在输入密码，没有截图"
            }
        val next =
            when {
                block == CaptureBlock.Locked -> "请用户解锁；不需要用户看着的事可以用 open_app 在后台屏幕上做"
                onAgentDisplay -> "这一步要用户自己来：用 show_to_user 把它移到主屏，告诉用户要做什么"
                else -> "这一步要用户自己来：告诉用户要做什么，做完再继续"
            }
        return "（$why。$next）"
    }
}

/**
 * 往密码框里输入以后写进工具结果的一句。核心认得它（`helper/transcript/secret.go` 的 secretTypedMark），凭它把这一步参数里的字抹掉，
 * 聊天的标题和详情都看不到；改这一句时两边一起改。
 */
internal const val SECRET_TYPED_MARK = "填的是密码框，内容不显示"

/** 抹掉的字：核心给的参数里就是它。 */
internal const val SECRET_MASK = "••••"
