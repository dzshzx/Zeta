package about

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/windows/internal/update"
)

func TestSourceAndCreditsOpenLinks(t *testing.T) {
	_, _, _, tt := newPage(t, appversion.Version{Code: 815, Name: "0.7.7-dev.3+gabc1234"}, update.Status{})
	for _, s := range []string{"源码", "abc1234", "鸣谢", "Antigravity CLI", "Codex CLI", "mygo", "Miuix", "Go x/crypto", "Go x/sys"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if err := tt.Click("源码"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("mygo"); err != nil {
		t.Fatal(err)
	}
	want := []string{appversion.Repo + "/tree/abc1234", "https://github.com/egoist/mygo"}
	if got := tt.OpenedURLs(); !slices.Equal(got, want) {
		t.Fatalf("打开了 %q，要 %q", got, want)
	}
}

// 鸣谢里的 Go 依赖就是 Windows 桌面版与 zeta-helper 的本仓代码实际直接导入的第三方模块：
// 加了、去掉一个直接依赖而鸣谢没跟着改，这里失败。
func TestCreditsMatchGoMod(t *testing.T) {
	if testing.Short() {
		t.Skip("go list credits check runs only in full gate")
	}
	trackGoListInputs(t)
	directSet := map[string]bool{}
	for _, target := range []struct{ dir, goos string }{
		{"../../..", "windows"},
		{"../../../../helper", "linux"},
	} {
		for _, m := range directLinkedModules(t, target.dir, target.goos) {
			directSet[m] = true
		}
	}
	var direct []string
	for m := range directSet {
		direct = append(direct, m)
	}
	if len(direct) == 0 {
		t.Fatal("go list 没读出直接依赖")
	}
	var listed []string
	for _, c := range credits {
		if c.module != "" {
			listed = append(listed, c.module)
		}
	}
	slices.Sort(direct)
	slices.Sort(listed)
	if !slices.Equal(direct, listed) {
		t.Errorf("实际直接依赖 %q，鸣谢列的是 %q", direct, listed)
	}
}

// 非 Go 模块的随包静态资产（图标、字体）的鸣谢与许可登记必须与实际资源保持一致（-short 模式也会执行）。
func TestBundledCreditsMatchAssets(t *testing.T) {
	list, err := licenses()
	if err != nil {
		t.Fatal(err)
	}
	byModule := make(map[string]License, len(list))
	for _, l := range list {
		byModule[l.Module] = l
	}
	for _, want := range bundledLicenses {
		if !slices.Contains(list, want) {
			t.Errorf("licenses() 缺少随包许可 %q", want.Module)
		}
	}

	icons, err := os.ReadFile("../widget/icons.go")
	if err != nil {
		t.Fatal(err)
	}
	iconSets := []struct {
		marker string
		files  []string
		glob   string
	}{
		{marker: "MiuixSymbolIcons", files: []string{"video", "audio", "pdf", "file-archive", "slide"}},
		{marker: "Lucide", glob: "../widget/icons/lucide-*.svg"},
	}
	for _, set := range iconSets {
		if !strings.Contains(string(icons), set.marker) {
			t.Errorf("widget/icons.go 不再提 %s：图标换掉后同步清理鸣谢与许可清单", set.marker)
		}
		for _, name := range set.files {
			if _, err := os.Stat("../widget/icons/" + name + ".svg"); err != nil {
				t.Errorf("%s 图标 %s.svg 不存在：%v", set.marker, name, err)
			}
		}
		if set.glob != "" {
			matches, err := filepath.Glob(set.glob)
			if err != nil || len(matches) == 0 {
				t.Errorf("%s 图标未匹配到文件（%s）：%v", set.marker, set.glob, err)
			}
		}
	}

	raw, err := os.ReadFile("../../../../hub/scripts/assets.sh")
	if err != nil {
		t.Fatal(err)
	}
	var wantMisans, wantMermaid string
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(trimmed, "misans_version="); ok {
			wantMisans = strings.Trim(v, `"'`)
		}
		if v, ok := strings.CutPrefix(trimmed, "mermaid_version="); ok {
			wantMermaid = strings.Trim(v, `"'`)
		}
	}
	if wantMisans == "" {
		t.Fatal("hub/scripts/assets.sh 中未找到 misans_version")
	}
	if wantMermaid == "" {
		t.Fatal("hub/scripts/assets.sh 中未找到 mermaid_version")
	}
	if got := byModule["MiSans VF"].Version; got != wantMisans {
		t.Errorf("MiSans VF 许可版本 = %q，与 hub/scripts/assets.sh 的 misans_version = %q 不一致", got, wantMisans)
	}
	if got := byModule["github.com/mermaid-js/mermaid"].Version; got != wantMermaid {
		t.Errorf("Mermaid 许可版本 = %q，与 hub/scripts/assets.sh 的 mermaid_version = %q 不一致", got, wantMermaid)
	}

	creditNames := make(map[string]bool, len(credits))
	for _, c := range credits {
		creditNames[c.name()] = true
	}
	for _, name := range []string{"Miuix", "MiSans", "Mermaid"} {
		if !creditNames[name] {
			t.Errorf("credits 缺少 %q 鸣谢项", name)
		}
	}
}

func directLinkedModules(t *testing.T, dir, goos string) []string {
	t.Helper()
	out := goList(t, dir, goos, "-f",
		`{{.ImportPath}}`+"\t"+`{{with .Module}}{{if .Main}}MAIN{{else}}{{.Path}}{{end}}{{end}}`+"\t"+`{{range .Imports}}{{.}} {{end}}`,
		"./...")
	pkgMod := map[string]string{}
	var mainImports []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 2 {
			continue
		}
		if parts[1] == "MAIN" {
			if len(parts) == 3 {
				mainImports = append(mainImports, strings.Fields(parts[2])...)
			}
		} else if parts[1] != "" {
			pkgMod[parts[0]] = parts[1]
		}
	}
	seen := map[string]bool{}
	var mods []string
	for _, imp := range mainImports {
		if m := pkgMod[imp]; m != "" && !seen[m] {
			seen[m] = true
			mods = append(mods, m)
		}
	}
	return mods
}
