package harness

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/storage"
)

func writeSizedOld(t *testing.T, path string, size int, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(-age)
	if err := os.Chtimes(path, ts, ts); err != nil {
		t.Fatal(err)
	}
}

func TestAgyCachePlanProtectsFreshSymlinksAndCredentials(t *testing.T) {
	home := t.TempDir()
	e := NewEnvAt(home, "zeta-test")
	e.TmpDir = t.TempDir()

	oldAge := 20 * time.Minute
	freshAge := 2 * time.Minute

	// 可清理旧缓存条目（cache / scratch / crashes）
	oldCache := filepath.Join(e.Agy, "cache", "old-blob.bin")
	oldScratchDir := filepath.Join(e.Agy, "scratch", "old-run")
	oldCrash := filepath.Join(e.Agy, "crashes", "dump-1.dmp")
	writeSizedOld(t, oldCache, 8192, oldAge)
	writeSizedOld(t, filepath.Join(oldScratchDir, "note.txt"), 4096, oldAge)
	_ = os.Chtimes(oldScratchDir, time.Now().Add(-oldAge), time.Now().Add(-oldAge))
	writeSizedOld(t, oldCrash, 4096, oldAge)

	// 10 分钟内新鲜文件不得清理
	freshCache := filepath.Join(e.Agy, "cache", "fresh-blob.bin")
	writeSizedOld(t, freshCache, 8192, freshAge)

	// 符号链接不得清理，也不得碰目标
	outside := filepath.Join(t.TempDir(), "outside.txt")
	writeSizedOld(t, outside, 4096, oldAge)
	symPath := filepath.Join(e.Agy, "cache", "escape-link")
	if err := os.Symlink(outside, symPath); err != nil {
		t.Fatal(err)
	}

	// 敏感配置与凭据绝不可触碰
	protected := []string{
		filepath.Join(e.Agy, "antigravity-oauth-token"),
		filepath.Join(e.Agy, "settings.json"),
		filepath.Join(e.Agy, "mcp_config.json"),
		filepath.Join(e.Agy, "plugin_data", "p1", "state.json"),
	}
	for _, p := range protected {
		writeSizedOld(t, p, 4096, oldAge)
	}

	paths := e.StorageHostPaths()
	providers := StorageProviders()
	rep, _ := storage.ScanContext(context.Background(), paths, providers, nil)

	var kindKeys []string
	var cacheKind *storage.Kind
	for i := range rep.Kinds {
		kindKeys = append(kindKeys, rep.Kinds[i].Key)
		if rep.Kinds[i].Key == "agy-cache" {
			cacheKind = &rep.Kinds[i]
		}
	}
	if cacheKind == nil {
		t.Fatalf("缺少 agy-cache 计划：keys=%v", kindKeys)
	}
	if cacheKind.Items != 3 || cacheKind.Freeable <= 0 {
		t.Fatalf("agy-cache 统计异常：%+v", *cacheKind)
	}
	for _, forbidden := range []string{"claude-residue", "claude-debug", "claude-snapshots", "claude-paste", "claude-image", "claude-telemetry"} {
		if slices.Contains(kindKeys, forbidden) {
			t.Fatalf("不应包含已删除的 Claude 存储项 %q：keys=%v", forbidden, kindKeys)
		}
	}

	cleaned, _ := storage.CleanContext(context.Background(), paths, providers, "agy-cache", nil)
	if cleaned.Removed != 3 || cleaned.Failed != 0 || cleaned.Freed <= 0 {
		t.Fatalf("agy-cache 清理结果异常：%+v", cleaned)
	}
	for _, gone := range []string{oldCache, oldScratchDir, oldCrash} {
		if fsutil.Lexists(gone) {
			t.Errorf("旧缓存 %s 未被清理", gone)
		}
	}
	for _, kept := range append([]string{freshCache, symPath, outside}, protected...) {
		if !fsutil.Lexists(kept) {
			t.Errorf("受保护文件 %s 被误删", kept)
		}
	}
}

