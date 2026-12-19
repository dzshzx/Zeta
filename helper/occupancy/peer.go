package occupancy

import "strings"

// ResolveClaudePeer 按 PID（校验 procStart 防 PID 复用）或对等来源套接字（uds:<sock>）
// 反查存活的 Claude Code 会话号与展示名；不按易变的自动派生会话名反查。
func (m *Manager) ResolveClaudePeer(pid int, procStart, from string) (sessionID, displayName string) {
	if m == nil {
		return "", ""
	}
	sock := strings.TrimPrefix(strings.TrimSpace(from), "uds:")
	wantStart := strings.TrimSpace(procStart)
	holders := m.scanClaude(ScanOptions{})
	if pid > 0 {
		for _, h := range holders {
			if h.Delegated || h.PID != pid {
				continue
			}
			if wantStart != "" && h.Start != wantStart {
				continue
			}
			return h.Session, strings.TrimSpace(h.Name)
		}
	}
	if sock != "" {
		for _, h := range holders {
			if h.Delegated {
				continue
			}
			if h.MessagingSocket != "" && h.MessagingSocket == sock {
				return h.Session, strings.TrimSpace(h.Name)
			}
		}
	}
	return "", ""
}

// LiveClaudePeers 返回本机已监听原生会话互通套接字（cc-socks）的在线 Claude Code 会话号集合。
func (m *Manager) LiveClaudePeers() map[string]bool {
	if m == nil {
		return nil
	}
	holders := m.scanClaude(ScanOptions{})
	if len(holders) == 0 {
		return nil
	}
	out := make(map[string]bool, len(holders))
	for _, h := range holders {
		if h.Delegated {
			continue
		}
		if h.Session != "" && h.MessagingSocket != "" && h.PeerProtocol >= 1 {
			out[h.Session] = true
		}
	}
	return out
}

// PeerOccupancy 单次扫描本机占用，同时返回原生可达的在线 Claude Code 会话集合与被外部终端占用的会话集合。
func (m *Manager) PeerOccupancy() (liveClaude, external map[string]bool) {
	if m == nil {
		return nil, nil
	}
	liveClaude, external = map[string]bool{}, map[string]bool{}
	for _, h := range m.scanHolders(ScanOptions{WithHost: true}) {
		if h.Session == "" || h.Delegated {
			continue
		}
		if h.MessagingSocket != "" && h.PeerProtocol >= 1 {
			liveClaude[h.Session] = true
		}
		if !h.OwnHost {
			external[h.Session] = true
		}
	}
	return liveClaude, external
}
