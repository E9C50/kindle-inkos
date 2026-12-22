package providers

import "time"

type WeatherIcon string

const (
	IconSunny        WeatherIcon = "sunny"
	IconPartlyCloudy WeatherIcon = "partly_cloudy"
	IconCloudy       WeatherIcon = "cloudy"
	IconFog          WeatherIcon = "fog"
	IconRain         WeatherIcon = "rain"
	IconStorm        WeatherIcon = "storm"
	IconSnow         WeatherIcon = "snow"
)

type DayForecast struct {
	Date      time.Time   `json:"date"`
	TempMin   float64     `json:"temp_min"`
	TempMax   float64     `json:"temp_max"`
	Condition string      `json:"condition"`
	Icon      WeatherIcon `json:"icon"`
	PopPct    int         `json:"pop_pct"`
}

type WeatherData struct {
	City        string        `json:"city"`
	TempC       float64       `json:"temp_c"`
	FeelsLikeC  float64       `json:"feels_like_c"`
	HumidityPct int           `json:"humidity_pct"`
	WindKmh     float64       `json:"wind_kmh"`
	Condition   string        `json:"condition"`
	Icon        WeatherIcon   `json:"icon"`
	TodayMin    float64       `json:"today_min"`
	TodayMax    float64       `json:"today_max"`
	Forecast    []DayForecast `json:"forecast"`
	UpdatedAt   time.Time     `json:"updated_at"`
	Err         string        `json:"err,omitempty"`
}

type CalendarEvent struct {
	Title    string    `json:"title"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	AllDay   bool      `json:"all_day,omitempty"`
	Location string    `json:"location,omitempty"`
	Source   string    `json:"source,omitempty"`
}

type QuotaBucket struct {
	Name          string   `json:"name"`
	RemainingPct  float64  `json:"remaining_pct"` // fallback single bar (0..100)
	ResetHint     string   `json:"reset_hint,omitempty"`
	FiveHourPct   *float64 `json:"five_hour_pct,omitempty"`
	FiveHourReset string   `json:"five_hour_reset,omitempty"`
	WeeklyPct     *float64 `json:"weekly_pct,omitempty"`
	WeeklyReset   string   `json:"weekly_reset,omitempty"`
}

type QuotaItem struct {
	ID            string        `json:"id"`
	Label         string        `json:"label"`
	Plan          string        `json:"plan,omitempty"`
	Status        string        `json:"status"` // "ok" | "demo" | "unconfigured" | "error"
	PrimaryValue  string        `json:"primary_value"`
	SubText       string        `json:"sub_text"`
	RemainingPct  float64       `json:"remaining_pct"` // 0..100, -1 if N/A
	FiveHourPct   *float64      `json:"five_hour_pct,omitempty"`
	FiveHourReset string        `json:"five_hour_reset,omitempty"`
	WeeklyPct     *float64      `json:"weekly_pct,omitempty"`
	WeeklyReset   string        `json:"weekly_reset,omitempty"`
	Balance       float64       `json:"balance,omitempty"`
	Currency      string        `json:"currency,omitempty"`
	Granted       float64       `json:"granted,omitempty"`
	ToppedUp      float64       `json:"topped_up,omitempty"`
	ResetHint     string        `json:"reset_hint,omitempty"`
	Buckets       []QuotaBucket `json:"buckets,omitempty"`
	UpdatedAt     time.Time     `json:"updated_at"`
	Err           string        `json:"err,omitempty"`
}

type ServerMetric struct {
	Name        string    `json:"name"`
	Host        string    `json:"host"`
	Status      string    `json:"status"` // "online" | "offline" | "demo" | "error"
	UptimeSec   int64     `json:"uptime_sec"`
	CPUPct      float64   `json:"cpu_pct"`
	MemUsedGB   float64   `json:"mem_used_gb"`
	MemTotalGB  float64   `json:"mem_total_gb"`
	DiskUsedGB  float64   `json:"disk_used_gb"`
	DiskTotalGB float64   `json:"disk_total_gb"`
	Load1       float64   `json:"load_1m"`
	Load5       float64   `json:"load_5m"`
	Load15      float64   `json:"load_15m"`
	NetRxKBps   float64   `json:"net_rx_kbps"`
	NetTxKBps   float64   `json:"net_tx_kbps"`
	TempC       float64   `json:"temp_c,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
	Err         string    `json:"err,omitempty"`
}

func (s ServerMetric) MemPct() float64 {
	if s.MemTotalGB <= 0 {
		return 0
	}
	v := s.MemUsedGB / s.MemTotalGB * 100
	if v > 100 {
		return 100
	}
	return v
}

func (s ServerMetric) DiskPct() float64 {
	if s.DiskTotalGB <= 0 {
		return 0
	}
	v := s.DiskUsedGB / s.DiskTotalGB * 100
	if v > 100 {
		return 100
	}
	return v
}

type Snapshot struct {
	Weather   WeatherData     `json:"weather"`
	Events    []CalendarEvent `json:"events"`
	Quotas    []QuotaItem     `json:"quotas"`
	Servers   []ServerMetric  `json:"servers"`
	SyncedAt  time.Time       `json:"synced_at"`
	LastError string          `json:"last_error,omitempty"`
}
