package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.SessionImage
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import org.junit.Assert.assertEquals
import org.junit.Test

/** 产物页照核心给的分组画：组内保持清单的顺序，认不出的分组和取不到图的图片放进其余。 */
class ArtifactGroupsTest {
    @Test
    fun followsTheGroupFromTheCore() {
        val shot = SessionImage("/brain/s1/transcript.jsonl", "agy-artifact:shot.png")
        val list =
            listOf(
                ArtifactInfo("b.md", kind = ArtifactKind.MARKDOWN, group = ArtifactGroup.DOCUMENT),
                ArtifactInfo(
                    "shot.png",
                    kind = ArtifactKind.IMAGE,
                    group = ArtifactGroup.IMAGE,
                    image = shot,
                ),
                ArtifactInfo("a.log", kind = ArtifactKind.TEXT, group = ArtifactGroup.DOCUMENT),
                ArtifactInfo("lost.png", kind = ArtifactKind.IMAGE, group = ArtifactGroup.IMAGE),
                ArtifactInfo("new.kind", kind = ArtifactKind.TEXT, group = "table"),
                ArtifactInfo("dump.bin", kind = ArtifactKind.BINARY, group = ArtifactGroup.OTHER),
            )
        val groups = groupArtifacts(list) { it.image }
        assertEquals(listOf("shot.png"), groups.images.map { it.info.name })
        assertEquals(shot, groups.images.single().ref)
        assertEquals(listOf("b.md", "a.log"), groups.documents.map { it.name })
        assertEquals(listOf("lost.png", "new.kind", "dump.bin"), groups.others.map { it.name })
    }

    @Test
    fun calculatesThumbnailEdgesForSingleAndMultiRows() {
        // 单图铺满整行：1220px 宽屏扣 32dp 边距约 1116px > 754px 行高，minEdge 取宽、maxEdge 取 3 倍
        assertEquals(1116 to 3348, artifactThumbnailEdges(1, 1220, 104, 754))
        // 横屏分栏单图很窄时至少不低于卡片高
        assertEquals(754 to 2262, artifactThumbnailEdges(1, 600, 104, 754))
        // 多图横滑行宽不超过 1.5 倍高，minEdge 取卡片高即覆盖所有裁切情况
        assertEquals(754 to 2262, artifactThumbnailEdges(3, 1220, 104, 754))
    }
}
