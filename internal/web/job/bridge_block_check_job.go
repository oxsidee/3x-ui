package job

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/cascade"
)

type BridgeBlockCheckJob struct {
	ctx          context.Context
	settings     service.SettingService
	loadSnapshot func(context.Context) (*cascade.Snapshot, error)
	client       *http.Client
	notify       func(context.Context, string, string, []int64) []int64
	running      sync.Mutex
}

func NewBridgeBlockCheckJob(ctx context.Context, notify func(context.Context, string, string, []int64) []int64) *BridgeBlockCheckJob {
	return &BridgeBlockCheckJob{
		ctx:          ctx,
		loadSnapshot: cascade.NewEngine(nil).LoadRoutingSnapshot,
		client:       &http.Client{Timeout: 10 * time.Second},
		notify:       notify,
	}
}

func (j *BridgeBlockCheckJob) Run() {
	if !j.running.TryLock() {
		return
	}
	defer j.running.Unlock()

	enabled, err := j.settings.GetBridgeBlockCheckEnabled()
	if err != nil {
		logger.Warning("bridge block check: read setting:", err)
		return
	}
	if !enabled {
		return
	}
	telegram, err := j.settings.GetBridgeBlockTelegramEnabled()
	if err != nil {
		logger.Warning("bridge block check: read Telegram setting:", err)
	}
	previous, err := j.settings.GetBridgeBlockCheckState()
	if err != nil {
		logger.Warning("bridge block check: read state:", err)
		return
	}

	ctx, cancel := context.WithTimeout(j.ctx, 40*time.Second)
	snapshot, err := j.loadSnapshot(ctx)
	cancel()
	if err != nil {
		logger.Warning("bridge block check: load topology:", err)
		return
	}
	topology := cascade.BuildTopology(snapshot)
	next := make(map[int]service.BridgeBlockState, len(previous))
	type checkResult struct {
		blocked bool
		err     error
	}
	results := make(map[string]checkResult)
	if j.ctx.Err() != nil {
		return
	}
	for _, node := range snapshot.Nodes {
		state, known := previous[node.Id]
		if topology.Roles[node.Id] != cascade.RoleBridge && !(known && snapshot.NodeErrors[node.Id] != "") {
			continue
		}
		target := strings.ToLower(strings.TrimSpace(node.Address))
		if state.Address != target {
			state = service.BridgeBlockState{Address: target}
		}
		next[node.Id] = state
	}
	for _, node := range snapshot.Nodes {
		if j.ctx.Err() != nil {
			break
		}
		state, known := next[node.Id]
		target := state.Address
		if !known || !node.Enable || target == "" {
			continue
		}
		result, checked := results[target]
		if !checked {
			result.blocked, result.err = j.isBlocked(target)
			results[target] = result
			if result.err != nil {
				logger.Warning("bridge block check:", target, result.err)
			}
		}
		if result.err != nil {
			continue
		}
		if !result.blocked {
			state.Notified = nil
		} else if telegram {
			ctx, cancel := context.WithTimeout(j.ctx, 30*time.Second)
			state.Notified = j.notify(ctx, node.Name, target, slices.Clone(state.Notified))
			cancel()
		}
		next[node.Id] = state
	}
	if maps.EqualFunc(previous, next, func(a, b service.BridgeBlockState) bool {
		return a.Address == b.Address && slices.Equal(a.Notified, b.Notified)
	}) {
		return
	}
	if err := j.settings.SetBridgeBlockCheckState(next); err != nil {
		logger.Warning("bridge block check: save state:", err)
	}
}

func (j *BridgeBlockCheckJob) isBlocked(target string) (bool, error) {
	query := url.Values{"target": {target}}
	req, err := http.NewRequestWithContext(j.ctx, http.MethodGet, "https://cheburcheck.ru/api/v1/check?"+query.Encode(), nil)
	if err != nil {
		return false, err
	}
	resp, err := j.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("CheburCheck returned HTTP %d", resp.StatusCode)
	}
	const responseLimit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		return false, err
	}
	if len(body) > responseLimit {
		return false, errors.New("CheburCheck response is too large")
	}
	var result struct {
		Blocked *bool `json:"blocked"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return false, err
	}
	if result.Blocked == nil {
		return false, errors.New("CheburCheck response has no blocked status")
	}
	return *result.Blocked, nil
}
