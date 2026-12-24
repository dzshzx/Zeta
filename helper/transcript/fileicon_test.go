package transcript

import "testing"

func TestFileIcon(t *testing.T) {
	cases := []struct {
		file string
		want ToolIcon
	}{
		{"/workspace/shots/Chat.PNG", IconImage},
		{"icon.svg", IconImage},
		{"/tmp/Screenrecorder-2026-12-04.mp4", IconVideo},
		{"clip.MOV", IconVideo},
		{"clip.ogv", IconVideo},
		{"phone.3gp", IconVideo},
		{"meeting.m4a", IconAudio},
		{"song.FLAC", IconAudio},
		{"/docs/manual.pdf", IconPdf},
		{"/dist/zeta-0.8.zip", IconArchive},
		{"app-release.apk", IconArchive},
		{"/slides/review.pptx", IconSlide},
		{"/data/sales.xlsx", IconSheet},
		{"export.CSV", IconSheet},
		{"/workspace/helper/present.go", IconCode},
		{"/workspace/web/index.ts", IconCode},
		{"/workspace/config.yaml", IconCode},
		{"/workspace/Makefile", IconCode},
		{`C:\workspace\Makefile`, IconCode},
		{`C:\workspace\dir\`, IconFile},
		{"/workspace/Dockerfile", IconCode},
		{"/workspace/.env", IconCode},
		{"/workspace/README.md", IconFile},
		{"/workspace/notes.txt", IconFile},
		{"/workspace/dir/", IconFile},
		{"", IconFile},
	}
	for _, tc := range cases {
		if got := FileIcon(tc.file); got != tc.want {
			t.Errorf("FileIcon(%q) = %q, want %q", tc.file, got, tc.want)
		}
	}
}
