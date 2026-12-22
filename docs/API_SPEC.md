# Wi-Fi 数据源与标准 JSON 协议规范

所有数据均由 Kindle 直接通过 Wi-Fi 获取，**不需要 PC 作为服务器**，也支持 **零第三方服务纯直连** 或 **在设置里配置你自己的统一聚合服务器**。

固件内嵌网页配网中心：在 Kindle 打开 **设置 → 配置服务器与数据源**，即可用手机扫码（`http://<Kindle_IP>:8088`）可视化填写全部服务器、SSH、AI 额度与日历配置并热加载生效。

---

## 0. 零第三方服务直连能力一览

| 模块 | Kindle 直接获取方式（零第三方服务） | 备注 |
| :--- | :--- | :--- |
| **服务器监控** | **Kindle 内置纯 Go SSH 直连**（`protocol: "ssh"`） | 服务器零安装、零 Agent，直读 `/proc/stat`、`/proc/meminfo`、`df` |
| **DeepSeek 额度** | Kindle 直连 `https://api.deepseek.com/user/balance` | 填写 DeepSeek API Key |
| **Codex 额度** | Kindle 直连 `https://chatgpt.com/backend-api/wham/usage`（`codex_wham`）或 OpenAI Costs API | 填写 `~/.codex/auth.json` 的 `access_token`（国内可配 `proxy_url`） |
| **Antigravity 额度** | 无官方独立公网 API Key；可通过你自己的 Linux 服务器 **SSH 执行官方 `agy usage --json`**（`mode: "ssh_agy"`），或通过统一聚合服务器 `/api/bundle` 提供 | 零第三方中转 |
| **日程日历** | Kindle 直连 `.ics` 订阅链接（支持可选 Basic Auth） | 兼容 iCloud / Google / 飞书 / 钉钉 / Nextcloud |
| **天气** | Kindle 直连 Open-Meteo / 和风天气 | 免费免 Key |

## 0.5 统一聚合服务器协议 (`hub` / `GET /api/bundle`)

如果你希望在「设置」里只配一台自己的服务器来统一提供**服务器监控 + AI 额度 + 日程**，服务器返回如下 JSON 即可（项目自带的 `tools/server-probe` 已原生支持 `/api/bundle`）：

```json
{
  "servers": [ { "name": "主服务器", "status": "online", "cpu_pct": 23.5, "mem_used_gb": 5.4, "mem_total_gb": 16.0, "disk_used_gb": 68, "disk_total_gb": 200 } ],
  "quotas": [ { "id": "antigravity", "label": "Antigravity", "primary_value": "80%", "remaining_pct": 80 } ],
  "events": [ { "title": "项目评审", "start": "2026-12-22T20:00:00+08:00", "end": "2026-12-22T21:00:00+08:00" } ],
  "calendar_ics": "可选：直接内嵌原始 .ics 文本"
}
```

---

## 1. 天气 (`weather`)

- **默认 `open-meteo`（免费免 Key）**：只需设置 `city`、`latitude`、`longitude`。
- **可选 `qweather`（和风天气）**：设置 `provider: "qweather"` 及 `qweather_host`、`qweather_key`、`qweather_location`。

## 2. 日程日历 (`calendar`)

- 在 `ics_urls` 填入一个或多个标准 `.ics` 订阅链接（支持 Apple iCloud、Google Calendar、飞书、钉钉、Nextcloud CalDAV 导出等）。
- 固件内置 RFC 5545 解析器，支持全天事件、时区转换和常见重复规则（`DAILY`/`WEEKLY`/`MONTHLY`/`YEARLY`）。

## 3. DeepSeek 余额监控 (`quotas.deepseek`)

官方直连接口，填写你的 `api_key` 即可：
```json
"deepseek": {
  "enabled": true,
  "mode": "deepseek_api",
  "label": "DeepSeek",
  "api_url": "https://api.deepseek.com/user/balance",
  "api_key": "sk-xxxxxxxxxxxxxxxx",
  "budget_cny": 100.0
}
```

