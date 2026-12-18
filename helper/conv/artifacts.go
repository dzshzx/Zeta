package conv

import (
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func (c *Conversation) listArtifacts() []sessionproto.ArtifactInfo {
	artifacts := c.tool().Artifacts
	if c.session == "" || artifacts == nil {
		return []sessionproto.ArtifactInfo{}
	}
	list := artifacts(c.session)
	if list == nil {
		return []sessionproto.ArtifactInfo{}
	}
	return list
}

func (c *Conversation) readArtifact(name string) (sessionproto.ArtifactContent, error) {
	read := c.tool().ReadArtifact
	if c.session == "" || read == nil {
		return sessionproto.ArtifactContent{}, locales.Err("errNoArtifacts")
	}
	return read(c.session, name, c.cwd, c.deps.Store.Home)
}
