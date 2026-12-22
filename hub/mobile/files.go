package mobile

import (
	"context"
	"errors"
	"time"

	"github.com/dzshzx/Zeta/hub"
)

const fileDownloadTimeout = 5 * time.Minute

type fileStatParams struct {
	Backend string `json:"backend"`
	Path    string `json:"path"`
}

type fileReadParams struct {
	Backend string `json:"backend"`
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
}

type fileDownloadParams struct {
	Backend  string `json:"backend"`
	Path     string `json:"path"`
	Local    string `json:"local"`
	Limit    int64  `json:"limit"`
	Document string `json:"document"`
}

type fileArchiveEntryParams struct {
	Backend string `json:"backend"`
	Path    string `json:"path"`
	Entry   string `json:"entry"`
	Local   string `json:"local"`
	Limit   int64  `json:"limit"`
}

type fileDownloadReply struct {
	Bytes int64 `json:"bytes"`
}

func (c *Core) fileClient(backend string) (fc hub.FileClient, err error) {
	if !c.doOK(func() { fc = c.hub.FileClient(backend) }) {
		return fc, errClosed
	}
	return fc, nil
}

func init() {
	blocking("files.ls", func(c *Core, p fileStatParams) (any, error) {
		if p.Path == "" {
			return nil, errors.New("path required")
		}
		fc, err := c.fileClient(p.Backend)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
		defer cancel()
		return fc.ListDir(ctx, p.Path)
	})

	blocking("files.stat", func(c *Core, p fileStatParams) (any, error) {
		if p.Path == "" {
			return nil, errors.New("path required")
		}
		fc, err := c.fileClient(p.Backend)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
		defer cancel()
		return fc.Stat(ctx, p.Path)
	})

	blocking("files.read", func(c *Core, p fileReadParams) (any, error) {
		if p.Path == "" {
			return nil, errors.New("path required")
		}
		fc, err := c.fileClient(p.Backend)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
		defer cancel()
		return fc.ReadText(ctx, p.Path, p.Bytes)
	})

	blocking("files.download", func(c *Core, p fileDownloadParams) (any, error) {
		if p.Path == "" || p.Local == "" {
			return nil, errors.New("path and local required")
		}
		fc, err := c.fileClient(p.Backend)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), fileDownloadTimeout)
		defer cancel()
		if p.Document != "" {
			fc = fc.HTMLAssets(p.Document)
			p.Limit = hub.MaxPreviewFileBytes
		}
		n, err := fc.DownloadTo(ctx, p.Path, p.Local, p.Limit, nil)
		if err != nil {
			return nil, err
		}
		return fileDownloadReply{Bytes: n}, nil
	})

	blocking("files.archive_ls", func(c *Core, p fileStatParams) (any, error) {
		if p.Path == "" {
			return nil, errors.New("path required")
		}
		fc, err := c.fileClient(p.Backend)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
		defer cancel()
		return fc.ListArchive(ctx, p.Path)
	})

	blocking("files.archive_entry", func(c *Core, p fileArchiveEntryParams) (any, error) {
		if p.Path == "" || p.Entry == "" || p.Local == "" {
			return nil, errors.New("path, entry and local required")
		}
		fc, err := c.fileClient(p.Backend)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), fileDownloadTimeout)
		defer cancel()
		limit := p.Limit
		if limit <= 0 || limit > hub.MaxPreviewFileBytes {
			limit = hub.MaxPreviewFileBytes
		}
		n, err := fc.DownloadArchiveEntryTo(ctx, p.Path, p.Entry, p.Local, limit, nil)
		if err != nil {
			return nil, err
		}
		return fileDownloadReply{Bytes: n}, nil
	})
}
