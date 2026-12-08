package conv

import (
	"errors"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// listArtifacts 是这个会话的产物；工具没有产物或还没有会话号时是空的。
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
		return sessionproto.ArtifactContent{}, errors.New("当前对话没有可读取的产物")
	}
	return read(c.session, name)
}
