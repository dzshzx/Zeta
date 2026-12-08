package about

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/windows/internal/update"
)

// 点「源码」用浏览器打开这个版本的源码；点鸣谢里的一项打开它的主页。
func TestSourceAndCreditsOpenLinks(t *testing.T) {
	_, _, _, tt := newPage(appversion.Version{Code: 815, Name: "0.7.7-dev.3+gabc1234"}, update.Status{})
	for _, s := range []string{"源码", "abc1234", "鸣谢", "Eta", "mygo", "Go x/crypto"} {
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
// 加了、去掉一个直接依赖而鸣谢没跟着改，这里失败。COUI 2 那一项靠图标还照搬着 coui-icons，图标换掉时也失败。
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
	icons, err := os.ReadFile("../widget/icons.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(icons), "coui-icons") {
		t.Error("widget/icons.go 不再提 coui-icons：图标不照搬 COUI 2 了的话，鸣谢里去掉 COUI 2 这一项")
	}
}

// directLinkedModules 返回 dir 下本仓主模块包直接导入的第三方模块路径列表。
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
