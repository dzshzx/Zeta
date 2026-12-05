package claudecfg

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// Skills：工具的 Skill 目录（工具描述的 files.skills）下每个含 SKILL.md 的文件夹是一个 Skill。能单独启停的（caps.skill_toggle），
// 开关写进工具自己的设置，文件不动。账号同步的、别的目录里的只列出来。

type skillsState struct {
	data      *coreapi.Skills
	load      loadState
	importing bool
	working   bool
	scope     *async.Scope
	pending   *pendingZip // 已经有同名的，正问着替换不替换
	deleting  *coreapi.Skill
	showing   *notice // 看说明
}

type pendingZip struct {
	name, existing string
	file           string
	data           []byte
	open           bool
}

func (p *Page) openSkills() {
	sc := p.topScope()
	p.skills = skillsState{scope: sc}
	p.skills.load.bind(sc)
	p.reloadSkills()
}

func (p *Page) reloadSkills() {
	p.skills.load.goLoad(func(ctx context.Context) func() {
		s, err := p.opts.Core.Skills(ctx)
		return func() {
			if err != nil {
				p.skills.load.fail(p, locales.ClaudecfgSkillsLoadFailed(), err)
				return
			}
			p.skills.data = &s
			p.skills.load.succeed()
		}
	})
}

// pickZip 让用户选 ZIP，读好后装上。
func (p *Page) pickZip() {
	p.skills.importing = true
	p.async(func(ctx context.Context) func() {
		name, data, err := p.opts.OpenZip()
		if err != nil || name == "" {
			return func() {
				p.skills.importing = false
				if err != nil {
					p.failed(locales.ClaudecfgSkillInstallFailed(), err)
				}
			}
		}
		res, err := p.opts.Core.ImportSkill(ctx, name, data, false)
		return func() { p.installed(name, data, res, err) }
	})
}

func (p *Page) installed(file string, data []byte, res coreapi.SkillImport, err error) {
	p.skills.importing = false
	switch {
	case err != nil:
		p.failed(locales.ClaudecfgSkillInstallFailed(), err)
	case res.Exists:
		p.skills.pending = &pendingZip{name: res.Name, existing: res.ExistingDescription, file: file, data: data, open: true}
	default:
		title := locales.ClaudecfgSkillInstalled()
		if res.Replaced {
			title = locales.ClaudecfgSkillReplaced()
		}
		message := locales.ClaudecfgSkillInstalledMessage(res.Name)
		if !res.Enabled {
			message = locales.ClaudecfgSkillInstalledDisabled(res.Name)
		}
		p.say(title, message)
		p.reloadSkills()
	}
}

func (p *Page) skillsPage(c *ui.Context) {
	s := &p.skills
	pageTitle(c, "Skills", p.back, nil)
	body(c, "skills", func() {
		widget.Group(c, "", "", func(l *widget.List) {
			summary := locales.ClaudecfgSkillPick()
			if s.importing {
				summary = locales.ClaudecfgSkillInstalling()
			}
			item(l, locales.ClaudecfgSkillImport(), summary, func() {
				widget.SmallPrimaryButton(c, locales.ClaudecfgSkillChooseFile()).Disabled(s.importing).OnClick(p.pickZip)
			})
		})
		p.userSkills(c)
		p.syncedSkills(c)
	})
	p.skillDialogs(c)
}

// userSkillsFooter 是用户安装那一组的说明：装在哪（files.skills）；能单独启停 Skill（caps.skill_toggle）时再说停用的后果。
func userSkillsFooter(h sessionproto.HarnessInfo) string {
	toggle := ""
	if h.Caps.SkillToggle {
		toggle = locales.ClaudecfgSkillsToggleNote(h.Names.Short)
	}
	return strings.TrimSpace(locales.ClaudecfgSkillsUserFooter(h.Files.Skills, toggle))
}

// readonlySkillsHeader 是只读的那一组（count 个）的标题和说明：工具描述有账号的网站（names.site）时是账号同步来的，在那个网站上管；
// 没有时是别的目录里的，说明列出描述里的只读目录（files.readonly_skills），没有就不说。
func readonlySkillsHeader(h sessionproto.HarnessInfo, count int) (title, footer string) {
	switch {
	case h.Names.Site != "":
		return locales.ClaudecfgSkillsSynced(count), managedOn(h.Names.Site)
	case len(h.Files.ReadonlySkills) > 0:
		dirs := strings.Join(h.Files.ReadonlySkills, locales.ClaudecfgListSeparator())
		return locales.ClaudecfgSkillsOther(count), locales.ClaudecfgSkillsReadonlyFooter(dirs)
	}
	return locales.ClaudecfgSkillsOther(count), ""
}

