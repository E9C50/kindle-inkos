package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata"
)

type Config struct {
	Device   DeviceConfig   `json:"device"`
	Network  NetworkConfig  `json:"network"`
	Hub      HubConfig      `json:"hub"`
	Weather  WeatherConfig  `json:"weather"`
	Calendar CalendarConfig `json:"calendar"`
	Quotas   QuotasConfig   `json:"quotas"`
	Servers  []ServerConfig `json:"servers"`
	Cover    CoverConfig    `json:"cover"`
	Portal   PortalConfig   `json:"portal"`
	WeRead   WeReadConfig   `json:"weread"`
}

type WeReadConfig struct {
	APIKey        string   `json:"api_key,omitempty"`
	Cookie        string   `json:"cookie,omitempty"`
	LocalBookDirs []string `json:"local_book_dirs,omitempty"`
}

type DeviceConfig struct {
	Name               string   `json:"name"`
	Width              int      `json:"width"`
	Height             int      `json:"height"`
	Timezone           string   `json:"timezone"`
	FullRefreshEvery     int      `json:"full_refresh_every"`
	RefreshIntervalMin   int      `json:"refresh_interval_min"`
	IdleToCoverSec       int      `json:"idle_to_cover_sec"`
	CoverBacklightOffSec int      `json:"cover_backlight_off_sec"` // 5/15/30 seconds, or -1 = never turn off
	DeepSleepEnabled     bool     `json:"deep_sleep_enabled"`
	WiFiPowerSave      bool     `json:"wifi_power_save"`
	FrontlightDefault  int      `json:"frontlight_default"`
	KOReaderScript     string   `json:"koreader_script"`
	FontPaths          []string `json:"font_paths"`
	BoldFontPaths      []string `json:"bold_font_paths"`
	MonoFontPaths      []string `json:"mono_font_paths"`
}

type NetworkConfig struct {
	TimeoutSec    int    `json:"timeout_sec"`
	ProxyURL      string `json:"proxy_url"`
	ProxyDisabled bool   `json:"proxy_disabled,omitempty"`
	CacheDir      string `json:"cache_dir"`
}

func (n NetworkConfig) EffectiveProxyURL() string {
	if n.ProxyDisabled {
		return ""
	}
	u := strings.TrimSpace(n.ProxyURL)
	if u != "" && !strings.Contains(u, "://") {
		u = "http://" + u
	}
	return u
}

// HubConfig configures an optional user-owned server that can centrally supply
// server monitoring, AI quotas, and calendar events (configured right inside Settings).
type HubConfig struct {
	Mode            string `json:"mode"` // "direct" | "hub" | "hybrid"
	BaseURL         string `json:"base_url"`
	BearerToken     string `json:"bearer_token"`
	BundlePath      string `json:"bundle_path"`
	ProvideServers  bool   `json:"provide_servers"`
	ProvideQuotas   bool   `json:"provide_quotas"`
	ProvideCalendar bool   `json:"provide_calendar"`
}

type PortalConfig struct {
	Port int `json:"port"` // Built-in Kindle Wi-Fi Web Config Portal port (default 8088)
}

type WeatherConfig struct {
	Enabled          bool    `json:"enabled"`
	Provider         string  `json:"provider"` // "open-meteo" | "qweather"
	City             string  `json:"city"`
	Latitude         float64 `json:"latitude"`
	Longitude        float64 `json:"longitude"`
	QWeatherHost     string  `json:"qweather_host"`
	QWeatherKey      string  `json:"qweather_key"`
	QWeatherLocation string  `json:"qweather_location"`
}

type CalendarConfig struct {
	Enabled         bool     `json:"enabled"`
	ICSURLs         []string `json:"ics_urls"`
	ICSAuthUser     string   `json:"ics_auth_user,omitempty"`
	ICSAuthPass     string   `json:"ics_auth_pass,omitempty"`
	LocalEventsFile string   `json:"local_events_file"`
	MaxDaysAhead    int      `json:"max_days_ahead"`
}

type QuotasConfig struct {
	DeepSeek    QuotaProviderConfig   `json:"deepseek"`
	Codex       QuotaProviderConfig   `json:"codex"`
	Antigravity QuotaProviderConfig   `json:"antigravity"`
	Extra       []QuotaProviderConfig `json:"extra"`
}

