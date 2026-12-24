package com.dzshzx.zeta.phone

/**
 * 往密码框里输入以后写进工具结果的一句。核心认得它（`helper/transcript/secret.go` 的 secretTypedMark），凭它把这一步参数里的字抹掉，
 * 聊天的标题和详情都看不到；改这一句时两边一起改。
 */
internal const val SECRET_TYPED_MARK = "填的是密码框，内容不显示"

/** 抹掉的字：核心给的参数里就是它。 */
internal const val SECRET_MASK = "••••"
