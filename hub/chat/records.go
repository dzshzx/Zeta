package chat

import (
	"cmp"
	"slices"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// CrewGroup 是一个工作组的显示安排。Hidden 只影响渲染，原始步骤仍用来接收增量。
type CrewGroup struct {
	Workflows []string `json:"workflows,omitempty"`
	Swarm     bool     `json:"swarm,omitempty"`
	Hidden    []string `json:"hidden,omitempty"`
}

func (g CrewGroup) Visible(it items.Item) items.Item {
	if len(g.Hidden) > 0 {
		it.Steps = slices.DeleteFunc(slices.Clone(it.Steps), func(s items.Step) bool { return slices.Contains(g.Hidden, s.ID) })
	}
	return it
}

type recordKey struct{ items, tasks, tree, swarm uint64 }

func (c *Conversation) recordsLocked() map[string]CrewGroup {
	r := c.revs
	key := recordKey{r.RecordSteps, r.Tasks, r.AgentTree, r.Swarm}
	if key != c.recordKey {
		c.recordKey = key
		c.records = c.state.crewGroups(c.items)
	}
	return c.records
}

func (s State) crewGroups(list []items.Item) map[string]CrewGroup {
	runs := map[string][]string{}
	s.eachWorkflow(func(r coreapi.WorkflowRunSummary, t *tasks.Task) {
		id, step := workflowID(r, t), r.ToolUseID
		if t != nil {
			step = cmp.Or(step, t.ToolUseID)
		}
		if step != "" {
			runs[step] = append(runs[step], id)
		}
	})
	team := s.Swarm != nil && len(s.Swarm.Members) > 0
	if !team && len(runs) == 0 {
		return nil
	}
	out := map[string]CrewGroup{}
	placed := false
	for _, it := range list {
		var g CrewGroup
		for _, step := range it.Steps {
			if ids := runs[step.ID]; len(ids) > 0 {
				g.Workflows = append(g.Workflows, ids...)
				if len(it.Steps) == 1 {
					g.Hidden = append(g.Hidden, step.ID)
				}
			} else if team && successfulAdd(step) {
				// 首次建队留一行，后来加成员只去掉重复的步骤。
				if !placed {
					g.Swarm = true
					placed = true
				}
				g.Hidden = append(g.Hidden, step.ID)
			}
		}
		if len(g.Workflows) > 0 || len(g.Hidden) > 0 {
			out[it.ID] = g
		}
	}
	return out
}

func containsSteps(list []items.Item) bool {
	return slices.ContainsFunc(list, func(it items.Item) bool { return len(it.Steps) > 0 })
}

// 仅更新工具的进度、结果或耗时时，不用遍历历史、重发记录行。
func changesRecordSteps(before []items.Step, patch items.StepPatch) bool {
	if len(patch.Append) > 0 {
		return true
	}
	for _, u := range patch.Updates {
		prev := before[u.Index]
		if prev.ID != u.Step.ID || successfulAdd(prev) != successfulAdd(u.Step) {
			return true
		}
	}
	return false
}

// 加人失败时要保留步骤卡上的错误，未完成时也还没有可替代的记录。
func successfulAdd(step items.Step) bool { return step.Swarm && step.Status == items.ToolSuccess }
