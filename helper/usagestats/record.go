// record：把工具交出的额度读数记进读数文件，供周期额度估算使用。
// 复用 helper/accounts.ParseQuotaPayload 与 SnapshotReadingEntries 消除重复解析器，经 helper/reading 写入文件。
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
	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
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
	name, acctID, target = currentAccount()
	if target {
		return acctlog.ToolClaude, name, "", true, nil
	}
	// 有明确账号标识但未匹配已知槽位（且默认槽位已被另一账号占用）时跳过写入，避免张冠李戴。
	if name == "" && acctID != "" {
		return acctlog.ToolClaude, "", acctID, true, nil
	}
	if !isAccountName(name) {
		return "", "", "", false, fmt.Errorf("record: 不是账号名: '%s'", name)
	}
	return acctlog.ToolClaude, name, acctID, false, nil
}

// currentAccount 返回本进程所属的名字（account.NameAt）、稳定账号 ID（非目标时）与是否为非账号目标。
func currentAccount() (name, accountID string, target bool) {
	home, err := os.UserHomeDir()
	name = account.NameAt(home)
	if err != nil {
		return name, "", false
	}
	target = account.IsTarget(home, name)
	if !target {
		accountID = claudeswitch.CurrentAccountIDForEnv(home)
		name = claudeswitch.ResolveAccountNameForEnv(home, name, accountID)
	}
	return name, accountID, target
}
