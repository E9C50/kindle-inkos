package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kindle-inkos/internal/config"
)

func FetchQuotas(ctx context.Context, client *http.Client, cfg config.QuotasConfig, servers []config.ServerConfig, loc *time.Location) []QuotaItem {
	var items []QuotaItem

	if cfg.DeepSeek.Enabled {
		items = append(items, fetchOneQuota(ctx, client, "deepseek", cfg.DeepSeek, servers, loc))
	}
	if cfg.Codex.Enabled {
		items = append(items, fetchOneQuota(ctx, client, "codex", cfg.Codex, servers, loc))
	}
	if cfg.Antigravity.Enabled {
		items = append(items, fetchOneQuota(ctx, client, "antigravity", cfg.Antigravity, servers, loc))
	}
	for i, ex := range cfg.Extra {
		if ex.Enabled {
			items = append(items, fetchOneQuota(ctx, client, fmt.Sprintf("extra-%d", i), ex, servers, loc))
		}
	}
	return items
}

func fetchOneQuota(ctx context.Context, client *http.Client, id string, cfg config.QuotaProviderConfig, servers []config.ServerConfig, loc *time.Location) QuotaItem {
	switch cfg.Mode {
	case "deepseek_api":
		return fetchDeepSeekBalance(ctx, client, id, cfg, loc)
	case "codex_wham":
		return fetchCodexWham(ctx, client, id, cfg, loc)
	case "openai_costs":
		return fetchOpenAICosts(ctx, client, id, cfg, loc)
	case "ssh_agy":
		return fetchAntigravityViaSSH(ctx, id, cfg, servers, loc)
	case "antigravity_oauth":
		return FetchAntigravityOAuthQuota(ctx, client, id, cfg, loc)
	default:
		return fetchStandardQuotaJSON(ctx, client, id, cfg, loc)
	}
}

