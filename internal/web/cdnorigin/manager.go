package cdnorigin

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/network"
)

type originServer struct {
	http    *http.Server
	handler atomic.Pointer[http.Handler]
}

type Manager struct {
	mu     sync.Mutex
	config CdnOriginConfig
	server *originServer
	closed bool
}

func (m *Manager) Start(ctx context.Context) error {
	var record model.Setting
	err := database.GetDB().WithContext(ctx).Where("key = ?", settingsKey).First(&record).Error
	if database.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var config CdnOriginConfig
	if err := json.Unmarshal([]byte(record.Value), &config); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.config = config
	return m.apply(ctx, config, false)
}

func (m *Manager) Save(ctx context.Context, config CdnOriginConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.apply(ctx, config, true)
}

func (m *Manager) View(ctx context.Context) (CdnOriginView, error) {
	inbounds, err := listInbounds(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	config := m.config
	config.Rules = append([]CdnOriginRule{}, config.Rules...)
	return CdnOriginView{Config: config, Inbounds: inbounds, Running: m.server != nil}, err
}

func (m *Manager) apply(ctx context.Context, config CdnOriginConfig, persist bool) error {
	if m.closed {
		return errors.New("the CDN origin server is shutting down")
	}
	next, err := prepareConfig(ctx, config, m.config, persist)
	if err != nil {
		return err
	}

	previous := m.server
	var nextServer *originServer
	var listener net.Listener
	if len(next.Rules) > 0 {
		nextServer = previous
		if nextServer == nil || next.Port != m.config.Port {
			listener, err = (&net.ListenConfig{}).Listen(ctx, "tcp", ":"+strconv.Itoa(next.Port))
			if err != nil {
				return err
			}
			nextServer = &originServer{}
			nextServer.http = &http.Server{
				ReadHeaderTimeout: 10 * time.Second,
				IdleTimeout:       90 * time.Second,
				Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					(*nextServer.handler.Load()).ServeHTTP(w, r)
				}),
			}
		}
	}

	if persist {
		if err := persistConfig(ctx, next); err != nil {
			if listener != nil {
				_ = listener.Close()
			}
			return err
		}
	}

	if nextServer != nil {
		handler := newOriginHandler(next.Rules, readInbound, websiteTransport())
		nextServer.handler.Store(&handler)
	}
	m.config, m.server = next, nextServer
	if listener != nil {
		listener = network.NewLimitListener(listener, network.MaxPanelConns, network.MaxPanelConns)
		go network.ServeHTTP(nextServer.http, listener, "CDN origin server")
	}
	if previous != nil && previous != nextServer {
		_ = previous.http.Close()
	}
	return nil
}

func persistConfig(ctx context.Context, config CdnOriginConfig) error {
	value, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return database.GetDB().WithContext(ctx).Where("key = ?", settingsKey).
		Assign(model.Setting{Value: string(value)}).
		FirstOrCreate(&model.Setting{Key: settingsKey}).Error
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	if m.server != nil {
		_ = m.server.http.Close()
		m.server = nil
	}
}
