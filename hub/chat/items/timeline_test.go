package items

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// testdata/timeline.json 是两端共用的用例，Android 端由 ui/chat/WorkTimelineTest.kt 跑同一份。
func TestTimelineContract(t *testing.T) {
	data, err := os.ReadFile("testdata/timeline.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Timeline []struct {
			Name      string
			Steps     []Step
			Summary   string
			SummaryEn string `json:"summary_en"`
			Rows      []struct {
				IDs            []string
				Title          string
				TitleEn        string `json:"title_en"`
				Added, Removed int
			}
		}
		Preview []struct {
			Name              string
			Hunks, Head, Tail []int
			Omitted           int
		}
		Elapsed []struct {
			Name  string
			Steps []Step
			Now   int64
			Want  int64
		}
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases.Timeline {
		if zh, en := Summary(c.Steps, "zh-Hans"), Summary(c.Steps, "en"); zh != c.Summary || en != c.SummaryEn {
			t.Errorf("%s 摘要：%q / %q", c.Name, zh, en)
		}
		rows := Timeline(c.Steps)
		if len(rows) != len(c.Rows) {
			t.Errorf("%s：%d 行，应为 %d 行", c.Name, len(rows), len(c.Rows))
			continue
		}
		for i, want := range c.Rows {
			row := rows[i]
			var ids []string
			for _, s := range row.Steps {
				ids = append(ids, s.ID)
			}
			if !slices.Equal(ids, want.IDs) || row.ID() != want.IDs[0] || row.Merged() != (want.Title != "") {
				t.Errorf("%s 第 %d 行：%q，应为 %q", c.Name, i, ids, want.IDs)
			}
			if !row.Merged() {
				continue
			}
			if zh, en := row.TitleSaid("zh-Hans"), row.TitleSaid("en"); zh != want.Title || en != want.TitleEn {
				t.Errorf("%s 第 %d 行标题：%q / %q", c.Name, i, zh, en)
			}
			if added, removed, _ := row.Counts(); added != want.Added || removed != want.Removed {
				t.Errorf("%s 第 %d 行增删：+%d −%d", c.Name, i, added, removed)
			}
		}
	}
	lengths := func(hunks []Hunk) []int {
		out := []int{}
		for _, h := range hunks {
			out = append(out, len(h.Lines))
		}
		return out
	}
	for _, c := range cases.Preview {
		var hunks []Hunk
		for _, n := range c.Hunks {
			hunks = append(hunks, Hunk{Lines: make([]Line, n)})
		}
		head, tail, omitted := Preview(hunks)
		if !slices.Equal(lengths(head), c.Head) || !slices.Equal(lengths(tail), c.Tail) || omitted != c.Omitted {
			t.Errorf("%s：头 %v 尾 %v 省略 %d", c.Name, lengths(head), lengths(tail), omitted)
		}
	}
	if len(cases.Elapsed) == 0 {
		t.Fatal("testdata/timeline.json 缺少 elapsed 用例")
	}
	for _, c := range cases.Elapsed {
		t.Run("elapsed/"+c.Name, func(t *testing.T) {
			r := Row{Act: "read", Steps: c.Steps}
			if got := r.ElapsedMs(c.Now); got != c.Want {
				t.Fatalf("ElapsedMs(%d) = %d, want %d", c.Now, got, c.Want)
			}
		})
	}
}

func TestRowElapsedAndPaths(t *testing.T) {
	r := Row{Act: "run", Steps: []Step{
		{Kind: Tool, Status: ToolSuccess, StartedAt: 1000, EndedAt: 3000},
		{Kind: Tool, Status: ToolSuccess},
		{Kind: Tool, Status: ToolSuccess, StartedAt: 4000, EndedAt: 4500},
	}}
	if got := r.ElapsedMs(9000); got != 2500 {
		t.Errorf("用时之和 %d", got)
	}
	for _, c := range [][3]string{{"/w/a/b.go", "b.go", "/w/a"}, {"b.go", "b.go", ""}, {"/b.go", "b.go", "/"}, {"/w/dir/", "dir", "/w"}, {"/", "", "/"}, {"", "", ""}} {
		if BaseName(c[0]) != c[1] || DirName(c[0]) != c[2] {
			t.Errorf("%s：%q %q", c[0], BaseName(c[0]), DirName(c[0]))
		}
	}
}
