package com.dzshzx.zeta.ui.components.miuix

import com.dzshzx.zeta.sourcesMatching
import org.junit.Assert.assertEquals
import org.junit.Test

class TextFieldSourcesTest {
    private val direct =
        Regex(
            """^import top\.yukonga\.miuix\.kmp\.basic\.(TextField|\*)( as \w+)?$""",
        )

    @Test
    fun noDirectMiuixTextField() =
        assertEquals(
            "改用 ui/components/miuix 的 TextField",
            emptyList<String>(),
            sourcesMatching("src/main/kotlin", direct, except = setOf("TextFields.kt")),
        )
}
