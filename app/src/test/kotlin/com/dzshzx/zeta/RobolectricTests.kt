package com.dzshzx.zeta

/**
 * 标记需要 Robolectric 运行时（或继承自 [com.dzshzx.zeta.ui.ComposeUiTest]）的 JUnit 4 测试类。
 *
 * 快速合入前检查（`-Pzeta.gate=fast`）通过 JUnit 4 分类排除本接口对应的测试，仅保留纯 JVM 测试；
 * 全量检查（`ZETA_GATE_FULL=1`）不排除任何分类。双向一致性由 [RobolectricCategoryTest] 守门。
 */
interface RobolectricTests
