package codexacct

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/locales"
)

// DefaultOpenAIBaseURL 是 OpenAI API 默认的上游地址。
const DefaultOpenAIBaseURL = "https://api.openai.com"

type relayRecord struct {
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl,omitempty"`
	Model   string `json:"model,omitempty"`
}

func relaysDir(home string) string             { return filepath.Join(stateDir(home), "relays") }
func relayConfigPath(home, name string) string { return filepath.Join(relaysDir(home), name+".json") }
func relayKeyPath(home, name string) string    { return filepath.Join(relaysDir(home), name+"-key") }

// CurrentRelay 返回当前启用的 Codex 中转名；处于官方登录或未登录时返回空串。
func CurrentRelay(home string) string {
	ds := loadDiskState(home)
	if ds.CurrentRelay == "" {
		return ""
	}
	if _, ok := readRelayRecord(home, ds.CurrentRelay); !ok {
		return ""
	}
	return ds.CurrentRelay
}

// ActiveRelayEnv 返回当前启用的 Codex 中转需注入子进程的环境变量（OPENAI_API_KEY 与非空时的 OPENAI_BASE_URL）；
// 未启用中转或密钥缺失时返回 nil。
func ActiveRelayEnv(home string) map[string]string {
	name := CurrentRelay(home)
	if name == "" {
		return nil
	}
	rec, ok := readRelayRecord(home, name)
	if !ok {
		return nil
	}
	key, err := accounts.ReadKeyFile(relayKeyPath(home, name))
	if err != nil || key == "" {
		return nil
	}
	env := map[string]string{"OPENAI_API_KEY": key}
	if base := strings.TrimSpace(rec.BaseURL); base != "" {
		env["OPENAI_BASE_URL"] = base
	}
	return env
}

// RelayDefaultModel 读取当前生效 Codex 中转的默认模型；未启用中转或未设模型时返回空串。
func RelayDefaultModel(home string) string {
	name := CurrentRelay(home)
	if name == "" {
		return ""
	}
	rec, _ := readRelayRecord(home, name)
	return strings.TrimSpace(rec.Model)
}

// SetRelayDefaultModel 修改当前生效 Codex 中转的默认模型；未启用中转时返回 false。
func SetRelayDefaultModel(home, model string) (bool, error) {
	var active bool
	err := withStateLock(home, func() error {
		name := CurrentRelay(home)
		if name == "" {
			return nil
		}
		model = strings.TrimSpace(model)
		if err := accounts.ValidRelayModel(model); err != nil {
			active = true
			return err
		}
		rec, ok := readRelayRecord(home, name)
		if !ok {
			return nil
		}
		active = true
		rec.Model = model
		return writeRelayRecord(home, rec)
	})
	return active, err
}

// ReadModelCatalog 读取生效 Codex 中转的模型目录；未启用中转时 Relay 为空。
func ReadModelCatalog(ctx context.Context, home string) (accounts.ModelCatalog, error) {
	out := accounts.ModelCatalog{Models: []accounts.RelayModel{}}
	name := CurrentRelay(home)
	if name == "" {
		return out, nil
	}
	rec, ok := readRelayRecord(home, name)
	if !ok {
		return out, nil
	}
	out.Relay = name
	out.Model = strings.TrimSpace(rec.Model)
	key, err := accounts.ReadKeyFile(relayKeyPath(home, name))
	if err != nil || key == "" {
		return out, nil
	}
	base := cmp.Or(strings.TrimSpace(rec.BaseURL), DefaultOpenAIBaseURL)
	if accounts.ValidBaseURL(base) != nil {
		return out, nil
	}
	if models, err := fetchOpenAIModels(ctx, base, key); err == nil {
		out.Models = models
	}
	return out, nil
}

// SaveRelay 添加或修改一个 OpenAI API Key 中转。
func (h *Host) SaveRelay(_ context.Context, in accounts.RelayInput) error {
	in.BaseURL = strings.TrimSpace(in.BaseURL)
	in.Key = strings.TrimSpace(in.Key)
	in.Model = strings.TrimSpace(in.Model)
	if err := validCodexRelay(in); err != nil {
		return err
	}
	return withStateLock(h.Home, func() error {
		snap := h.readStateLocked()
		existing := slices.IndexFunc(snap.Relays, func(r accounts.Relay) bool { return r.Name == in.Name }) >= 0
		switch {
		case in.Create && snap.taken[in.Name]:
			return locales.Err("errRelayNameTaken")
		case in.Create && in.Key == "":
			return locales.Err("errRelayKeyRequired")
		case !in.Create && !existing:
			return accounts.ErrRelayMissing
		}
		if in.Key != "" {
			kp := relayKeyPath(h.Home, in.Name)
			if err := atomicfile.Write(kp, []byte(in.Key+"\n"), 0o600); err != nil {
				return locales.Err("errRelayWrite", "path", kp)
			}
		}
		return writeRelayRecord(h.Home, relayRecord{
			Name:    in.Name,
			BaseURL: in.BaseURL,
			Model:   in.Model,
		})
	})
}