func TestAgyOrphanBidirectionalAndProjectsRest(t *testing.T) {
	home := t.TempDir()
	e := NewEnvAt(home, "zeta-test")
	e.TmpDir = t.TempDir()
	oldAge := 20 * time.Minute
	freshAge := 2 * time.Minute

	const (
		validID      = "11111111-1111-4111-8111-111111111111"
		orphanFileID = "22222222-2222-4222-8222-222222222222"
		orphanDirID  = "33333333-3333-4333-8333-333333333333"
		keepDirID    = "44444444-4444-4444-8444-444444444444"
		freshDirID   = "55555555-5555-4555-8555-555555555555"
	)

	// 1. 正常会话（brain + transcript + conversations）
	writeSizedOld(t, agystore.TranscriptPath(e.Agy, validID), 8192, oldAge)
	writeSizedOld(t, filepath.Join(e.Agy, "conversations", validID+".pb"), 8192, oldAge)

	// 2. 公共索引文件（应计入 StorageProjects 总量和 StorageSessions.Rest）
	writeSizedOld(t, filepath.Join(e.Agy, "conversation_summaries.db"), 12288, oldAge)
	writeSizedOld(t, filepath.Join(e.Agy, "jetbox_summaries_proto.pb"), 4096, oldAge)

	// 3. 方向 A：无对应 brain/<id> 的孤立文件
	orphanConv := filepath.Join(e.Agy, "conversations", orphanFileID+".pb")
	orphanAnn := filepath.Join(e.Agy, "annotations", orphanFileID+".pbtxt")
	orphanLock := filepath.Join(e.Agy, "presence", orphanFileID+".lock")
	writeSizedOld(t, orphanConv, 4096, oldAge)
	writeSizedOld(t, orphanAnn, 4096, oldAge)
	writeSizedOld(t, orphanLock, 4096, oldAge)

	// 4. 方向 B：无 conversations 且无有效 transcript 的空/孤立 brain/<id>
	orphanBrain := filepath.Join(e.Agy, "brain", orphanDirID)
	writeSizedOld(t, filepath.Join(orphanBrain, "leftover.tmp"), 4096, oldAge)
	_ = os.Chtimes(orphanBrain, time.Now().Add(-oldAge), time.Now().Add(-oldAge))

	// keep 与 fresh 的孤立 brain 目录必须跳过
	keepBrain := filepath.Join(e.Agy, "brain", keepDirID)
	writeSizedOld(t, filepath.Join(keepBrain, "leftover.tmp"), 4096, oldAge)
	_ = os.Chtimes(keepBrain, time.Now().Add(-oldAge), time.Now().Add(-oldAge))

	freshBrain := filepath.Join(e.Agy, "brain", freshDirID)
	writeSizedOld(t, filepath.Join(freshBrain, "leftover.tmp"), 4096, freshAge)

	paths := e.StorageHostPaths()
	providers := StorageProviders()
	keep := []string{keepDirID}

	rep, _ := storage.ScanContext(context.Background(), paths, providers, keep)
	var orphanKind *storage.Kind
	for i := range rep.Kinds {
		if rep.Kinds[i].Key == "agy-orphan" {
			orphanKind = &rep.Kinds[i]
		}
	}
	if orphanKind == nil || orphanKind.Items != 4 {
		t.Fatalf("agy-orphan 应识别 4 项（3 孤立文件 + 1 孤立 brain 目录），实得 %+v", orphanKind)
	}
	partNames := make([]string, 0, len(orphanKind.Parts))
	for _, pt := range orphanKind.Parts {
		partNames = append(partNames, pt.Name)
	}
	for _, want := range []string{"annotations", "brain", "conversations", "presence"} {
		if !slices.Contains(partNames, want) {
			t.Fatalf("agy-orphan parts 缺少 %q：%+v", want, orphanKind.Parts)
		}
	}

	cleaned, _ := storage.CleanContext(context.Background(), paths, providers, "agy-orphan", keep)
	if cleaned.Removed != 4 || cleaned.Failed != 0 {
		t.Fatalf("agy-orphan 清理异常：%+v", cleaned)
	}
	for _, gone := range []string{orphanConv, orphanAnn, orphanLock, orphanBrain} {
		if fsutil.Lexists(gone) {
			t.Errorf("孤立项 %s 未清理", gone)
		}
	}
	for _, kept := range []string{agystore.TranscriptPath(e.Agy, validID), keepBrain, freshBrain} {
		if !fsutil.Lexists(kept) {
			t.Errorf("应保留的项 %s 被误删", kept)
		}
	}

	// 验证 StorageProjects / StorageSessions 汇总 conversations + brain 与 Rest 公共索引
	usage, err := storage.SessionsContext(context.Background(), paths, providers, AgyStorageProjectDir, keep)
	if err != nil {
		t.Fatalf("StorageSessions: %v", err)
	}
	if usage.Rest <= 0 {
		t.Fatalf("StorageSessions.Rest 应计入公共索引大小，got=%d", usage.Rest)
	}
	foundValid := false
	for _, s := range usage.Sessions {
		if s.ID == validID {
			foundValid = true
			if s.Bytes <= 0 {
				t.Fatalf("valid session bytes 应大于 0：%+v", s)
			}
		}
	}
	if !foundValid {
		t.Fatalf("StorageSessions 缺少有效会话 %s：%+v", validID, usage.Sessions)
	}
}
