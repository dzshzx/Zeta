package core

import "testing"

func TestResolvePathsPriority(t *testing.T) {
	mkEnv := func(kv map[string]string) func(string) string {
		return func(k string) string { return kv[k] }
	}
	p, err := ResolvePaths(mkEnv(map[string]string{
		DirEnv:      "/tmp/custom-core",
		"ZETA_NAME": "zeta-dev",
		"HOME":      "/home/alice",
	}), "/home/alice/.cache/zeta/bin/zeta-phone-use", "")
	if err != nil || p.Socket != "/tmp/custom-core/core.sock" {
		t.Fatalf("ZETA_CORE_DIR should win: %+v err=%v", p, err)
	}

	p, err = ResolvePaths(mkEnv(map[string]string{
		"ZETA_NAME": "zeta-dev",
		"ZETA_HOST": "zeta/hk1",
		"HOME":      "/home/alice",
	}), "/home/alice/.cache/zeta/bin/zeta-phone-use", "")
	if err != nil || p.Socket != "/home/alice/.cache/zeta-dev/core/core.sock" {
		t.Fatalf("ZETA_NAME should win over ZETA_HOST: %+v err=%v", p, err)
	}

	p, err = ResolvePaths(mkEnv(map[string]string{
		"ZETA_HOST": "zeta-dev/hk1",
		"HOME":      "/home/alice",
	}), "/usr/local/bin/zeta-peers", "")
	if err != nil || p.Socket != "/home/alice/.cache/zeta-dev/core/core.sock" {
		t.Fatalf("ZETA_HOST prefix should win over argv0: %+v err=%v", p, err)
	}

	p, err = ResolvePaths(mkEnv(map[string]string{
		"HOME": "/home/alice",
	}), "/home/alice/.cache/zeta-dev/bin/zeta-peers", "/home/alice/.cache/zeta-dev/bin/zeta-helper-abc")
	if err != nil || p.Socket != "/home/alice/.cache/zeta-dev/core/core.sock" {
		t.Fatalf("argv0 path should infer zeta-dev: %+v err=%v", p, err)
	}

	p, err = ResolvePaths(mkEnv(map[string]string{
		"HOME": "/home/alice",
	}), "/usr/bin/zeta-phone-use", "")
	if err != nil || p.Socket != "/home/alice/.cache/zeta/core/core.sock" {
		t.Fatalf("fallback should be zeta: %+v err=%v", p, err)
	}

	if got := ResolveZetaName(mkEnv(map[string]string{
		"ZETA_HOST": "zeta-dev/hk1",
	}), "/usr/bin/zeta-peers", ""); got != "zeta-dev" {
		t.Fatalf("ResolveZetaName want zeta-dev, got %q", got)
	}
}