// Direct official DeepSeek Balance API: GET https://api.deepseek.com/user/balance
func fetchDeepSeekBalance(ctx context.Context, client *http.Client, id string, cfg config.QuotaProviderConfig, loc *time.Location) QuotaItem {
	label := cfg.Label
	if label == "" {
		label = "DeepSeek"
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Plan:         "API 余额 (直连)",
			Status:       "demo",
			PrimaryValue: "¥68.40",
			SubText:      "待配置 api_key · 充值 ¥60.0 + 赠送 ¥8.4",
			RemainingPct: 68.4,
			Balance:      68.40,
			Currency:     "CNY",
			ResetHint:    "官方 API 直连",
			UpdatedAt:    time.Now().In(loc),
		}
	}

	endpoint := cfg.APIURL
	if endpoint == "" {
		endpoint = "https://api.deepseek.com/user/balance"
	}
	headers := map[string]string{
		"Authorization": "Bearer " + strings.TrimSpace(cfg.APIKey),
	}
	body, err := doGet(ctx, client, endpoint, headers)
	if err != nil && strings.TrimSpace(cfg.RefreshToken) != "" && (strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "403")) {
		if freshTok, _, rerr := RefreshCodexToken(ctx, client, cfg.RefreshToken); rerr == nil && freshTok != "" {
			headers["Authorization"] = "Bearer " + freshTok
			body, err = doGet(ctx, client, endpoint, headers)
		}
	}
	if err != nil {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Status:       "error",
			PrimaryValue: "连接失败",
			SubText:      truncateErr(err),
			RemainingPct: -1,
			UpdatedAt:    time.Now().In(loc),
			Err:          err.Error(),
		}
	}

	var resp struct {
		IsAvailable  bool `json:"is_available"`
		BalanceInfos []struct {
			Currency        string `json:"currency"`
			TotalBalance    string `json:"total_balance"`
			GrantedBalance  string `json:"granted_balance"`
			ToppedUpBalance string `json:"topped_up_balance"`
		} `json:"balance_infos"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Status:       "error",
			PrimaryValue: "解析失败",
			SubText:      truncateErr(err),
			RemainingPct: -1,
			UpdatedAt:    time.Now().In(loc),
			Err:          err.Error(),
		}
	}

	if len(resp.BalanceInfos) == 0 {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Status:       "ok",
			PrimaryValue: "¥0.00",
			SubText:      "账户无余额记录",
			RemainingPct: 0,
			UpdatedAt:    time.Now().In(loc),
		}
	}

	info := resp.BalanceInfos[0]
	for _, bi := range resp.BalanceInfos {
		if strings.EqualFold(bi.Currency, "CNY") {
			info = bi
			break
		}
	}
	total, _ := strconv.ParseFloat(info.TotalBalance, 64)
	granted, _ := strconv.ParseFloat(info.GrantedBalance, 64)
	topped, _ := strconv.ParseFloat(info.ToppedUpBalance, 64)

	sym := "¥"
	if strings.EqualFold(info.Currency, "USD") {
		sym = "$"
	}
	pct := -1.0
	if cfg.BudgetCNY > 0 {
		pct = total / cfg.BudgetCNY * 100
		if pct > 100 {
			pct = 100
		}
		if pct < 0 {
			pct = 0
		}
	}
	status := "ok"
	stateLabel := "API 可用"
	if !resp.IsAvailable {
		stateLabel = "余额不足"
	}

	return QuotaItem{
		ID:           id,
		Label:        label,
		Plan:         stateLabel,
		Status:       status,
		PrimaryValue: fmt.Sprintf("%s%.2f", sym, total),
		SubText:      fmt.Sprintf("充值 %s%.2f · 赠送 %s%.2f", sym, topped, sym, granted),
		RemainingPct: pct,
		Balance:      total,
		Currency:     info.Currency,
		Granted:      granted,
		ToppedUp:     topped,
		ResetHint:    "实时余额",
		UpdatedAt:    time.Now().In(loc),
	}
}

// Direct Codex 5-hour + Weekly unified quota (ChatGPT/Codex OAuth access token -> wham/usage, zero 3rd-party relay)
func fetchCodexWham(ctx context.Context, client *http.Client, id string, cfg config.QuotaProviderConfig, loc *time.Location) QuotaItem {
	label := cfg.Label
	if label == "" {
		label = "Codex"
	}
	tok := strings.TrimSpace(cfg.BearerToken)
	if tok == "" {
		tok = strings.TrimSpace(cfg.APIKey)
	}
	if tok == "" {
		return demoQuota(id, label, loc)
	}

	endpoint := strings.TrimSpace(cfg.APIURL)
	if endpoint == "" {
		endpoint = "https://chatgpt.com/backend-api/wham/usage"
	}
	headers := map[string]string{
		"Authorization": "Bearer " + tok,
		"Accept":        "application/json",
		"User-Agent":    "codex-cli/1.0",
	}
	if acc := strings.TrimSpace(cfg.AccountID); acc != "" {
		headers["ChatGPT-Account-Id"] = acc
	}
	for k, v := range cfg.Headers {
		headers[k] = v
	}

	body, err := doGet(ctx, client, endpoint, headers)
	if err != nil && strings.TrimSpace(cfg.RefreshToken) != "" && (strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "403")) {
		if freshTok, _, rerr := RefreshCodexToken(ctx, client, cfg.RefreshToken); rerr == nil && freshTok != "" {
			headers["Authorization"] = "Bearer " + freshTok
			body, err = doGet(ctx, client, endpoint, headers)
		}
	}
	if err != nil {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Plan:         "Codex 直连",
			Status:       "error",
			PrimaryValue: "连接失败",
			SubText:      truncateErr(err),
			RemainingPct: -1,
			UpdatedAt:    time.Now().In(loc),
			Err:          err.Error(),
		}
	}

	type winObj struct {
		UsedPercent        float64 `json:"used_percent"`
		LimitWindowSeconds int64   `json:"limit_window_seconds"`
		ResetAfterSeconds  int64   `json:"reset_after_seconds"`
		ResetAt            int64   `json:"reset_at"`
	}
	var resp struct {
		PlanType  string `json:"plan_type"`
		RateLimit struct {
			PrimaryWindow   *winObj `json:"primary_window"`
			SecondaryWindow *winObj `json:"secondary_window"`
		} `json:"rate_limit"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Status:       "error",
			PrimaryValue: "解析失败",
			SubText:      truncateErr(err),
			RemainingPct: -1,
			UpdatedAt:    time.Now().In(loc),
			Err:          err.Error(),
		}
	}

	// Classify windows accurately by limit_window_seconds (>=24h = Weekly, <24h = 5H).
	// Some plans (e.g. prolite) only return a 7-day weekly window in primary_window with secondary_window=null.
	var h5Win, wkWin *winObj
	for _, w := range []*winObj{resp.RateLimit.PrimaryWindow, resp.RateLimit.SecondaryWindow} {
		if w == nil {
			continue
		}
		if w.LimitWindowSeconds >= 86400 {
			wkWin = w
		} else if w.LimitWindowSeconds > 0 {
			h5Win = w
		}
	}
	if h5Win == nil && wkWin == nil {
		if resp.RateLimit.PrimaryWindow != nil && resp.RateLimit.SecondaryWindow != nil {
			h5Win = resp.RateLimit.PrimaryWindow
			wkWin = resp.RateLimit.SecondaryWindow
		} else if resp.RateLimit.PrimaryWindow != nil {
			if resp.RateLimit.PrimaryWindow.ResetAfterSeconds > 86400 {
				wkWin = resp.RateLimit.PrimaryWindow
			} else {
				h5Win = resp.RateLimit.PrimaryWindow
			}
		} else if resp.RateLimit.SecondaryWindow != nil {
			wkWin = resp.RateLimit.SecondaryWindow
		}
	}

	plan := "Codex 直连"
	if resp.PlanType != "" {
		plan = "ChatGPT " + strings.ToUpper(resp.PlanType[:1]) + resp.PlanType[1:]
	}

	item := QuotaItem{
		ID:        id,
		Label:     label,
		Plan:      plan,
		Status:    "ok",
		UpdatedAt: time.Now().In(loc),
	}
	if h5Win != nil {
		rem := clampPct(100.0 - h5Win.UsedPercent)
		item.FiveHourPct = fptr(rem)
		item.FiveHourReset = formatResetSeconds(h5Win.ResetAfterSeconds)
	}
	if wkWin != nil {
		rem := clampPct(100.0 - wkWin.UsedPercent)
		item.WeeklyPct = fptr(rem)
		item.WeeklyReset = formatResetSeconds(wkWin.ResetAfterSeconds)
	}

	switch {
	case item.FiveHourPct != nil && item.WeeklyPct != nil:
		item.RemainingPct = *item.FiveHourPct
		item.PrimaryValue = fmt.Sprintf("%.0f%%", *item.FiveHourPct)
		item.SubText = fmt.Sprintf("5h 总额度 %.0f%% · 周总额度 %.0f%%", *item.FiveHourPct, *item.WeeklyPct)
		item.ResetHint = item.FiveHourReset + "重置"
	case item.WeeklyPct != nil:
		item.RemainingPct = *item.WeeklyPct
		item.PrimaryValue = fmt.Sprintf("%.0f%%", *item.WeeklyPct)
		item.SubText = fmt.Sprintf("周总额度 %.0f%% · 无 5h 限额", *item.WeeklyPct)
		item.ResetHint = item.WeeklyReset + "重置"
	case item.FiveHourPct != nil:
		item.RemainingPct = *item.FiveHourPct
		item.PrimaryValue = fmt.Sprintf("%.0f%%", *item.FiveHourPct)
		item.SubText = fmt.Sprintf("5h 总额度 %.0f%%", *item.FiveHourPct)
		item.ResetHint = item.FiveHourReset + "重置"
	default:
		item.RemainingPct = 100
		item.PrimaryValue = "100%"
		item.SubText = "无限额限制"
		item.ResetHint = "实时直连"
	}
	return item
}

