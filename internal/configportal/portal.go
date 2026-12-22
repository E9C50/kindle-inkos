package configportal

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kindle-inkos/internal/config"
	"kindle-inkos/internal/providers"
)

//go:embed portal.html
var portalHTML string

type Hooks struct {
	GetConfig     func() *config.Config
	ApplyConfig   func(cfg *config.Config) error
	OnCoverChange func()
}

type Portal struct {
	mu           sync.Mutex
	hooks        Hooks
	srv          *http.Server
	running      bool
	port         int
	agVerifiers  map[string]string
}

func New(hooks Hooks, port int) *Portal {
	if port <= 0 {
		port = 8088
	}
	return &Portal{hooks: hooks, port: port, agVerifiers: map[string]string{}}
}

func (p *Portal) Port() int { return p.port }

func (p *Portal) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// Mount registers all Web Config Portal routes on an existing ServeMux (used by simulator).
func (p *Portal) Mount(mux *http.ServeMux, prefix string) {
	mux.HandleFunc(prefix, p.handlePage)
	mux.HandleFunc("/api/config", p.handleConfig)
	mux.HandleFunc("/api/test/ssh", p.handleTestSSH)
	mux.HandleFunc("/api/test/hub", p.handleTestHub)
	mux.HandleFunc("/api/covers", p.handleCovers)
	mux.HandleFunc("/api/oauth/codex/start", p.handleCodexOAuthStart)
	mux.HandleFunc("/api/oauth/codex/poll", p.handleCodexOAuthPoll)
	mux.HandleFunc("/api/oauth/antigravity/start", p.handleAntigravityOAuthStart)
	mux.HandleFunc("/api/oauth/antigravity/exchange", p.handleAntigravityOAuthExchange)
	mux.HandleFunc("/api/auto-tokens/local", p.handleAutoTokensLocal)
	mux.HandleFunc("/api/auto-tokens/ssh", p.handleAutoTokensSSH)
}

// StartStandalone launches the built-in Kindle Wi-Fi Web Config Portal on IPv4 0.0.0.0:port
// and opens KPW3's iptables INPUT rule so phones on the same Wi-Fi can reach it immediately.
func (p *Portal) StartStandalone() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running {
		openFirewallPort(p.port)
		return nil
	}
	mux := http.NewServeMux()
	p.Mount(mux, "/")
	mux.HandleFunc("/config", p.handlePage)
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	addr := fmt.Sprintf("0.0.0.0:%d", p.port)
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		log.Printf("[Portal] tcp4 listen %s failed: %v", addr, err)
		return err
	}

	openFirewallPort(p.port)

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	p.srv = srv
	p.running = true
	go func() {
		log.Printf("[Portal] Kindle Wi-Fi Web Config Portal listening on %s (IPv4 + firewall open)", addr)
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[Portal] serve error: %v", err)
			p.mu.Lock()
			p.running = false
			p.mu.Unlock()
		}
	}()
	return nil
}

func (p *Portal) StopStandalone() {
	p.mu.Lock()
	srv := p.srv
	p.srv = nil
	p.running = false
	p.mu.Unlock()
	closeFirewallPort(p.port)
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		log.Printf("[Portal] Kindle Wi-Fi Web Config Portal stopped")
	}
}

func (p *Portal) handlePage(w http.ResponseWriter, r *http.Request) {
	log.Printf("[Portal] %s %s from %s", r.Method, r.URL.Path, r.RemoteAddr)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	_, _ = io.WriteString(w, portalHTML)
}

func (p *Portal) handleConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch r.Method {
	case http.MethodGet:
		cfg := p.hooks.GetConfig()
		_ = json.NewEncoder(w).Encode(cfg)
	case http.MethodPost:
		var incoming config.Config
		if err := json.NewDecoder(io.LimitReader(r.Body, 2*1024*1024)).Decode(&incoming); err != nil {
			http.Error(w, "JSON 解析失败: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := p.hooks.ApplyConfig(&incoming); err != nil {
			http.Error(w, "保存配置失败: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"message":"配置已保存并热加载，正在刷新 Kindle 数据"}`)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (p *Portal) handleTestSSH(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var sc config.ServerConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&sc); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	loc := p.hooks.GetConfig().Location()
	m := providers.FetchServerViaSSH(ctx, sc, loc)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(m)
}

func (p *Portal) handleTestHub(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var hub config.HubConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&hub); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg := p.hooks.GetConfig()
	client := providers.NewHTTPClient(cfg.Network)
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	bundle, err := providers.FetchHubBundle(ctx, client, hub, cfg.Location())
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      true,
		"servers": len(bundle.Servers),
		"quotas":  len(bundle.Quotas),
		"events":  len(bundle.Events),
	})
}

