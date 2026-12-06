package prompt

import "testing"

func TestParseOptionPresentation(t *testing.T) {
	cases := []struct {
		name        string
		label       string
		description string
		wantTitle   string
		wantDetail  string
		wantRec     bool
	}{
		{
			name:        "普通短选项保持原样不额外拆分",
			label:       "一起改",
			description: "两处保持一致",
			wantTitle:   "",
			wantDetail:  "",
			wantRec:     false,
		},
		{
			name:       "推荐前缀加冒号拆分短标题与副说明",
			label:      "(Recommended) 下沉共享握手原语：在 client/sshlink 下沉通用原语",
			wantTitle:  "下沉共享握手原语",
			wantDetail: "在 client/sshlink 下沉通用原语",
			wantRec:    true,
		},
		{
			name:        "推荐前缀配合已有 description",
			label:       "（推荐）保留总门面",
			description: "30 个界面文件不用大改",
			wantTitle:   "保留总门面",
			wantDetail:  "30 个界面文件不用大改",
			wantRec:     true,
		},
		{
			name:       "无推荐前缀但有中文冒号",
			label:      "直接合并入口：三端共用同一套返回结构",
			wantTitle:  "直接合并入口",
			wantDetail: "三端共用同一套返回结构",
			wantRec:    false,
		},
		{
			name:       "冒号前过长不强拆",
			label:      "这是一段故意写得很长很长超过了三十六个字符上限所以不应该被冒号强行截断成短标题的句子：后面内容",
			wantTitle:  "",
			wantDetail: "",
			wantRec:    false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			title, detail, rec := parseOptionPresentation(tc.label, tc.description)
			if title != tc.wantTitle || detail != tc.wantDetail || rec != tc.wantRec {
				t.Fatalf("got (%q, %q, %v), want (%q, %q, %v)", title, detail, rec, tc.wantTitle, tc.wantDetail, tc.wantRec)
			}
		})
	}
}