// Direct Antigravity quota via official `agy usage --json` over SSH to your own Linux server (zero 3rd-party service)
func fetchAntigravityViaSSH(ctx context.Context, id string, cfg config.QuotaProviderConfig, servers []config.ServerConfig, loc *time.Location) QuotaItem {
	label := cfg.Label
	if label == "" {
		label = "Antigravity"
	}
	idx := cfg.SSHServerIndex
	if idx < 0 || idx >= len(servers) || strings.TrimSpace(servers[idx].SSHHost) == "" {
		return demoQuota(id, label, loc)
	}
	cmd := strings.TrimSpace(cfg.SSHCommand)
	if cmd == "" {
		cmd = "agy usage --json"
	}
	if !strings.HasPrefix(cmd, "/") && !strings.Contains(cmd, "PATH=") {
		cmd = `export PATH="$HOME/.local/bin:/usr/local/bin:$PATH"; ` + cmd
	}
	out, err := runSSHCommand(ctx, servers[idx], cmd)
	if err != nil {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Plan:         "SSH agy 直连",
			Status:       "error",
			PrimaryValue: "SSH 失败",
			SubText:      truncateErr(err),
			RemainingPct: -1,
			UpdatedAt:    time.Now().In(loc),
			Err:          err.Error(),
		}
	}

	if parsed, ok := parseAgyUsageJSON(out, id, label, loc); ok {
		return parsed
	}
	return QuotaItem{
		ID:           id,
		Label:        label,
		Plan:         "SSH agy",
		Status:       "error",
		PrimaryValue: "格式不匹配",
		SubText:      "请确认服务器上的 agy 命令输出有效 JSON",
		RemainingPct: -1,
		UpdatedAt:    time.Now().In(loc),
	}
}

