package providers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"kindle-inkos/internal/config"
)

const (
	// Public desktop OAuth client IDs used by official OpenAI Codex CLI and Google Antigravity CLI
	CodexOAuthClientID      = "app_EMoamEEZ73f0CkXaXp7hrann"
	CodexDeviceUserCodeURL  = "https://auth.openai.com/api/accounts/deviceauth/usercode"
	CodexDeviceTokenURL     = "https://auth.openai.com/api/accounts/deviceauth/token"
	CodexOAuthTokenURL      = "https://auth.openai.com/oauth/token"
	CodexDeviceVerifyURL   = "https://auth.openai.com/codex/device"
	CodexDeviceCallbackURI = "https://auth.openai.com/deviceauth/callback"

	AntigravityRedirectURI = "http://localhost:51121/oauth-callback"
	GoogleOAuthAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	GoogleOAuthTokenURL    = "https://oauth2.googleapis.com/token"
	CloudCodeBaseURL       = "https://cloudcode-pa.googleapis.com"
)

func resolveAntigravityOAuthClient(cfgClientID, cfgClientSecret string) (string, string, error) {
	cid := strings.TrimSpace(cfgClientID)
	if cid == "" {
		cid = strings.TrimSpace(os.Getenv("ANTIGRAVITY_OAUTH_CLIENT_ID"))
	}
	csec := strings.TrimSpace(cfgClientSecret)
	if csec == "" {
		csec = strings.TrimSpace(os.Getenv("ANTIGRAVITY_OAUTH_CLIENT_SECRET"))
	}
	if cid == "" {
		return "", "", fmt.Errorf("请先填写你的 Google OAuth Client ID（或使用「从 SSH 自动探测 agy」）")
	}
	return cid, csec, nil
}

// ============================================================================
// 1. CODEX OFFICIAL DEVICE CODE OAUTH + AUTO REFRESH + auth.json PARSER
// ============================================================================

type CodexDeviceStart struct {
	DeviceAuthID    string `json:"device_auth_id"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	IntervalSec     int    `json:"interval_sec"`
}

type CodexTokenResult struct {
	Pending      bool   `json:"pending,omitempty"`
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	AccountID    string `json:"account_id,omitempty"`
	Message      string `json:"message,omitempty"`
}

func StartCodexDeviceAuth(ctx context.Context, client *http.Client) (*CodexDeviceStart, error) {
	payload, _ := json.Marshal(map[string]string{"client_id": CodexOAuthClientID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, CodexDeviceUserCodeURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Originator", "codex_cli_rs")
	req.Header.Set("User-Agent", "codex_cli_rs/0.1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 OpenAI 授权服务器失败（国内请先填写代理）: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("OpenAI 设备授权返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		DeviceAuthID string `json:"device_auth_id"`
		UserCode     string `json:"user_code"`
		Interval     any    `json:"interval"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.DeviceAuthID == "" || parsed.UserCode == "" {
		return nil, fmt.Errorf("未能解析设备授权码响应")
	}
	interval := 5
	if f, ok := parsed.Interval.(float64); ok && f >= 3 {
		interval = int(f)
	}
	return &CodexDeviceStart{
		DeviceAuthID:    parsed.DeviceAuthID,
		UserCode:        parsed.UserCode,
		VerificationURL: CodexDeviceVerifyURL,
		IntervalSec:     interval,
	}, nil
}

