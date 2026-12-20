// record：把工具交出的额度读数记进读数文件，供周期额度估算使用。
// 复用 helper/accounts.ParseQuotaPayload 与 SnapshotReadingEntries 消除重复解析器，经 helper/reading 写入文件。
package usagestats

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/reading"
)

// runRecord 是 usage record：读 stdin、解析额度载荷并记入 --account 显式指定的来源读数文件。
// 未指定 --account 时报错（零 Claude 实时探针回退）；非认得的额度 JSON 返回 reading.ErrNotReading。
func runRecord(args *Args, stdin io.Reader, now time.Time) error {
	data, err := io.ReadAll(stdin)
	if err != nil {
		return err
	}
	snap, err := accounts.ParseQuotaPayload(data, now)
	if err != nil {
		if errors.Is(err, accounts.ErrNotUsage) {
			return reading.ErrNotReading
		}
		return err
	}
	tool, name, err := resolveRecordTarget(args)
	if err != nil {
		return err
	}
	entries := accounts.SnapshotReadingEntries(tool, name, "", snap)
	for _, entry := range entries {
		if _, err := reading.Append(args.DataDir, entry, now); err != nil {
			return err
		}
	}
	return nil
}

func resolveRecordTarget(args *Args) (tool, name string, err error) {
	raw := strings.TrimSpace(args.Account)
	if raw == "" {
		return "", "", errors.New("record: 请通过 --account 显式指定目标账号（如 agy:agy-a、codex:codex-a）")
	}
	t, a, ok := parseSourceKey(raw)
	if !ok {
		return "", "", fmt.Errorf("record: 不是账号名: '%s'", args.Account)
	}
	return t, a, nil
}