func (p *Portal) handleCovers(w http.ResponseWriter, r *http.Request) {
	cfg := p.hooks.GetConfig()
	coverDir := cfg.Cover.Dir
	if coverDir == "" {
		coverDir = "./covers"
	}
	_ = os.MkdirAll(coverDir, 0755)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	switch r.Method {
	case http.MethodGet:
		var names []string
		if entries, err := os.ReadDir(coverDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				ext := strings.ToLower(filepath.Ext(e.Name()))
				if ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
					names = append(names, e.Name())
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"files": names})
	case http.MethodPost:
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			http.Error(w, "解析上传失败: "+err.Error(), http.StatusBadRequest)
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "缺少 file 字段", http.StatusBadRequest)
			return
		}
		defer file.Close()
		base := filepath.Base(hdr.Filename)
		ext := strings.ToLower(filepath.Ext(base))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
			http.Error(w, "仅支持 .png / .jpg / .jpeg 图片", http.StatusBadRequest)
			return
		}
		dst, err := os.Create(filepath.Join(coverDir, base))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, copyErr := io.Copy(dst, io.LimitReader(file, 15<<20))
		_ = dst.Close()
		if copyErr != nil {
			http.Error(w, copyErr.Error(), http.StatusInternalServerError)
			return
		}
		if p.hooks.OnCoverChange != nil {
			p.hooks.OnCoverChange()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "name": base})
	case http.MethodDelete:
		name := filepath.Base(r.URL.Query().Get("name"))
		if name == "" || name == "." || name == ".." {
			http.Error(w, "invalid name", http.StatusBadRequest)
			return
		}
		_ = os.Remove(filepath.Join(coverDir, name))
		if p.hooks.OnCoverChange != nil {
			p.hooks.OnCoverChange()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (p *Portal) handleCodexOAuthStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	cfg := p.hooks.GetConfig()
	client := providers.NewHTTPClient(cfg.Network)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res, err := providers.StartCodexDeviceAuth(ctx, client)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":               true,
		"device_auth_id":   res.DeviceAuthID,
		"user_code":        res.UserCode,
		"verification_url": res.VerificationURL,
		"interval_sec":     res.IntervalSec,
	})
}

func (p *Portal) handleCodexOAuthPoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		DeviceAuthID string `json:"device_auth_id"`
		UserCode     string `json:"user_code"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg := p.hooks.GetConfig()
	client := providers.NewHTTPClient(cfg.Network)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res, err := providers.PollCodexDeviceAuth(ctx, client, req.DeviceAuthID, req.UserCode)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"pending":       res.Pending,
		"access_token":  res.AccessToken,
		"refresh_token": res.RefreshToken,
		"account_id":    res.AccountID,
		"message":       res.Message,
	})
}

func (p *Portal) handleAntigravityOAuthStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req)
	cfg := p.hooks.GetConfig()
	cid := strings.TrimSpace(req.ClientID)
	if cid == "" {
		cid = cfg.Quotas.Antigravity.OAuthClientID
	}
	csec := strings.TrimSpace(req.ClientSecret)
	if csec == "" {
		csec = cfg.Quotas.Antigravity.OAuthClientSecret
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	st, err := providers.StartAntigravityOAuth(cid, csec)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	p.mu.Lock()
	if p.agVerifiers == nil {
		p.agVerifiers = map[string]string{}
	}
	p.agVerifiers[st.SessionID] = st.Verifier
	p.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"session_id": st.SessionID,
		"auth_url":   st.AuthURL,
	})
}

func (p *Portal) handleAntigravityOAuthExchange(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		SessionID    string `json:"session_id"`
		Input        string `json:"input"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	verifier := p.agVerifiers[req.SessionID]
	delete(p.agVerifiers, req.SessionID)
	p.mu.Unlock()

	cfg := p.hooks.GetConfig()
	cid := strings.TrimSpace(req.ClientID)
	if cid == "" {
		cid = cfg.Quotas.Antigravity.OAuthClientID
	}
	csec := strings.TrimSpace(req.ClientSecret)
	if csec == "" {
		csec = cfg.Quotas.Antigravity.OAuthClientSecret
	}
	client := providers.NewHTTPClient(cfg.Network)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	res, err := providers.ExchangeAntigravityCode(ctx, client, cid, csec, req.Input, verifier)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"access_token":  res.AccessToken,
		"refresh_token": res.RefreshToken,
		"project_id":    res.ProjectID,
		"message":       res.Message,
	})
}

func (p *Portal) handleAutoTokensLocal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(providers.AutoDetectTokensLocal())
}

func (p *Portal) handleAutoTokensSSH(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var sc config.ServerConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&sc); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res := providers.AutoDetectTokensViaSSH(ctx, sc)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(res)
}
