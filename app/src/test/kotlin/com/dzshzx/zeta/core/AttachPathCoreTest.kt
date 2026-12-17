package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

class AttachPathCoreTest {
    @Test
    fun resolutionForPathKindMapsFolderFileAndErrors() {
        for ((kind, want) in
            listOf(
                PathKind.Folder to PathResolution.Ready("/x", folder = true),
                PathKind.File to PathResolution.Ready("/x", folder = false),
                PathKind.Missing to PathResolution.Problem(PathProblemKind.Missing, path = "/x"),
                PathKind.Denied to PathResolution.Problem(PathProblemKind.Denied, path = "/x"),
                PathKind.Unknown to PathResolution.Problem(PathProblemKind.Unknown),
            )) {
            assertEquals(want, AttachPathCore.resolutionForPathKind(kind, "/x"))
        }
    }

    @Test
    fun resolvePathNormalizesAndChecksRemotePath() {
        val ok =
            AttachPathCore.resolvePath(
                input = "~/work//a.txt",
                home = "/home/user",
                checkLinux = { path -> PathResolution.Ready(path, folder = false) },
            )
        assertEquals(PathResolution.Ready("/home/user/work/a.txt", folder = false), ok)

        val relative =
            AttachPathCore.resolvePath(
                input = "relative/path",
                home = "/home/user",
                checkLinux = { error("不应查询相对路径") },
            )
        assertEquals(PathResolution.Problem(PathProblemKind.NotAbsolute), relative)

        val badChars =
            AttachPathCore.resolvePath(
                input = "/home/user/a\nb",
                home = "/home/user",
                checkLinux = { error("不应查询非法路径") },
            )
        assertEquals(PathResolution.Problem(PathProblemKind.BadChars), badChars)
    }
}