// parseAgyUsageJSON parses official `agy usage --json` (v1.5.22+ / v1.6.x) as well as standard InkOS QuotaItem JSON.
func parseAgyUsageJSON(out, id, label string, loc *time.Location) (QuotaItem, bool) {
	raw := strings.TrimSpace(out)
	if start := strings.IndexByte(raw, '{'); start > 0 {
		raw = raw[start:]
	}
	if raw == "" {
		return QuotaItem{}, false
	}

	type agyBucket struct {
		ID                string   `json:"id"`
		Name              string   `json:"name"`
		Window            string   `json:"window"`
		RemainingFraction *float64 `json:"remaining_fraction"`
		ResetTime         string   `json:"reset_time"`
	}
	type agyGroup struct {
		Name        string      `json:"name"`
		Description string      `json:"description"`
		Buckets     []agyBucket `json:"buckets"`
	}
	var agyResp struct {
		Status  string     `json:"status"`
		Groups  []agyGroup `json:"groups"`
		Command struct {
			Name string `json:"name"`
			Data struct {
				Groups []agyGroup `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal([]byte(raw), &agyResp); err == nil {
		groups := agyResp.Command.Data.Groups
		if len(groups) == 0 {
			groups = agyResp.Groups
		}
		if len(groups) > 0 {
			now := time.Now().In(loc)
			var (
				buckets        []QuotaBucket
				gem5h, gemWk   *float64
				gem5hR, gemWkR string
				thirdMin       *float64
			)
			for _, g := range groups {
				displayName := g.Name
				lowName := strings.ToLower(g.Name)
				isGem := strings.Contains(lowName, "gemini")
				isThird := strings.Contains(lowName, "claude") || strings.Contains(lowName, "gpt") || strings.Contains(lowName, "3p")
				if isGem {
					displayName = "Gemini 模型统一额度（Neon / Carbon）"
				} else if isThird {
					displayName = "Claude / 第三方模型"
				}

				qb := QuotaBucket{Name: displayName}
				for _, b := range g.Buckets {
					if b.RemainingFraction == nil {
						continue
					}
					pct := clampPct((*b.RemainingFraction) * 100.0)
					resetStr := formatISO8601Reset(b.ResetTime, now)
					if resetStr == "" {
						if pct >= 99.5 {
							resetStr = "满额"
						} else {
							resetStr = "按周期重置"
						}
					}
					wLow := strings.ToLower(b.Window + " " + b.ID + " " + b.Name)
					if strings.Contains(wLow, "5h") || strings.Contains(wLow, "five hour") {
						qb.FiveHourPct = fptr(pct)
						qb.FiveHourReset = resetStr
						if isGem {
							gem5h = fptr(pct)
							gem5hR = resetStr
						}
					} else if strings.Contains(wLow, "week") {
						qb.WeeklyPct = fptr(pct)
						qb.WeeklyReset = resetStr
						if isGem {
							gemWk = fptr(pct)
							gemWkR = resetStr
						}
					}
					if isThird {
						if thirdMin == nil || pct < *thirdMin {
							thirdMin = fptr(pct)
						}
					}
				}
				switch {
				case qb.WeeklyPct != nil && qb.FiveHourPct != nil:
					qb.RemainingPct = *qb.WeeklyPct
					if *qb.FiveHourPct < qb.RemainingPct {
						qb.RemainingPct = *qb.FiveHourPct
					}
				case qb.WeeklyPct != nil:
					qb.RemainingPct = *qb.WeeklyPct
				case qb.FiveHourPct != nil:
					qb.RemainingPct = *qb.FiveHourPct
				}
				buckets = append(buckets, qb)
			}

			primaryPct := 100.0
			resetHint := "实时直连"
			if gemWk != nil {
				primaryPct = *gemWk
				if gemWkR != "" && gemWkR != "满额" {
					resetHint = "周额度 " + gemWkR + "重置"
				}
			} else if gem5h != nil {
				primaryPct = *gem5h
				if gem5hR != "" && gem5hR != "满额" {
					resetHint = "5h " + gem5hR + "重置"
				}
			} else if len(buckets) > 0 {
				primaryPct = buckets[0].RemainingPct
			}

			var subParts []string
			if gem5h != nil {
				subParts = append(subParts, fmt.Sprintf("5h %.0f%%", *gem5h))
			}
			if gemWk != nil {
				subParts = append(subParts, fmt.Sprintf("周 %.0f%%", *gemWk))
			}
			if thirdMin != nil {
				subParts = append(subParts, fmt.Sprintf("第三方 %.0f%%", *thirdMin))
			}
			subText := strings.Join(subParts, " · ")
			if subText == "" {
				subText = "agy CLI 实时直连"
			}

			return QuotaItem{
				ID:            id,
				Label:         label,
				Plan:          "agy CLI 直连",
				Status:        "ok",
				PrimaryValue:  fmt.Sprintf("%.0f%%", primaryPct),
				SubText:       subText,
				RemainingPct:  primaryPct,
				FiveHourPct:   gem5h,
				FiveHourReset: gem5hR,
				WeeklyPct:     gemWk,
				WeeklyReset:   gemWkR,
				ResetHint:     resetHint,
				Buckets:       buckets,
				UpdatedAt:     now,
			}, true
		}
	}

	// Fallback: standard InkOS QuotaItem JSON
	var item QuotaItem
	if err := json.Unmarshal([]byte(raw), &item); err == nil && (item.PrimaryValue != "" || len(item.Buckets) > 0 || item.FiveHourPct != nil) {
		item.ID = id
		if item.Label == "" {
			item.Label = label
		}
		if item.Plan == "" {
			item.Plan = "SSH agy 直连"
		}
		item.Status = "ok"
		item.UpdatedAt = time.Now().In(loc)
		return item, true
	}
	return QuotaItem{}, false
}

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func formatResetSeconds(sec int64) string {
	if sec <= 0 {
		return "即将"
	}
	if sec >= 86400 {
		return fmt.Sprintf("%d天后", (sec+43200)/86400)
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	if h > 0 {
		return fmt.Sprintf("%dh%dm后", h, m)
	}
	return fmt.Sprintf("%dm后", m)
}

// Direct OpenAI Organization Costs API (for OpenAI Admin API keys)
func fetchOpenAICosts(ctx context.Context, client *http.Client, id string, cfg config.QuotaProviderConfig, loc *time.Location) QuotaItem {
	label := cfg.Label
	if label == "" {
		label = "Codex"
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return demoQuota(id, label, loc)
	}

	now := time.Now().In(loc)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	endpoint := cfg.APIURL
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://api.openai.com/v1/organization/costs?start_time=%d&bucket_width=1d&limit=31", monthStart.Unix())
	}
	headers := map[string]string{
		"Authorization": "Bearer " + strings.TrimSpace(cfg.APIKey),
	}
	body, err := doGet(ctx, client, endpoint, headers)
	if err != nil && strings.TrimSpace(cfg.RefreshToken) != "" && (strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "403")) {
		if freshTok, _, rerr := RefreshCodexToken(ctx, client, cfg.RefreshToken); rerr == nil && freshTok != "" {
			headers["Authorization"] = "Bearer " + freshTok
			body, err = doGet(ctx, client, endpoint, headers)
		}
	}
	if err != nil {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Status:       "error",
			PrimaryValue: "连接失败",
			SubText:      truncateErr(err),
			RemainingPct: -1,
			UpdatedAt:    now,
			Err:          err.Error(),
		}
	}

	var resp struct {
		Data []struct {
			Results []struct {
				Amount struct {
					Value    float64 `json:"value"`
					Currency string  `json:"currency"`
				} `json:"amount"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Status:       "error",
			PrimaryValue: "解析失败",
			SubText:      truncateErr(err),
			RemainingPct: -1,
			UpdatedAt:    now,
			Err:          err.Error(),
		}
	}

	spent := 0.0
	for _, b := range resp.Data {
		for _, r := range b.Results {
			spent += r.Amount.Value
		}
	}
	budget := cfg.MonthlyBudgetUSD
	if budget <= 0 {
		budget = 20.0
	}
	remaining := budget - spent
	if remaining < 0 {
		remaining = 0
	}
	pct := remaining / budget * 100
	return QuotaItem{
		ID:           id,
		Label:        label,
		Plan:         "OpenAI API",
		Status:       "ok",
		PrimaryValue: fmt.Sprintf("$%.2f", remaining),
		SubText:      fmt.Sprintf("本月已用 $%.2f / 预算 $%.0f", spent, budget),
		RemainingPct: pct,
		Balance:      remaining,
		Currency:     "USD",
		ResetHint:    "月初重置",
		UpdatedAt:    now,
	}
}

// Standard InkOS JSON Quota Protocol (for Codex / Antigravity / any custom endpoint)
func fetchStandardQuotaJSON(ctx context.Context, client *http.Client, id string, cfg config.QuotaProviderConfig, loc *time.Location) QuotaItem {
	label := cfg.Label
	if label == "" {
		label = id
	}
	if strings.TrimSpace(cfg.APIURL) == "" {
		return demoQuota(id, label, loc)
	}

	headers := map[string]string{}
	for k, v := range cfg.Headers {
		headers[k] = v
	}
	if cfg.BearerToken != "" {
		headers["Authorization"] = "Bearer " + strings.TrimSpace(cfg.BearerToken)
	} else if cfg.APIKey != "" {
		headers["Authorization"] = "Bearer " + strings.TrimSpace(cfg.APIKey)
	}

	body, err := doGet(ctx, client, cfg.APIURL, headers)
	if err != nil {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Status:       "error",
			PrimaryValue: "拉取失败",
			SubText:      truncateErr(err),
			RemainingPct: -1,
			UpdatedAt:    time.Now().In(loc),
			Err:          err.Error(),
		}
	}

	var payload struct {
		Label         string        `json:"label"`
		Plan          string        `json:"plan"`
		PrimaryValue  string        `json:"primary_value"`
		SubText       string        `json:"sub_text"`
		RemainingPct  *float64      `json:"remaining_pct"`
		FiveHourPct   *float64      `json:"five_hour_pct"`
		FiveHourReset string        `json:"five_hour_reset"`
		WeeklyPct     *float64      `json:"weekly_pct"`
		WeeklyReset   string        `json:"weekly_reset"`
		Balance       float64       `json:"balance"`
		Currency      string        `json:"currency"`
		Used          float64       `json:"used"`
		Limit         float64       `json:"limit"`
		ResetHint     string        `json:"reset_hint"`
		Buckets       []QuotaBucket `json:"buckets"`
		UpdatedAt     string        `json:"updated_at"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return QuotaItem{
			ID:           id,
			Label:        label,
			Status:       "error",
			PrimaryValue: "JSON 错误",
			SubText:      truncateErr(err),
			RemainingPct: -1,
			UpdatedAt:    time.Now().In(loc),
			Err:          err.Error(),
		}
	}

	if payload.Label != "" {
		label = payload.Label
	}
	pct := -1.0
	if payload.RemainingPct != nil {
		pct = *payload.RemainingPct
	} else if payload.Limit > 0 {
		pct = (payload.Limit - payload.Used) / payload.Limit * 100
		if pct < 0 {
			pct = 0
		}
	}

	primary := payload.PrimaryValue
	if primary == "" {
		if payload.Currency != "" && payload.Balance > 0 {
			primary = fmt.Sprintf("%s %.2f", payload.Currency, payload.Balance)
		} else if pct >= 0 {
			primary = fmt.Sprintf("%.0f%%", pct)
		} else {
			primary = "正常"
		}
	}
	sub := payload.SubText
	if sub == "" && payload.Limit > 0 {
		sub = fmt.Sprintf("已用 %.1f / %.1f", payload.Used, payload.Limit)
	}
	updated := time.Now().In(loc)
	if payload.UpdatedAt != "" {
		if t, err := time.Parse(time.RFC3339, payload.UpdatedAt); err == nil {
			updated = t.In(loc)
		}
	}

	return QuotaItem{
		ID:            id,
		Label:         label,
		Plan:          payload.Plan,
		Status:        "ok",
		PrimaryValue:  primary,
		SubText:       sub,
		RemainingPct:  pct,
		FiveHourPct:   payload.FiveHourPct,
		FiveHourReset: payload.FiveHourReset,
		WeeklyPct:     payload.WeeklyPct,
		WeeklyReset:   payload.WeeklyReset,
		Balance:       payload.Balance,
		Currency:      payload.Currency,
		ResetHint:     payload.ResetHint,
		Buckets:       payload.Buckets,
		UpdatedAt:     updated,
	}
}

func fptr(v float64) *float64 { return &v }

func demoQuota(id, label string, loc *time.Location) QuotaItem {
	switch id {
	case "codex":
		return QuotaItem{
			ID:            id,
			Label:         label,
			Plan:          "Plus / Pro (示例)",
			Status:        "demo",
			PrimaryValue:  "82%",
			SubText:       "5h 总额度 82% · 周总额度 91% (示例)",
			RemainingPct:  82,
			FiveHourPct:   fptr(82),
			FiveHourReset: "2h40m后",
			WeeklyPct:     fptr(91),
			WeeklyReset:   "4天后",
			ResetHint:     "2h 40m 后重置",
			UpdatedAt:     time.Now().In(loc),
		}
	case "antigravity":
		return QuotaItem{
			ID:            id,
			Label:         label,
			Plan:          "Google AI Pro (示例)",
			Status:        "demo",
			PrimaryValue:  "80%",
			SubText:       "Gemini 统一 80% · 第三方 64% · Credits 420",
			RemainingPct:  80,
			FiveHourPct:   fptr(80),
			FiveHourReset: "3h15m后",
			WeeklyPct:     fptr(88),
			WeeklyReset:   "5天后",
			Balance:       420,
			Currency:      "CR",
			ResetHint:     "3h 15m 后刷新",
			Buckets: []QuotaBucket{
				{
					Name:          "Gemini 模型统一额度（Neon / Carbon）",
					RemainingPct:  80,
					FiveHourPct:   fptr(80),
					FiveHourReset: "3h15m后",
					WeeklyPct:     fptr(88),
					WeeklyReset:   "5天后",
				},
				{
					Name:          "Claude / 第三方模型",
					RemainingPct:  64,
					FiveHourPct:   fptr(64),
					FiveHourReset: "1h50m后",
					WeeklyPct:     fptr(72),
					WeeklyReset:   "5天后",
				},
			},
			UpdatedAt: time.Now().In(loc),
		}
	default:
		return QuotaItem{
			ID:           id,
			Label:        label,
			Plan:         "未配置",
			Status:       "unconfigured",
			PrimaryValue: "--",
			SubText:      "请在 config.json 填写 api_url",
			RemainingPct: -1,
			UpdatedAt:    time.Now().In(loc),
		}
	}
}

func truncateErr(err error) string {
	s := err.Error()
	if len(s) > 48 {
		return s[:48] + "..."
	}
	return s
}
