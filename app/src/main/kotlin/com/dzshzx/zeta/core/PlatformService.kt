package com.dzshzx.zeta.core

import java.util.ServiceLoader

/**
 * 登记在 META-INF/services 里的 [T] 的实现；没登记时报错。只有 [com.dzshzx.zeta.i18n.MessageFormatter] 这样取：
 * 单元测试的类路径上另登记一个排在前面的实现（见 Icu4jMessageFormatter），全部测试不用各自设置就换上。 只接着取 iterator()，R8 能把这次查找改写成直接构造。
 */
inline fun <reified T : Any> platformService(): T {
    val found = ServiceLoader.load(T::class.java, T::class.java.classLoader).iterator()
    return if (found.hasNext()) found.next()
    else error("没有登记 ${T::class.java.simpleName} 的实现：META-INF/services/${T::class.java.name}")
}
