package harnesscfg

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// Skills：工具的 Skill 目录（工具描述的 files.skills）下每个含 SKILL.md 的文件夹是一个 Skill。能单独启停的（caps.skill_toggle），
// 开关写进工具自己的设置，文件不动。其他目录或插件提供的只读 Skill 只列出来。

type skillsState struct {
	data      *coreapi.Skills
	load      loadState
	importing bool
	working   bool
	scope     *async.Scope
	pending   *pendingZip // 已经有同名的，正问着替换不替换
	deleting  *coreapi.Skill
	deleteAsk bool
	showing   *notice // 看说明
}

type skillsKey struct {
	data      *coreapi.Skills
	load      loadKey
	importing bool
	working   bool
	pending   *pendingZip
	deleting  *coreapi.Skill
	deleteAsk bool
}

func (s *skillsState) key() skillsKey {
	return skillsKey{s.data, s.load.key(), s.importing, s.working, s.pending, s.deleting, s.deleteAsk}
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
				p.skills.load.fail(p, locales.HarnesscfgSkillsLoadFailed, err)
				return
			}
			p.skills.data = &s
			p.skills.load.succeed()
		}
	})
}

func (p *Page) pickZip() {
	p.skills.importing = true
	p.async(func(ctx context.Context) func() {
		name, data, err := p.opts.OpenZip()
		if err != nil || name == "" {
			return func() {
				p.skills.importing = false
				if err != nil {
					p.failed(locales.HarnesscfgSkillInstallFailed, err)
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
		p.failed(locales.HarnesscfgSkillInstallFailed, err)
	case res.Exists:
		p.skills.pending = &pendingZip{name: res.Name, existing: res.ExistingDescription, file: file, data: data, open: true}
	default:
		title := locales.HarnesscfgSkillInstalled
		if res.Replaced {
			title = locales.HarnesscfgSkillReplaced
		}
		name := res.Name
		message := func() string { return locales.HarnesscfgSkillInstalledMessage(name) }
		if !res.Enabled {
			message = func() string { return locales.HarnesscfgSkillInstalledDisabled(name) }
		}
		p.say(title, message)
		p.reloadSkills()
	}
}

func (p *Page) skillsPage() {
	s := &p.skills
	p.toolHeader("Skills", p.back, nil)
	widget.Body("skills", func() {
		widget.Group("", "", func(l *widget.List) {
			summary := locales.HarnesscfgSkillPick()
			if s.importing {
				summary = locales.HarnesscfgSkillInstalling()
			}
			item(l, locales.HarnesscfgSkillImport(), summary, func() {
				widget.SmallPrimaryButton(locales.HarnesscfgSkillChooseFile()).Disabled(s.importing).OnClick(viewstate.Action(p.pickZip))
			})
		})
		p.userSkills()
		p.readonlySkills()
	})
	p.skillDialogs()
}

func userSkillsFooter(h sessionproto.HarnessInfo) string {
	toggle := ""
	if h.Caps.SkillToggle {
		toggle = locales.HarnesscfgSkillsToggleNote(h.Names.Short)
	}
	return strings.TrimSpace(locales.HarnesscfgSkillsUserFooter(h.Files.Skills, toggle))
}

// readonlySkillsHeader 是只读的那一组（count 个）的标题和说明：说明列出描述里的只读目录（files.readonly_skills），没有就不说。
func readonlySkillsHeader(h sessionproto.HarnessInfo, count int) (title, footer string) {
	if len(h.Files.ReadonlySkills) > 0 {
		dirs := strings.Join(h.Files.ReadonlySkills, locales.HarnesscfgListSeparator())
		return locales.HarnesscfgSkillsOther(count), locales.HarnesscfgSkillsReadonlyFooter(dirs)
	}
	return locales.HarnesscfgSkillsOther(count), ""
}

func (p *Page) userSkills() {
	s := &p.skills
	widget.Group(locales.HarnesscfgSkillsUser(p.userSkillCount()), userSkillsFooter(p.harness()), func(l *widget.List) {
		if s.load.render(l, locales.HarnesscfgSkillsLoadFailed(), p.reloadSkills) || s.data == nil {
			return
		}
		if len(s.data.User) == 0 {
			emptyRow(l, locales.HarnesscfgSkillsEmpty(), locales.HarnesscfgSkillsEmptyHint())
		}
		for _, sk := range s.data.User {
			ui.Column().Key(sk.Name).Children(func() { p.skillRow(l, sk) })
		}
	})
}

func (p *Page) readonlySkills() {
	s := &p.skills
	if s.data == nil || len(s.data.Synced) == 0 {
		return
	}
	title, footer := readonlySkillsHeader(p.harness(), len(s.data.Synced))
	widget.Group(title, footer, func(l *widget.List) {
		for _, sk := range s.data.Synced {
			item(l, sk.Name, orNone(sk.Description), func() {
				if !sk.Enabled {
					widget.Tag(locales.HarnesscfgSkillDisabled(), widget.StatusDisabled)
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
		return locales.HarnesscfgSkillNoDescription()
	}
	return s
}

func (p *Page) skillRow(l *widget.List, sk coreapi.Skill) {
	title := sk.Name
	if sk.Title != "" && sk.Title != sk.Name {
		title = locales.HarnesscfgSkillTitle(sk.Title, sk.Name)
	}
	summary := clipLine(orNone(sk.Description), 90)
	if !sk.Valid {
		summary = locales.HarnesscfgSkillMissingFile()
	}
	item(l, title, summary, func() {
		name, desc, valid := sk.Name, sk.Description, sk.Valid
		message := func() string {
			if !valid {
				return locales.HarnesscfgSkillMissingFileDetail()
			}
			return orNone(desc)
		}
		widget.SmallButton(locales.HarnesscfgSkillDetails()).Label(locales.HarnesscfgSkillDetailsOf(sk.Name)).OnClick(viewstate.Action(func() {
			p.skills.showing = msgNotice(func() string { return name }, message)
		}))
		deleteItemButton(sk.Name, p.skills.working, func() { p.skills.deleting, p.skills.deleteAsk = &sk, true })
		if p.harness().Caps.SkillToggle {
			itemSwitch(locales.HarnesscfgEnableItem(sk.Name), sk.Enabled, p.skills.working, func(on bool) { p.toggleSkill(sk, on) })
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
				title := locales.HarnesscfgSkillDisableFailed
				if on {
					title = locales.HarnesscfgSkillEnableFailed
				}
				p.failed(title, err)
			}
			p.reloadSkills()
		}
	})
}

func (p *Page) skillDialogs() {
	s := &p.skills
	if pz := s.pending; pz != nil {
		message := locales.HarnesscfgSkillReplaceMessage(pz.name)
		widget.Confirm(&pz.open, locales.HarnesscfgSkillReplaceTitle(), message,
			widget.Action{Label: locales.HarnesscfgSkillReplace(), Style: widget.Destructive, Run: func() {
				s.importing = true
				p.async(func(ctx context.Context) func() {
					res, err := p.opts.Core.ImportSkill(ctx, pz.file, pz.data, true)
					return func() { p.installed(pz.file, pz.data, res, err) }
				})
			}})

		if !pz.open {
			s.pending = nil
		}
	}
	if d := s.deleting; d != nil {
		widget.Confirm(&s.deleteAsk, locales.HarnesscfgSkillDeleteTitle(), locales.HarnesscfgSkillDeleteMessage(d.Name),
			widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
				if s.working {
					return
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
							p.failed(locales.HarnesscfgDeleteFailed, err)
						}
						p.reloadSkills()
					}
				})
			}})
		if !s.deleteAsk {
			s.deleting = nil
		}
	}
	drawNoticeWith(&s.showing, locales.CommonClose)
}
