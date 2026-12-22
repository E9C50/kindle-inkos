package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"kindle-inkos/internal/config"
)

func FetchWeather(ctx context.Context, client *http.Client, cfg config.WeatherConfig, loc *time.Location) WeatherData {
	if !cfg.Enabled {
		return WeatherData{City: cfg.City, Condition: "已关闭"}
	}
	switch cfg.Provider {
	case "qweather":
		return fetchQWeather(ctx, client, cfg, loc)
	default:
		return fetchOpenMeteo(ctx, client, cfg, loc)
	}
}

func fetchOpenMeteo(ctx context.Context, client *http.Client, cfg config.WeatherConfig, loc *time.Location) WeatherData {
	endpoint := fmt.Sprintf(
		"https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f&current=temperature_2m,relative_humidity_2m,apparent_temperature,weather_code,wind_speed_10m&daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max&timezone=%s&forecast_days=5",
		cfg.Latitude, cfg.Longitude, url.QueryEscape(loc.String()),
	)
	body, err := doGet(ctx, client, endpoint, nil)
	if err != nil {
		return fallbackWeather(cfg.City, err)
	}

	var resp struct {
		Current struct {
			TempC      float64 `json:"temperature_2m"`
			Humidity   int     `json:"relative_humidity_2m"`
			FeelsLike  float64 `json:"apparent_temperature"`
			Code       int     `json:"weather_code"`
			WindKmh    float64 `json:"wind_speed_10m"`
		} `json:"current"`
		Daily struct {
			Time    []string  `json:"time"`
			Code    []int     `json:"weather_code"`
			TempMax []float64 `json:"temperature_2m_max"`
			TempMin []float64 `json:"temperature_2m_min"`
			PopMax  []int     `json:"precipitation_probability_max"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return fallbackWeather(cfg.City, err)
	}

	cond, icon := mapWMOCode(resp.Current.Code)
	w := WeatherData{
		City:        cfg.City,
		TempC:       resp.Current.TempC,
		FeelsLikeC:  resp.Current.FeelsLike,
		HumidityPct: resp.Current.Humidity,
		WindKmh:     resp.Current.WindKmh,
		Condition:   cond,
		Icon:        icon,
		UpdatedAt:   time.Now().In(loc),
	}

	for i := 0; i < len(resp.Daily.Time); i++ {
		dt, err := time.ParseInLocation("2006-01-02", resp.Daily.Time[i], loc)
		if err != nil {
			continue
		}
		var tMin, tMax float64
		var code, pop int
		if i < len(resp.Daily.TempMin) {
			tMin = resp.Daily.TempMin[i]
		}
		if i < len(resp.Daily.TempMax) {
			tMax = resp.Daily.TempMax[i]
		}
		if i < len(resp.Daily.Code) {
			code = resp.Daily.Code[i]
		}
		if i < len(resp.Daily.PopMax) {
			pop = resp.Daily.PopMax[i]
		}
		if i == 0 {
			w.TodayMin = tMin
			w.TodayMax = tMax
		}
		dc, di := mapWMOCode(code)
		w.Forecast = append(w.Forecast, DayForecast{
			Date:      dt,
			TempMin:   tMin,
			TempMax:   tMax,
			Condition: dc,
			Icon:      di,
			PopPct:    pop,
		})
	}
	return w
}

func fetchQWeather(ctx context.Context, client *http.Client, cfg config.WeatherConfig, loc *time.Location) WeatherData {
	if cfg.QWeatherHost == "" || cfg.QWeatherKey == "" || cfg.QWeatherLocation == "" {
		return fallbackWeather(cfg.City, fmt.Errorf("未配置和风天气 Host/Key/Location"))
	}
	nowURL := fmt.Sprintf("https://%s/v7/weather/now?location=%s", cfg.QWeatherHost, url.QueryEscape(cfg.QWeatherLocation))
	headers := map[string]string{"X-QW-Api-Key": cfg.QWeatherKey}
	body, err := doGet(ctx, client, nowURL, headers)
	if err != nil {
		return fallbackWeather(cfg.City, err)
	}
	var nowResp struct {
		Now struct {
			Temp      string `json:"temp"`
			FeelsLike string `json:"feelsLike"`
			Text      string `json:"text"`
			Humidity  string `json:"humidity"`
			WindSpeed string `json:"windSpeed"`
			Icon      string `json:"icon"`
		} `json:"now"`
	}
	if err := json.Unmarshal(body, &nowResp); err != nil {
		return fallbackWeather(cfg.City, err)
	}

	tempC, _ := strconv.ParseFloat(nowResp.Now.Temp, 64)
	feels, _ := strconv.ParseFloat(nowResp.Now.FeelsLike, 64)
	hum, _ := strconv.Atoi(nowResp.Now.Humidity)
	wind, _ := strconv.ParseFloat(nowResp.Now.WindSpeed, 64)

	w := WeatherData{
		City:        cfg.City,
		TempC:       tempC,
		FeelsLikeC:  feels,
		HumidityPct: hum,
		WindKmh:     wind,
		Condition:   nowResp.Now.Text,
		Icon:        mapQWeatherIcon(nowResp.Now.Icon),
		UpdatedAt:   time.Now().In(loc),
	}

	dailyURL := fmt.Sprintf("https://%s/v7/weather/3d?location=%s", cfg.QWeatherHost, url.QueryEscape(cfg.QWeatherLocation))
	if dBody, err := doGet(ctx, client, dailyURL, headers); err == nil {
		var dResp struct {
			Daily []struct {
				FxDate  string `json:"fxDate"`
				TempMax string `json:"tempMax"`
				TempMin string `json:"tempMin"`
				TextDay string `json:"textDay"`
				IconDay string `json:"iconDay"`
			} `json:"daily"`
		}
		if json.Unmarshal(dBody, &dResp) == nil {
			for i, d := range dResp.Daily {
				dt, _ := time.ParseInLocation("2006-01-02", d.FxDate, loc)
				tMin, _ := strconv.ParseFloat(d.TempMin, 64)
				tMax, _ := strconv.ParseFloat(d.TempMax, 64)
				if i == 0 {
					w.TodayMin = tMin
					w.TodayMax = tMax
				}
				w.Forecast = append(w.Forecast, DayForecast{
					Date:      dt,
					TempMin:   tMin,
					TempMax:   tMax,
					Condition: d.TextDay,
					Icon:      mapQWeatherIcon(d.IconDay),
				})
			}
		}
	}
	return w
}

func fallbackWeather(city string, err error) WeatherData {
	return WeatherData{
		City:      city,
		Condition: "离线",
		Icon:      IconCloudy,
		Err:       err.Error(),
	}
}

func mapWMOCode(code int) (string, WeatherIcon) {
	switch {
	case code == 0:
		return "晴", IconSunny
	case code == 1 || code == 2:
		return "多云", IconPartlyCloudy
	case code == 3:
		return "阴", IconCloudy
	case code == 45 || code == 48:
		return "雾", IconFog
	case code >= 51 && code <= 57:
		return "毛毛雨", IconRain
	case code >= 61 && code <= 67:
		return "降雨", IconRain
	case code >= 71 && code <= 77:
		return "降雪", IconSnow
	case code >= 80 && code <= 82:
		return "阵雨", IconRain
	case code >= 85 && code <= 86:
		return "阵雪", IconSnow
	case code >= 95:
		return "雷阵雨", IconStorm
	default:
		return "多云", IconPartlyCloudy
	}
}

func mapQWeatherIcon(code string) WeatherIcon {
	switch {
	case code == "100" || code == "150":
		return IconSunny
	case code == "101" || code == "102" || code == "103" || code == "151":
		return IconPartlyCloudy
	case code == "104":
		return IconCloudy
	case len(code) > 0 && code[0] == '3':
		if code == "302" || code == "303" || code == "304" {
			return IconStorm
		}
		return IconRain
	case len(code) > 0 && code[0] == '4':
		return IconSnow
	case len(code) > 0 && code[0] == '5':
		return IconFog
	default:
		return IconPartlyCloudy
	}
}