type QuotaProviderConfig struct {
	Enabled          bool              `json:"enabled"`
	Mode             string            `json:"mode"` // "deepseek_api" | "codex_wham" | "openai_costs" | "ssh_agy" | "json_url"
	Label            string            `json:"label"`
	APIURL           string            `json:"api_url"`
	APIKey           string            `json:"api_key"`
	BearerToken      string            `json:"bearer_token"`
	RefreshToken     string            `json:"refresh_token,omitempty"`
	AccountID         string            `json:"account_id,omitempty"`          // Optional ChatGPT-Account-Id for codex_wham
	ProjectID         string            `json:"project_id,omitempty"`          // Optional Google Cloud project_id for antigravity_oauth
	OAuthClientID     string            `json:"oauth_client_id,omitempty"`     // Optional Google OAuth Client ID for antigravity_oauth
	OAuthClientSecret string            `json:"oauth_client_secret,omitempty"` // Optional Google OAuth Client Secret for antigravity_oauth
	Headers          map[string]string `json:"headers,omitempty"`
	BudgetCNY        float64           `json:"budget_cny,omitempty"`
	MonthlyBudgetUSD float64           `json:"monthly_budget_usd,omitempty"`
	// For mode == "ssh_agy": execute `agy usage --json` over SSH on one of your own Linux servers
	SSHServerIndex int    `json:"ssh_server_index,omitempty"`
	SSHCommand     string `json:"ssh_command,omitempty"`
}

