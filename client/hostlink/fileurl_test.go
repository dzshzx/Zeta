package hostlink

import "testing"

func TestFileURLPath(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
		ok   bool
	}{
		{"linux-abs", "file:///home/u/proj/main.go", "/home/u/proj/main.go", true},
		{"line-anchor", "file:///home/u/proj/main.go#L10-L20", "/home/u/proj/main.go", true},
		{"query-and-anchor", "file:///home/u/notes.md?foo=1#sec", "/home/u/notes.md", true},
		{"encoded-space-and-zh", "file:///home/u/my%20dir/%E8%AF%B4%E6%98%8E.md", "/home/u/my dir/说明.md", true},
		{"localhost", "file://localhost/etc/hosts", "/etc/hosts", true},
		{"uppercase-scheme", "FILE:///tmp/a.txt", "/tmp/a.txt", true},
		{"windows-drive", "file:///C:/Users/u/notes.md#L5", "C:/Users/u/notes.md", true},
		{"windows-drive-lower", "file:///d:/work/a.go", "d:/work/a.go", true},
		{"unc-host", "file://fileserver/share/doc.txt", "//fileserver/share/doc.txt", true},
		{"bad-percent-fallback", "file:///tmp/100%done.txt#L1", "/tmp/100%done.txt", true},
		{"http", "https://example.com/a.go", "", false},
		{"plain-path", "/home/u/main.go", "", false},
		{"empty-path", "file://", "", false},
		{"host-only", "file://localhost", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := FileURLPath(tc.raw)
			if ok != tc.ok || got != tc.want {
				t.Errorf("FileURLPath(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
			}
		})
	}
}
