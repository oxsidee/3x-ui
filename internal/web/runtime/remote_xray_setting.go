package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const remoteProbeTimeout = 40 * time.Second

type RemoteXraySetting struct {
	Template string
	TestURL  string
}

type RemoteOutboundTest struct {
	Success bool   `json:"success"`
	Delay   int64  `json:"delay"`
	Error   string `json:"error"`
}

func (r *Remote) GetXraySetting(ctx context.Context) (*RemoteXraySetting, error) {
	env, err := r.do(ctx, http.MethodPost, "panel/api/xray/", nil)
	if err != nil {
		return nil, err
	}
	var wrapped string
	if err := json.Unmarshal(env.Obj, &wrapped); err != nil {
		return nil, fmt.Errorf("decode xray setting: %w", err)
	}
	var payload struct {
		XraySetting     json.RawMessage `json:"xraySetting"`
		OutboundTestURL string          `json:"outboundTestUrl"`
	}
	if err := json.Unmarshal([]byte(wrapped), &payload); err != nil {
		return nil, fmt.Errorf("decode xray setting: %w", err)
	}
	if len(payload.XraySetting) == 0 {
		return nil, fmt.Errorf("node returned an empty xray template")
	}
	return &RemoteXraySetting{Template: string(payload.XraySetting), TestURL: payload.OutboundTestURL}, nil
}

func (r *Remote) SaveXraySetting(ctx context.Context, setting RemoteXraySetting) error {
	form := url.Values{}
	form.Set("xraySetting", setting.Template)
	form.Set("outboundTestUrl", setting.TestURL)
	_, err := r.doWithin(ctx, remoteProbeTimeout, http.MethodPost, "panel/api/xray/update", form)
	return err
}

func (r *Remote) TestOutbound(ctx context.Context, outbound, allOutbounds string) (*RemoteOutboundTest, error) {
	form := url.Values{}
	form.Set("outbound", outbound)
	form.Set("allOutbounds", allOutbounds)
	form.Set("mode", "http")
	env, err := r.doWithin(ctx, remoteProbeTimeout, http.MethodPost, "panel/api/xray/testOutbound", form)
	if err != nil {
		return nil, err
	}
	var result RemoteOutboundTest
	if err := json.Unmarshal(env.Obj, &result); err != nil {
		return nil, fmt.Errorf("decode outbound test: %w", err)
	}
	return &result, nil
}