## 4. Codex & Antigravity 额度监控 (`quotas.codex` / `quotas.antigravity`)

- **OpenAI API 按量用户（Codex）**：可将 `mode` 设为 `"openai_costs"` 并填入 OpenAI Org Admin Key，直连 `https://api.openai.com/v1/organization/costs`。
- **订阅制 Codex / Antigravity 标准 JSON 协议（`mode: "json_url"`）**：
  由于 Antigravity 目前无官方公开云端 REST 额度查询接口、订阅制 Codex 需 OAuth 会话，固件预留了统一标准 JSON 协议，你只需指向任意可访问的 JSON URL（如你自己的 Linux 服务器或 Cloudflare Worker）：

**Codex 示例（单一总额度：5 小时 + 周额度）：**
```json
{
  "label": "Codex",
  "plan": "Plus / Pro",
  "primary_value": "82%",
  "sub_text": "5h 总额度 82% · 周总额度 91%",
  "remaining_pct": 82,
  "five_hour_pct": 82,
  "five_hour_reset": "2h40m后",
  "weekly_pct": 91,
  "weekly_reset": "4天后",
  "reset_hint": "2h 40m 后重置",
  "updated_at": "2026-12-22T19:40:00+08:00"
}
```

**Antigravity 示例（Gemini 统一额度 + 第三方模型额度，各带 5 小时与周额度进度条）：**
```json
{
  "label": "Antigravity",
  "plan": "Google AI Pro",
  "primary_value": "80%",
  "sub_text": "Gemini 统一 80% · 第三方 64% · Credits 420",
  "remaining_pct": 80,
  "five_hour_pct": 80,
  "five_hour_reset": "3h15m后",
  "weekly_pct": 88,
  "weekly_reset": "5天后",
  "balance": 420,
  "currency": "CR",
  "reset_hint": "3h 15m 后刷新",
  "buckets": [
    {
      "name": "Gemini 模型统一额度（Neon / Carbon）",
      "five_hour_pct": 80,
      "five_hour_reset": "3h15m后",
      "weekly_pct": 88,
      "weekly_reset": "5天后"
    },
    {
      "name": "Claude / 第三方模型",
      "five_hour_pct": 64,
      "five_hour_reset": "1h50m后",
      "weekly_pct": 72,
      "weekly_reset": "5天后"
    }
  ],
  "updated_at": "2026-12-22T19:40:00+08:00"
}
```

> 提示：项目自带的 `tools/server-probe` 不仅提供 `/metrics.json`，还附带 `/quotas/<name>.json` 读写端点，可直接顺手托管 `codex.json` 和 `antigravity.json`！

## 5. 服务器性能监控 (`servers`)

支持两种协议：
1. **`protocol: "nezha"`**：直接填写哪吒监控 API URL 与 Token。
2. **`protocol: "inkos_json"`**：指向 `tools/server-probe` 或任意返回以下 JSON 的接口：

```json
{
  "name": "主服务器",
  "host": "10.0.0.10",
  "status": "online",
  "uptime_sec": 3654000,
  "cpu_pct": 23.5,
  "mem_used_gb": 5.4,
  "mem_total_gb": 16.0,
  "disk_used_gb": 68.0,
  "disk_total_gb": 200.0,
  "load_1m": 0.42,
  "load_5m": 0.38,
  "load_15m": 0.31,
  "net_rx_kbps": 412,
  "net_tx_kbps": 128,
  "temp_c": 44,
  "updated_at": "2026-12-22T19:40:00+08:00"
}
```

### 在自己的 Linux 服务器上部署极简探针（可选）
```bash
# 将 dist/server-probe-linux-amd64 上传至你的 Linux 服务器
chmod +x server-probe-linux-amd64
./server-probe-linux-amd64 -listen :9109 -token YOUR_SECRET -name "主服务器" -quotas-dir ./quotas
```
