package coreapi

import "testing"

func TestReviewMethod(t *testing.T) {
	q := ReviewQuery{Cwd: "/work", Scope: "branch", Base: "main", Path: "a.txt", Context: 20}
	runSessionsCases(t, []sessionsCase{
		{"patch", func(cl *Client) (any, error) { return cl.Review(t.Context(), q) }, "files.review",
			`{"query":{"cwd":"/work","scope":"branch","base":"main","path":"a.txt","context":20}}`,
			`{"root":"/work","diff":"patch","truncated":true}`, ReviewResult{Root: "/work", Diff: "patch", Truncated: true}},
	})
}
