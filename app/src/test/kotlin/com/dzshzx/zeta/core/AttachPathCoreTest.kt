package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

class AttachPathCoreTest {
    @Test
    fun resolutionForPathKindMapsFolderFileAndErrors() {
        assertEquals(
            PathResolution.Ready("/home/user/work", folder = true),
            AttachPathCore.resolutionForPathKind(
                PathKind.Folder,
                "/home/user/work",
                wantFolder = true,
            ),
        )
        assertEquals(
            PathResolution.Problem(PathProblemKind.IsFolder),
            AttachPathCore.resolutionForPathKind(
                PathKind.Folder,
                "/home/user/work",
                wantFolder = false,
            ),
        )
        assertEquals(
            PathResolution.Ready("/home/user/a.txt", folder = false),
            AttachPathCore.resolutionForPathKind(
                PathKind.File,
                "/home/user/a.txt",
                wantFolder = false,
            ),
        )
        assertEquals(
            PathResolution.Problem(PathProblemKind.IsFileNotFolder),
            AttachPathCore.resolutionForPathKind(
                PathKind.File,
                "/home/user/a.txt",
                wantFolder = true,
            ),
        )
        assertEquals(
            PathResolution.Problem(PathProblemKind.Missing, path = "/nope"),
            AttachPathCore.resolutionForPathKind(PathKind.Missing, "/nope", wantFolder = null),
        )
        assertEquals(
            PathResolution.Problem(PathProblemKind.Denied, path = "/secret"),
            AttachPathCore.resolutionForPathKind(PathKind.Denied, "/secret", wantFolder = null),
        )
        assertEquals(
            PathResolution.Problem(PathProblemKind.Unknown),
            AttachPathCore.resolutionForPathKind(PathKind.Unknown, "/x", wantFolder = null),
        )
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
