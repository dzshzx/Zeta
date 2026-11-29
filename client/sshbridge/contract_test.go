package sshbridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestRegisteredMethodsAndDuplicatePanic(t *testing.T) {
	got := RegisteredMethods()
	want := []string{
		"ack",
		"answer",
		"close",
		"drop_all",
		"drop_key",
		"parse_key",
		"parse_ssh_config",
		"probe",
		"probe_candidates",
		"retain",
		"start",
		"stdin",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("RegisteredMethods() = %v, want %v", got, want)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("重复注册方法未触发 panic")
		}
	}()
	register("start", false, func(*server, request) {})
}

func TestJSONContractFixtures(t *testing.T) {
	cases := []struct {
		file  string
		value any
		make  func() any
	}{
		{
			file:  "hello.json",
			value: hello{Type: "hello", Protocol: Protocol, Window: Window, PID: 12345},
			make:  func() any { return new(hello) },
		},
		{
			file:  "push_out.json",
			value: outMsg{Type: "out", P: 1, Stream: "stdout", Data: []byte("hello\n")},
			make:  func() any { return new(outMsg) },
		},
		{
			file:  "push_wrote.json",
			value: wroteMsg{Type: "wrote", P: 1, Error: "进程已经结束"},
			make:  func() any { return new(wroteMsg) },
		},
		{
			file:  "push_exit.json",
			value: exitMsg{Type: "exit", P: 1, Code: 255, Problem: "连接超时"},
			make:  func() any { return new(exitMsg) },
		},
		{
			file:  "push_key_matched.json",
			value: keyMatchedMsg{Type: "key_matched", HostID: "host-1", Key: "imported-1"},
			make:  func() any { return new(keyMatchedMsg) },
		},
		{
			file:  "call_sign.json",
			value: callMsg{Type: "call", ID: 7, Method: callSign, Data: []byte("payload")},
			make:  func() any { return new(callMsg) },
		},
		{
			file: "reply_probe.json",
			value: probeReply{
				Type: "reply", ID: 2, HostKey: "AAAAC3NzaC1lZDI1NTE5AAAA", MatchedKey: "zeta",
				Code: 0, Stdout: "ok\n", Stderr: "",
			},
			make: func() any { return new(probeReply) },
		},
		{
			file: "reply_parse_key.json",
			value: parseKeyReply{
				Type:        "reply",
				ID:          3,
				PEM:         "synthetic-pem-body",
				PublicKey:   "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA",
				Fingerprint: "SHA256:abcdef",
				Algorithm:   "ssh-ed25519",
			},
			make: func() any { return new(parseKeyReply) },
		},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			fixtureBytes, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatalf("read fixture %s: %v", tc.file, err)
			}
			gotBytes, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatalf("marshal %T: %v", tc.value, err)
			}
			assertJSONEqual(t, tc.file, fixtureBytes, gotBytes)

			// 反向严格解码（不允许未知字段）
			dst := tc.make()
			dec := json.NewDecoder(bytes.NewReader(fixtureBytes))
			dec.DisallowUnknownFields()
			if err := dec.Decode(dst); err != nil {
				t.Fatalf("strict decode %s into %T: %v", tc.file, dst, err)
			}
		})
	}

	t.Run("req_start.json", func(t *testing.T) {
		fixtureBytes, err := os.ReadFile(filepath.Join("testdata", "req_start.json"))
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		var req request
		dec := json.NewDecoder(bytes.NewReader(fixtureBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			t.Fatalf("strict decode req_start: %v", err)
		}
		if req.Method != "start" || req.P != 1 || req.Host.ID != "host-1" || !req.Login {
			t.Fatalf("unexpected decoded request: %+v", req)
		}
	})
}

func assertJSONEqual(t *testing.T, name string, wantRaw, gotRaw []byte) {
	t.Helper()
	var want, got any
	if err := json.Unmarshal(wantRaw, &want); err != nil {
		t.Fatalf("%s invalid want JSON: %v", name, err)
	}
	if err := json.Unmarshal(gotRaw, &got); err != nil {
		t.Fatalf("%s invalid got JSON: %v", name, err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("%s JSON mismatch:\nwant: %s\ngot:  %s", name, string(wantRaw), string(gotRaw))
	}
}

func TestPanicRecoveryKeepsBridgeAlive(t *testing.T) {
	routes["test_panic_sync"] = route{async: false, run: func(*server, request) {
		panic("sync boom")
	}}
	routes["test_panic_async"] = route{async: true, run: func(*server, request) {
		panic("async boom")
	}}
	t.Cleanup(func() {
		delete(routes, "test_panic_sync")
		delete(routes, "test_panic_async")
	})

	a := newApp(t, Options{Idle: time.Minute})
	// 连续触发同步和异步 panic，进程不能退出
	a.send(map[string]any{"method": "test_panic_sync"})
	a.send(map[string]any{"method": "test_panic_async"})

	// 验证后续正常请求仍可返回应答
	replyCh := make(chan msg, 1)
	a.mu.Lock()
	a.replies[99] = replyCh
	a.mu.Unlock()
	a.send(map[string]any{"method": "parse_key", "id": 99, "key_text": "not-a-key"})
	select {
	case m := <-replyCh:
		if m.Type != "reply" || m.ID != 99 || m.Problem == "" {
			t.Fatalf("unexpected reply after panic: %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bridge did not reply after panic")
	}
}
