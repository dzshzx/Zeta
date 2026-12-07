// record：把工具交出的额度读数记进读数文件，供周期额度估算使用。
// 复用 helper/accounts.ParseQuotaPayload 与 SnapshotReadingEntries 消除重复解析器，经 helper/reading 落盘。
package usagestats

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/claudeswitch"
	"github.com/dzshzx/Zeta/helper/reading"
)

// runRecord 是 usage record：读 stdin、解析额度载荷并记入对应账号的读数文件。
// 读数属于 --account 指定的来源，未指定时归本进程当前的 Claude 账号（currentAccount）。
// 没有有效窗口、读数未变化或当前是非账号目标时正常返回 nil；非认得的额度 JSON 返回 reading.ErrNotReading。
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
	tool, name, acctID, target, err := resolveRecordTarget(args)
	if err != nil || target {
		return err
	}
	entries := accounts.SnapshotReadingEntries(tool, name, acctID, snap)
	for _, entry := range entries {
		if _, err := reading.Append(args.DataDir, entry, now); err != nil {
			return err
		}
	}
	return nil
}

func resolveRecordTarget(args *Args) (tool, name, acctID string, target bool, err error) {
	if args.Account != "" {
		t, a, ok := parseSourceKey(args.Account)
		if !ok {
			return "", "", "", false, fmt.Errorf("record: 不是账号名: '%s'", args.Account)
		}
		return t, a, "", false, nil
	}
	name, target = currentAccount()
	if target {
		return acctlog.ToolClaude, name, "", true, nil
	}
	if !isAccountName(name) {
		return "", "", "", false, fmt.Errorf("record: 不是账号名: '%s'", name)
	}
	if home, herr := os.UserHomeDir(); herr == nil {
		acctID = claudeswitch.CurrentAccountID(home)
	}
	return acctlog.ToolClaude, name, acctID, false, nil
}
