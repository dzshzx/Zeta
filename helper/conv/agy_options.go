package conv

import (
	"encoding/json"
	"errors"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func (c *Conversation) listArtifacts() []agystore.ArtifactInfo {
	if !c.isAgy() || c.session == "" || c.deps.Artifacts == nil {
		return []agystore.ArtifactInfo{}
	}
	list := c.deps.Artifacts(c.session)
	if list == nil {
		return []agystore.ArtifactInfo{}
	}
	return list
}

func (c *Conversation) readArtifact(name string) (agystore.ArtifactContent, error) {
	if !c.isAgy() || c.session == "" || c.deps.ReadArtifact == nil {
		return agystore.ArtifactContent{}, errors.New("当前对话没有可读取的产物")
	}
	return c.deps.ReadArtifact(c.session, name)
}

func (c *Conversation) setSwarmSeed(raw json.RawMessage) {
	c.swarmSeed = seedSteps(raw)
}

func swarmOf(seed []*transcript.Step, items []*transcript.Item) *agystore.SwarmState {
	var st *agystore.SwarmState
	for _, step := range seed {
		if step != nil && step.Kind == transcript.StepTool && step.Name == "swarm" {
			st = agystore.ApplySwarmCall(st, step.Input, step.Result)
		}
	}
	for _, it := range items {
		if it == nil || it.Kind != transcript.KindWork {
			continue
		}
		for _, step := range it.Steps {
			if step == nil || step.Kind != transcript.StepTool || step.Name != "swarm" {
				continue
			}
			st = agystore.ApplySwarmCall(st, step.Input, step.Result)
		}
	}
	return agystore.CloneSwarm(st)
}