func PollCodexDeviceAuth(ctx context.Context, client *http.Client, deviceAuthID, userCode string) (*CodexTokenResult, error) {
	payload, _ := json.Marshal(map[string]string{
		"device_auth_id": deviceAuthID,
		"user_code":      userCode,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, CodexDeviceTokenURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Originator", "codex_cli_rs")
	req.Header.Set("User-Agent", "codex_cli_rs/0.1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusAccepted {
		return &CodexTokenResult{Pending: true, Message: "等待在浏览器中确认授权..."}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("轮询设备授权失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var codeResp struct {
		AuthorizationCode string `json:"authorization_code"`
		CodeVerifier      string `json:"code_verifier"`
	}
	if err := json.Unmarshal(body, &codeResp); err != nil || codeResp.AuthorizationCode == "" {
		return &CodexTokenResult{Pending: true, Message: "等待授权完成..."}, nil
	}

	// Exchange authorization_code + code_verifier for access_token & refresh_token
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", codeResp.AuthorizationCode)
	form.Set("redirect_uri", CodexDeviceCallbackURI)
	form.Set("client_id", CodexOAuthClientID)
	if codeResp.CodeVerifier != "" {
		form.Set("code_verifier", codeResp.CodeVerifier)
	}
	tReq, err := http.NewRequestWithContext(ctx, http.MethodPost, CodexOAuthTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	tReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tResp, err := client.Do(tReq)
	if err != nil {
		return nil, err
	}
	defer tResp.Body.Close()
	tBody, _ := io.ReadAll(io.LimitReader(tResp.Body, 512*1024))
	if tResp.StatusCode < 200 || tResp.StatusCode >= 300 {
		return nil, fmt.Errorf("换取 Codex Token 失败 HTTP %d", tResp.StatusCode)
	}

	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
	}
	if err := json.Unmarshal(tBody, &tok); err != nil || tok.AccessToken == "" {
		return nil, fmt.Errorf("Token 响应缺少 access_token")
	}
	accID := extractChatGPTAccountID(tok.IDToken)
	if accID == "" {
		accID = extractChatGPTAccountID(tok.AccessToken)
	}
	return &CodexTokenResult{
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		AccountID:    accID,
		Message:      "Codex 授权成功！已自动获取 Access Token 与 Refresh Token",
	}, nil
}

func RefreshCodexToken(ctx context.Context, client *http.Client, refreshToken string) (string, string, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return "", "", fmt.Errorf("missing refresh token")
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", strings.TrimSpace(refreshToken))
	form.Set("client_id", CodexOAuthClientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, CodexOAuthTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", "", fmt.Errorf("invalid refresh response")
	}
	if out.RefreshToken == "" {
		out.RefreshToken = refreshToken
	}
	return out.AccessToken, out.RefreshToken, nil
}

func ParseCodexAuthJSON(raw []byte) (accessToken, refreshToken, accountID string) {
	var parsed struct {
		OpenAIAPIKey string `json:"OPENAI_API_KEY"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		AccountID    string `json:"account_id"`
		Tokens       struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			AccountID    string `json:"account_id"`
			IDToken      string `json:"id_token"`
		} `json:"tokens"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return "", "", ""
	}
	accessToken = parsed.Tokens.AccessToken
	if accessToken == "" {
		accessToken = parsed.AccessToken
	}
	if accessToken == "" {
		accessToken = parsed.OpenAIAPIKey
	}
	refreshToken = parsed.Tokens.RefreshToken
	if refreshToken == "" {
		refreshToken = parsed.RefreshToken
	}
	accountID = parsed.Tokens.AccountID
	if accountID == "" {
		accountID = parsed.AccountID
	}
	if accountID == "" {
		accountID = extractChatGPTAccountID(parsed.Tokens.IDToken)
	}
	if accountID == "" {
		accountID = extractChatGPTAccountID(accessToken)
	}
	return strings.TrimSpace(accessToken), strings.TrimSpace(refreshToken), strings.TrimSpace(accountID)
}

func extractChatGPTAccountID(jwtStr string) string {
	parts := strings.Split(jwtStr, ".")
	if len(parts) < 2 {
		return ""
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims map[string]any
	if json.Unmarshal(payloadBytes, &claims) != nil {
		return ""
	}
	if authObj, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
		if id, ok := authObj["chatgpt_account_id"].(string); ok && id != "" {
			return id
		}
	}
	if id, ok := claims["chatgpt_account_id"].(string); ok {
		return id
	}
	return ""
}

// ============================================================================
// 2. ANTIGRAVITY OFFICIAL GOOGLE OAUTH PKCE + DIRECT QUOTA FETCHER
// ============================================================================

type AntigravityOAuthStart struct {
	SessionID string `json:"session_id"`
	AuthURL   string `json:"auth_url"`
	Verifier  string `json:"-"`
}

type AntigravityTokenResult struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ProjectID    string `json:"project_id"`
	Message      string `json:"message"`
}

func StartAntigravityOAuth(clientID, clientSecret string) (*AntigravityOAuthStart, error) {
	cid, _, err := resolveAntigravityOAuthClient(clientID, clientSecret)
	if err != nil {
		return nil, err
	}
	verBytes := make([]byte, 32)
	_, _ = rand.Read(verBytes)
	verifier := base64.RawURLEncoding.EncodeToString(verBytes)
	h := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(h[:])

	stBytes := make([]byte, 12)
	_, _ = rand.Read(stBytes)
	state := base64.RawURLEncoding.EncodeToString(stBytes)

	q := url.Values{}
	q.Set("client_id", cid)
	q.Set("redirect_uri", AntigravityRedirectURI)
	q.Set("response_type", "code")
	q.Set("scope", "https://www.googleapis.com/auth/cloud-platform openid email")
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")

	return &AntigravityOAuthStart{
		SessionID: state,
		AuthURL:   GoogleOAuthAuthURL + "?" + q.Encode(),
		Verifier:  verifier,
	}, nil
}

func ExchangeAntigravityCode(ctx context.Context, client *http.Client, clientID, clientSecret, rawInput, verifier string) (*AntigravityTokenResult, error) {
	cid, csec, err := resolveAntigravityOAuthClient(clientID, clientSecret)
	if err != nil {
		return nil, err
	}
	code := strings.TrimSpace(rawInput)
	if strings.Contains(code, "code=") {
		if u, err := url.Parse(code); err == nil {
			if c := u.Query().Get("code"); c != "" {
				code = c
			}
		} else {
			idx := strings.Index(code, "code=")
			rest := code[idx+5:]
			if amp := strings.IndexByte(rest, '&'); amp >= 0 {
				rest = rest[:amp]
			}
			if unesc, err := url.QueryUnescape(rest); err == nil {
				code = unesc
			} else {
				code = rest
			}
		}
	}
	if code == "" {
		return nil, fmt.Errorf("未从输入中解析到有效的 Google 授权码 (code)")
	}

	form := url.Values{}
	form.Set("client_id", cid)
	if csec != "" {
		form.Set("client_secret", csec)
	}
	form.Set("code", code)
	form.Set("redirect_uri", AntigravityRedirectURI)
	form.Set("grant_type", "authorization_code")
	if verifier != "" {
		form.Set("code_verifier", verifier)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, GoogleOAuthTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 Google OAuth 服务器失败（国内请先填写代理）: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("换取 Google Token 失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return nil, fmt.Errorf("Google 未返回有效 access_token")
	}

	projID, _ := fetchAntigravityProjectID(ctx, client, tok.AccessToken)
	return &AntigravityTokenResult{
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		ProjectID:    projID,
		Message:      "Antigravity 授权成功！已自动获取 Token 与项目 ID",
	}, nil
}

func RefreshAntigravityToken(ctx context.Context, client *http.Client, clientID, clientSecret, refreshToken string) (string, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return "", fmt.Errorf("missing refresh_token")
	}
	cid, csec, err := resolveAntigravityOAuthClient(clientID, clientSecret)
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("client_id", cid)
	if csec != "" {
		form.Set("client_secret", csec)
	}
	form.Set("refresh_token", strings.TrimSpace(refreshToken))
	form.Set("grant_type", "refresh_token")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, GoogleOAuthTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("refresh Google token HTTP %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("missing access_token in refresh response")
	}
	return out.AccessToken, nil
}

func fetchAntigravityProjectID(ctx context.Context, client *http.Client, accessToken string) (string, error) {
	reqBody := []byte(`{"metadata":{"ideType":"IDE_UNSPECIFIED","platform":"PLATFORM_UNSPECIFIED","pluginType":"GEMINI"}}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, CloudCodeBaseURL+"/v1internal:loadCodeAssist", bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "antigravity")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("loadCodeAssist HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		CloudAICompanionProject any `json:"cloudaicompanionProject"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		switch v := parsed.CloudAICompanionProject.(type) {
		case string:
			return v, nil
		case map[string]any:
			if id, ok := v["id"].(string); ok {
				return id, nil
			}
		}
	}
	return "", nil
}

// FetchAntigravityOAuthQuota directly fetches real-time Antigravity model quotas on Kindle
// via Google's Cloud Code Assist API using OAuth refresh_token / access_token.
func FetchAntigravityOAuthQuota(ctx context.Context, client *http.Client, id string, cfg config.QuotaProviderConfig, loc *time.Location) QuotaItem {
	label := cfg.Label
	if label == "" {
		label = "Antigravity"
	}
	accessTok := strings.TrimSpace(cfg.BearerToken)
	refreshTok := strings.TrimSpace(cfg.RefreshToken)
	if accessTok == "" && refreshTok == "" {
		return demoQuota(id, label, loc)
	}
	if refreshTok != "" {
		if fresh, err := RefreshAntigravityToken(ctx, client, cfg.OAuthClientID, cfg.OAuthClientSecret, refreshTok); err == nil && fresh != "" {
			accessTok = fresh
		}
	}
	if accessTok == "" {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Plan:         "Antigravity OAuth",
			Status:       "error",
			PrimaryValue: "刷新失败",
			SubText:      "请重新授权或检查网络代理",
			RemainingPct: -1,
			UpdatedAt:    time.Now().In(loc),
		}
	}

	projID := strings.TrimSpace(cfg.ProjectID)
	if projID == "" {
		projID, _ = fetchAntigravityProjectID(ctx, client, accessTok)
	}

	payloadMap := map[string]any{}
	if projID != "" {
		payloadMap["project"] = projID
	}
	rawReq, _ := json.Marshal(payloadMap)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, CloudCodeBaseURL+"/v1internal:fetchAvailableModels", bytes.NewReader(rawReq))
	if err != nil {
		return QuotaItem{ID: id, Label: label, Status: "error", PrimaryValue: "请求失败", SubText: truncateErr(err), RemainingPct: -1, UpdatedAt: time.Now().In(loc)}
	}
	req.Header.Set("Authorization", "Bearer "+accessTok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "antigravity")

	resp, err := client.Do(req)
	if err != nil {
		return QuotaItem{ID: id, Label: label, Plan: "Antigravity OAuth", Status: "error", PrimaryValue: "连接失败", SubText: truncateErr(err), RemainingPct: -1, UpdatedAt: time.Now().In(loc)}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return QuotaItem{ID: id, Label: label, Plan: "Antigravity OAuth", Status: "error", PrimaryValue: fmt.Sprintf("HTTP %d", resp.StatusCode), SubText: "请重新 OAuth 授权", RemainingPct: -1, UpdatedAt: time.Now().In(loc)}
	}

	var modelResp struct {
		Models map[string]struct {
			DisplayName string `json:"displayName"`
			QuotaInfo   *struct {
				RemainingFraction *float64 `json:"remainingFraction"`
				ResetTime         string   `json:"resetTime"`
			} `json:"quotaInfo"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &modelResp); err != nil {
		return QuotaItem{ID: id, Label: label, Plan: "Antigravity OAuth", Status: "error", PrimaryValue: "解析失败", SubText: truncateErr(err), RemainingPct: -1, UpdatedAt: time.Now().In(loc)}
	}

	gemPct, hasGem, gemReset := 100.0, false, ""
	thirdPct, hasThird, thirdReset := 100.0, false, ""
	now := time.Now().In(loc)

	for key, m := range modelResp.Models {
		if m.QuotaInfo == nil || m.QuotaInfo.RemainingFraction == nil {
			continue
		}
		pct := clampPct((*m.QuotaInfo.RemainingFraction) * 100.0)
		resetStr := formatISO8601Reset(m.QuotaInfo.ResetTime, now)
		low := strings.ToLower(key + " " + m.DisplayName)
		if strings.Contains(low, "gemini") || strings.Contains(low, "neon") || strings.Contains(low, "carbon") {
			if !hasGem || pct < gemPct {
				gemPct = pct
				hasGem = true
				if resetStr != "" {
					gemReset = resetStr
				}
			}
		} else if strings.Contains(low, "claude") || strings.Contains(low, "gpt") || strings.Contains(low, "oss") {
			if !hasThird || pct < thirdPct {
				thirdPct = pct
				hasThird = true
				if resetStr != "" {
					thirdReset = resetStr
				}
			}
		}
	}

	var buckets []QuotaBucket
	if hasGem {
		buckets = append(buckets, QuotaBucket{
			Name:          "Gemini 模型统一额度（Neon / Carbon）",
			RemainingPct:  gemPct,
			FiveHourPct:   fptr(gemPct),
			FiveHourReset: gemReset,
			WeeklyPct:     fptr(gemPct),
			WeeklyReset:   "按周期重置",
		})
	}
	if hasThird {
		buckets = append(buckets, QuotaBucket{
			Name:          "Claude / 第三方模型",
			RemainingPct:  thirdPct,
			FiveHourPct:   fptr(thirdPct),
			FiveHourReset: thirdReset,
			WeeklyPct:     fptr(thirdPct),
			WeeklyReset:   "按周期重置",
		})
	}
	primaryPct := gemPct
	if !hasGem && hasThird {
		primaryPct = thirdPct
	}
	if !hasGem && !hasThird {
		primaryPct = 100
	}
	sub := fmt.Sprintf("Gemini 统一 %.0f%%", gemPct)
	if hasThird {
		sub = fmt.Sprintf("Gemini 统一 %.0f%% · 第三方 %.0f%%", gemPct, thirdPct)
	}
	return QuotaItem{
		ID:            id,
		Label:         label,
		Plan:          "OAuth 官方直连",
		Status:        "ok",
		PrimaryValue:  fmt.Sprintf("%.0f%%", math.Round(primaryPct)),
		SubText:       sub,
		RemainingPct:  primaryPct,
		FiveHourPct:   fptr(primaryPct),
		FiveHourReset: gemReset,
		WeeklyPct:     fptr(primaryPct),
		WeeklyReset:   "按周期重置",
		ResetHint:     gemReset,
		Buckets:       buckets,
		UpdatedAt:     now,
	}
}

func formatISO8601Reset(ts string, now time.Time) string {
	if ts == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return ""
	}
	sec := int64(t.Sub(now).Seconds())
	return formatResetSeconds(sec)
}

// ============================================================================
// 3. LOCAL & SSH ONE-CLICK AUTO TOKEN EXTRACTION (CODEX + ANTIGRAVITY)
// ============================================================================

type AutoDetectResult struct {
	OK                 bool   `json:"ok"`
	CodexFound         bool   `json:"codex_found"`
	CodexAccessToken   string `json:"codex_access_token,omitempty"`
	CodexRefreshToken  string `json:"codex_refresh_token,omitempty"`
	CodexAccountID     string `json:"codex_account_id,omitempty"`
	AgyFound           bool   `json:"agy_found"`
	AgyCommand         string `json:"agy_command,omitempty"`
	AgyRefreshToken    string `json:"agy_refresh_token,omitempty"`
	Message            string `json:"message"`
}

// AutoDetectTokensLocal scans the local machine (PC/Mac/Linux) for ~/.codex/auth.json and `agy`.
func AutoDetectTokensLocal() AutoDetectResult {
	res := AutoDetectResult{OK: true}
	var notes []string

	// 1. Codex auth.json
	candidates := []string{}
	if ch := os.Getenv("CODEX_HOME"); ch != "" {
		candidates = append(candidates, filepath.Join(ch, "auth.json"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".codex", "auth.json"))
	}
	for _, p := range candidates {
		if data, err := os.ReadFile(p); err == nil {
			at, rt, acc := ParseCodexAuthJSON(data)
			if at != "" {
				res.CodexFound = true
				res.CodexAccessToken = at
				res.CodexRefreshToken = rt
				res.CodexAccountID = acc
				notes = append(notes, "已读取本机 Codex auth.json")
				break
			}
		}
	}

	// 2. Antigravity `agy` CLI
	if p, err := exec.LookPath("agy"); err == nil && p != "" {
		res.AgyFound = true
		res.AgyCommand = "agy usage --json"
		notes = append(notes, "检测到本机 agy CLI")
	}

	if len(notes) == 0 {
		res.Message = "当前设备未找到本机 ~/.codex/auth.json 或 agy（如果在 Kindle 上运行，请使用「一键官方登录」或「从 SSH 服务器自动提取」）"
	} else {
		res.Message = strings.Join(notes, "；")
	}
	return res
}

// AutoDetectTokensViaSSH connects from Kindle to the user's Linux server/PC over SSH
// to automatically extract ~/.codex/auth.json and locate `agy usage --json`.
func AutoDetectTokensViaSSH(ctx context.Context, sc config.ServerConfig) AutoDetectResult {
	if strings.TrimSpace(sc.SSHHost) == "" {
		return AutoDetectResult{OK: false, Message: "请先在上方「2. 服务器监控节点」填写一台支持 SSH 的服务器或电脑 IP/密码"}
	}
	script := `echo "===CODEX_BEGIN==="; cat "${CODEX_HOME:-$HOME/.codex}/auth.json" 2>/dev/null || true; echo ""; echo "===CODEX_END==="; echo "===AGY_BIN==="; command -v agy 2>/dev/null || ls "$HOME/.local/bin/agy" /usr/local/bin/agy 2>/dev/null | head -n 1 || true; echo "===AGY_END==="`
	out, err := runSSHCommand(ctx, sc, script)
	if err != nil {
		return AutoDetectResult{OK: false, Message: "SSH 连接失败: " + err.Error()}
	}

	res := AutoDetectResult{OK: true}
	var notes []string

	if cRaw := extractBetween(out, "===CODEX_BEGIN===", "===CODEX_END==="); cRaw != "" {
		at, rt, acc := ParseCodexAuthJSON([]byte(cRaw))
		if at != "" {
			res.CodexFound = true
			res.CodexAccessToken = at
			res.CodexRefreshToken = rt
			res.CodexAccountID = acc
			notes = append(notes, "已从 SSH 主机提取 Codex Token")
		}
	}
	if agyBin := strings.TrimSpace(extractBetween(out, "===AGY_BIN===", "===AGY_END===")); agyBin != "" {
		res.AgyFound = true
		res.AgyCommand = agyBin + " usage --json"
		notes = append(notes, "已在 SSH 主机检测到 agy ("+agyBin+")")
	}

	if len(notes) == 0 {
		res.Message = "SSH 连接成功，但未在目标主机找到 ~/.codex/auth.json 或 agy（可直接使用下方的「一键官方 OAuth 登录」）"
	} else {
		res.Message = strings.Join(notes, "；")
	}
	return res
}

func extractBetween(s, startMark, endMark string) string {
	i := strings.Index(s, startMark)
	if i < 0 {
		return ""
	}
	rest := s[i+len(startMark):]
	j := strings.Index(rest, endMark)
	if j < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:j])
}