type ServerConfig struct {
	Name        string            `json:"name"`
	Protocol    string            `json:"protocol"` // "ssh" | "inkos_json" | "nezha"
	URL         string            `json:"url,omitempty"`
	BearerToken string            `json:"bearer_token,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	HostHint    string            `json:"host_hint,omitempty"`
	// Direct SSH fields (Kindle queries Linux server directly over SSH, zero agent required!)
	SSHHost       string `json:"ssh_host,omitempty"`
	SSHPort       int    `json:"ssh_port,omitempty"`
	SSHUser       string `json:"ssh_user,omitempty"`
	SSHPassword   string `json:"ssh_password,omitempty"`
	SSHPrivateKey string `json:"ssh_private_key,omitempty"`
	SSHDiskPath   string `json:"ssh_disk_path,omitempty"`
}

type CoverConfig struct {
	Dir        string `json:"dir"`
	RotateMode string `json:"rotate_mode"` // "daily" | "hourly" | "manual"
	Overlay    string `json:"overlay"`     // "minimal" | "statusbar" | "none"
	Dither     bool   `json:"dither"`
	Quote      string `json:"quote"`
}

func Default() *Config {
	return &Config{
		Device: DeviceConfig{
			Name:               "Kindle Paperwhite 3",
			Width:              1072,
			Height:             1448,
			Timezone:           "Asia/Shanghai",
			FullRefreshEvery:     8,
			RefreshIntervalMin:   15,
			IdleToCoverSec:       180,
			CoverBacklightOffSec: 5,
			DeepSleepEnabled:     false,
			WiFiPowerSave:        false,
			FrontlightDefault:  0,
			KOReaderScript:     "/mnt/us/koreader/koreader.sh",
			FontPaths: []string{
				"./fonts/NotoSansSC-Medium.ttf",
				"./fonts/msyh.ttc",
				"/mnt/us/inkos/fonts/font.ttc",
				"/mnt/us/inkos/fonts/font.ttf",
				"/usr/java/lib/fonts/STHeitiMedium.ttf",
				"/usr/java/lib/fonts/STSongMedium.ttf",
				"/usr/java/lib/fonts/DroidSansFallback.ttf",
				"C:/Windows/Fonts/msyh.ttc",
				"C:/Windows/Fonts/simhei.ttf",
				"C:/Windows/Fonts/Dengb.ttf",
			},
			BoldFontPaths: []string{
				"./fonts/NotoSansSC-Bold.ttf",
				"./fonts/msyhbd.ttc",
				"/mnt/us/inkos/fonts/font-bold.ttc",
				"/mnt/us/inkos/fonts/font-bold.ttf",
				"/usr/java/lib/fonts/STHeitiMedium.ttf",
				"C:/Windows/Fonts/msyhbd.ttc",
				"C:/Windows/Fonts/simhei.ttf",
				"C:/Windows/Fonts/Dengb.ttf",
			},
			MonoFontPaths: []string{
				"./fonts/CascadiaMono.ttf",
				"/mnt/us/inkos/fonts/mono.ttf",
				"C:/Windows/Fonts/CascadiaMono.ttf",
				"C:/Windows/Fonts/consola.ttf",
			},
		},
		Network: NetworkConfig{
			TimeoutSec: 12,
			CacheDir:   "./cache",
		},
		Hub: HubConfig{
			Mode:            "hybrid",
			BundlePath:      "/api/bundle",
			ProvideServers:  true,
			ProvideQuotas:   true,
			ProvideCalendar: true,
		},
		Portal: PortalConfig{
			Port: 8088,
		},
		WeRead: WeReadConfig{
			LocalBookDirs: []string{"/mnt/us/documents", "./books"},
		},
		Weather: WeatherConfig{
			Enabled:   true,
			Provider:  "open-meteo",
			City:      "上海",
			Latitude:  31.2304,
			Longitude: 121.4737,
		},
		Calendar: CalendarConfig{
			Enabled:         true,
			LocalEventsFile: "./events.sample.json",
			MaxDaysAhead:    14,
		},
		Quotas: QuotasConfig{
			DeepSeek: QuotaProviderConfig{
				Enabled:   true,
				Mode:      "deepseek_api",
				Label:     "DeepSeek",
				APIURL:    "https://api.deepseek.com/user/balance",
				BudgetCNY: 100.0,
			},
			Codex: QuotaProviderConfig{
				Enabled:          true,
				Mode:             "codex_wham",
				Label:            "Codex",
				APIURL:           "https://chatgpt.com/backend-api/wham/usage",
				MonthlyBudgetUSD: 20.0,
			},
			Antigravity: QuotaProviderConfig{
				Enabled:        true,
				Mode:           "json_url",
				Label:          "Antigravity",
				SSHServerIndex: 0,
				SSHCommand:     "agy usage --json",
			},
		},
		Servers: []ServerConfig{
			{
				Name:        "主服务器 (示例)",
				Protocol:    "ssh",
				SSHPort:     22,
				SSHUser:     "root",
				SSHDiskPath: "/",
				HostHint:    "未配置 SSH/URL (示例数据)",
			},
			{
				Name:        "香港节点 (示例)",
				Protocol:    "ssh",
				SSHPort:     22,
				SSHUser:     "root",
				SSHDiskPath: "/",
				HostHint:    "未配置 SSH/URL (示例数据)",
			},
		},
		Cover: CoverConfig{
			Dir:        "./covers",
			RotateMode: "daily",
			Overlay:    "minimal",
			Dither:     true,
			Quote:      "少即是多 · 专注当下",
		},
	}
}

func Load(path string) (*Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.normalize(filepath.Dir(path))
	return cfg, nil
}

func (c *Config) normalize(baseDir string) {
	if c.Device.Width <= 0 {
		c.Device.Width = 1072
	}
	if c.Device.Height <= 0 {
		c.Device.Height = 1448
	}
	if c.Device.FullRefreshEvery <= 0 {
		c.Device.FullRefreshEvery = 8
	}
	if c.Device.RefreshIntervalMin <= 0 {
		c.Device.RefreshIntervalMin = 15
	}
	if c.Device.CoverBacklightOffSec == 0 {
		c.Device.CoverBacklightOffSec = 5
	}
	if c.Network.TimeoutSec <= 0 {
		c.Network.TimeoutSec = 12
	}
	if c.Calendar.MaxDaysAhead <= 0 {
		c.Calendar.MaxDaysAhead = 14
	}
	if c.Network.CacheDir == "" {
		c.Network.CacheDir = filepath.Join(baseDir, "cache")
	}
	if c.Hub.Mode == "" {
		c.Hub.Mode = "hybrid"
	}
	if c.Hub.BundlePath == "" {
		c.Hub.BundlePath = "/api/bundle"
	}
	if c.Portal.Port <= 0 {
		c.Portal.Port = 8088
	}
	if len(c.WeRead.LocalBookDirs) == 0 {
		c.WeRead.LocalBookDirs = []string{"/mnt/us/documents", "./books"}
	}
	for i := range c.Servers {
		if c.Servers[i].SSHPort <= 0 {
			c.Servers[i].SSHPort = 22
		}
		if c.Servers[i].SSHDiskPath == "" {
			c.Servers[i].SSHDiskPath = "/"
		}
	}
}

// Save atomically persists configuration JSON to disk (safe on embedded flash storage).
func Save(path string, cfg *Config) error {
	if path == "" {
		path = "config.json"
	}
	cfg.normalize(filepath.Dir(path))
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0755)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0600); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows fallback when destination exists
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("replace config: %w", err2)
		}
	}
	return nil
}

func (c *Config) Location() *time.Location {
	if c.Device.Timezone == "" {
		return time.Local
	}
	loc, err := time.LoadLocation(c.Device.Timezone)
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}