func (p *Page) userSkills(c *ui.Context) {
	s := &p.skills
	widget.Group(c, locales.ClaudecfgSkillsUser(p.userSkillCount()), userSkillsFooter(p.harness()), func(l *widget.List) {
		if s.load.render(l, locales.ClaudecfgSkillsLoadFailed(), p.reloadSkills) || s.data == nil {
			return
		}
		if len(s.data.User) == 0 {
			emptyRow(l, locales.ClaudecfgSkillsEmpty(), locales.ClaudecfgSkillsEmptyHint())
		}
		for _, sk := range s.data.User {
			ui.Column(c.Key(sk.Name)).Children(func() { p.skillRow(l, sk) })
		}
	})
}

// syncedSkills 是别处管的技能（账号同步、工作区或插件带的），只列出来。
func (p *Page) syncedSkills(c *ui.Context) {
	s := &p.skills
	if s.data == nil || len(s.data.Synced) == 0 {
		return
	}
	title, footer := readonlySkillsHeader(p.harness(), len(s.data.Synced))
	widget.Group(c, title, footer, func(l *widget.List) {
		for _, sk := range s.data.Synced {
			item(l, sk.Name, orNone(sk.Description), func() {
				if !sk.Enabled {
					ui.Text(c, locales.ClaudecfgSkillDisabled()).FontSize(widget.SizeBodyM).TextColor(widget.Of(c).Tertiary)
				}
			})
		}
	})
}

func (p *Page) userSkillCount() int {
	if p.skills.data == nil {
		return 0
	}
	return len(p.skills.data.User)
}

func orNone(s string) string {
	if s == "" {
		return locales.ClaudecfgSkillNoDescription()
	}
	return s
}

func (p *Page) skillRow(l *widget.List, sk coreapi.Skill) {
	c := l.Context()
	title := sk.Name
	if sk.Title != "" && sk.Title != sk.Name {
		title = locales.ClaudecfgSkillTitle(sk.Title, sk.Name)
	}
	summary := clipLine(orNone(sk.Description), 90)
	if !sk.Valid {
		summary = locales.ClaudecfgSkillMissingFile()
	}
	item(l, title, summary, func() {
		description := orNone(sk.Description)
		if !sk.Valid {
			description = locales.ClaudecfgSkillMissingFileDetail()
		}
		widget.SmallButton(c, locales.ClaudecfgSkillDetails()).Label(locales.ClaudecfgSkillDetailsOf(sk.Name)).OnClick(func() { p.skills.showing = &notice{title: sk.Name, message: description, open: true} })
		widget.SmallDangerButton(c, locales.CommonDelete()).Label(locales.ClaudecfgDeleteItem(sk.Name)).Disabled(p.skills.working).OnClick(func() { p.skills.deleting = &sk })
		if p.harness().Caps.SkillToggle {
			on := sk.Enabled
			if widget.Switch(c, &on).Label(locales.ClaudecfgEnableItem(sk.Name)).Disabled(p.skills.working).Changed() {
				p.toggleSkill(sk, on)
			}
		}
	})
}

func (p *Page) toggleSkill(sk coreapi.Skill, on bool) {
	if p.skills.working {
		return
	}
	p.skills.working = true
	stay := p.skills.scope
	p.async(func(ctx context.Context) func() {
		err := p.opts.Core.SetSkillEnabled(ctx, sk, on)
		return func() {
			if stay.Alive() {
				p.skills.working = false
			}
			if err != nil {
				title := locales.ClaudecfgSkillDisableFailed()
				if on {
					title = locales.ClaudecfgSkillEnableFailed()
				}
				p.failed(title, err)
			}
			p.reloadSkills()
		}
	})
}

func (p *Page) skillDialogs(c *ui.Context) {
	s := &p.skills
	if pz := s.pending; pz != nil {
		message := locales.ClaudecfgSkillReplaceMessage(pz.name)
		if alert(c, &pz.open, locales.ClaudecfgSkillReplaceTitle(), message, widget.Destructive, locales.CommonCancel(), locales.ClaudecfgSkillReplace()) == 1 {
			s.importing = true
			p.async(func(ctx context.Context) func() {
				res, err := p.opts.Core.ImportSkill(ctx, pz.file, pz.data, true)
				return func() { p.installed(pz.file, pz.data, res, err) }
			})
		}
		if !pz.open {
			s.pending = nil
		}
	}
	if d := s.deleting; d != nil {
		open := true
		switch alert(c, &open, locales.ClaudecfgSkillDeleteTitle(), locales.ClaudecfgSkillDeleteMessage(d.Name), widget.Destructive,
			locales.CommonCancel(), locales.CommonDelete()) {
		case 1:
			if s.working {
				break
			}
			name := d.Name
			s.working = true
			stay := s.scope
			p.async(func(ctx context.Context) func() {
				err := p.opts.Core.DeleteSkill(ctx, name)
				return func() {
					if stay.Alive() {
						p.skills.working = false
					}
					if err != nil {
						p.failed(locales.ClaudecfgDeleteFailed(), err)
					}
					p.reloadSkills()
				}
			})
		}
		if !open {
			s.deleting = nil
		}
	}
	if n := s.showing; n != nil {
		alert(c, &n.open, n.title, n.message, widget.Recommend, locales.CommonClose())
		if !n.open {
			s.showing = nil
		}
	}
}