// RemoveRelay 删除一个未在使用中的 Codex 中转。
func (h *Host) RemoveRelay(_ context.Context, name string) error {
	return withStateLock(h.Home, func() error {
		snap := h.readStateLocked()
		i := slices.IndexFunc(snap.Relays, func(r accounts.Relay) bool { return r.Name == name })
		switch {
		case i < 0:
			return accounts.ErrRelayMissing
		case snap.Relays[i].Current:
			return accounts.ErrRelayInUse
		}
		for _, p := range []string{relayConfigPath(h.Home, name), relayKeyPath(h.Home, name)} {
			if !accounts.Removed(p) {
				return locales.Err("errRelayWrite", "path", p)
			}
		}
		return nil
	})
}

// RelayModels 请求 <baseUrl>/v1/models（默认 https://api.openai.com）拉取可用模型列表。
func (h *Host) RelayModels(ctx context.Context, q accounts.ModelsQuery) ([]accounts.RelayModel, error) {
	q.BaseURL, q.Key, q.Name = strings.TrimSpace(q.BaseURL), strings.TrimSpace(q.Key), strings.TrimSpace(q.Name)
	if q.Name != "" && !validAccountName(q.Name) {
		return nil, accounts.ErrRelayMissing
	}
	if q.BaseURL == "" && q.Name != "" {
		if rec, ok := readRelayRecord(h.Home, q.Name); ok {
			q.BaseURL = strings.TrimSpace(rec.BaseURL)
		}
	}
	base := cmp.Or(q.BaseURL, DefaultOpenAIBaseURL)
	if err := accounts.ValidBaseURL(base); err != nil {
		return nil, err
	}
	key := q.Key
	if key == "" {
		if q.Name == "" {
			return nil, locales.Err("errModelsNoKey")
		}
		var err error
		key, err = accounts.ReadKeyFile(relayKeyPath(h.Home, q.Name))
		if err != nil || key == "" {
			return nil, locales.Err("errModelsNoKey")
		}
	}
	return fetchOpenAIModels(ctx, base, key)
}

func fetchOpenAIModels(ctx context.Context, baseURL, key string) ([]accounts.RelayModel, error) {
	body, err := accounts.FetchModelsJSON(ctx, openaiModelsEndpoint(baseURL), map[string]string{
		"Authorization": "Bearer " + key,
	})
	if err != nil {
		return nil, err
	}
	models, err := parseOpenAIModels(body)
	if err != nil {
		return nil, err
	}
	return accounts.FilterReflectedModels(models, key), nil
}

func openaiModelsEndpoint(baseURL string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	if strings.HasSuffix(trimmed, "/v1") {
		return trimmed + "/models"
	}
	return trimmed + "/v1/models"
}

func parseOpenAIModels(body []byte) ([]accounts.RelayModel, error) {
	var payload struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, locales.Err("errModelsNotJSON")
	}
	out := make([]accounts.RelayModel, 0, len(payload.Data))
	seen := map[string]bool{}
	for _, m := range payload.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, accounts.RelayModel{
			ID:          id,
			DisplayName: cmp.Or(strings.TrimSpace(m.DisplayName), id),
		})
	}
	slices.SortFunc(out, func(a, b accounts.RelayModel) int {
		return strings.Compare(strings.ToLower(a.ID), strings.ToLower(b.ID))
	})
	return out, nil
}

func validCodexRelay(in accounts.RelayInput) error {
	if !validAccountName(in.Name) {
		return locales.Err("errAgyRelayName")
	}
	if in.BaseURL != "" {
		if err := accounts.ValidBaseURL(in.BaseURL); err != nil {
			return err
		}
	}
	if err := accounts.ValidRelayModel(in.Model); err != nil {
		return err
	}
	if strings.ContainsAny(in.Key, "\r\n") {
		return locales.Err("errRelayKey")
	}
	return nil
}

func listRelayNames(home string) []string {
	entries, err := os.ReadDir(relaysDir(home))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if name, ok := strings.CutSuffix(e.Name(), ".json"); ok && validAccountName(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func readRelayRecord(home, name string) (relayRecord, bool) {
	data, err := os.ReadFile(relayConfigPath(home, name))
	if err != nil {
		return relayRecord{}, false
	}
	var rec relayRecord
	if json.Unmarshal(data, &rec) != nil {
		return relayRecord{}, false
	}
	rec.Name = cmp.Or(rec.Name, name)
	return rec, true
}

func writeRelayRecord(home string, rec relayRecord) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	p := relayConfigPath(home, rec.Name)
	if err := atomicfile.Write(p, data, 0o600); err != nil {
		return locales.Err("errRelayWrite", "path", p)
	}
	return nil
}

func loadRelays(home string, names []string, active string) []accounts.Relay {
	out := make([]accounts.Relay, 0, len(names))
	for _, name := range names {
		rec, ok := readRelayRecord(home, name)
		if !ok {
			continue
		}
		out = append(out, accounts.Relay{
			Name:    name,
			BaseURL: rec.BaseURL,
			Model:   rec.Model,
			Current: name == active,
		})
	}
	return out
}
