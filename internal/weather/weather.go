package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	httpClient *http.Client
}

type Query struct {
	City      string  `json:"city,omitempty" jsonschema_description:"City name, for example Beijing or Shanghai"`
	Latitude  float64 `json:"latitude,omitempty" jsonschema_description:"Latitude. Use with longitude when coordinates are known"`
	Longitude float64 `json:"longitude,omitempty" jsonschema_description:"Longitude. Use with latitude when coordinates are known"`
	Locale    string  `json:"locale,omitempty" jsonschema_description:"Response locale, such as zh-CN or en-US"`
}

type Report struct {
	Location         string  `json:"location"`
	Latitude         float64 `json:"latitude"`
	Longitude        float64 `json:"longitude"`
	Timezone         string  `json:"timezone"`
	Temperature      float64 `json:"temperature"`
	ApparentTemp     float64 `json:"apparent_temperature"`
	RelativeHumidity int     `json:"relative_humidity"`
	WindSpeed        float64 `json:"wind_speed"`
	WindDirection    int     `json:"wind_direction"`
	WeatherCode      int     `json:"weather_code"`
	Condition        string  `json:"condition"`
	IsDay            bool    `json:"is_day"`
	ObservedAt       string  `json:"observed_at"`
	Summary          string  `json:"summary"`
}

func NewClient() *Client {
	return &Client{httpClient: &http.Client{Timeout: 12 * time.Second}}
}

func (c *Client) Current(ctx context.Context, q Query) (*Report, error) {
	q.City = strings.TrimSpace(q.City)
	q.Locale = strings.TrimSpace(q.Locale)

	lat, lon := q.Latitude, q.Longitude
	location := "当前位置"
	if q.City != "" {
		geo, err := c.geocode(ctx, q.City, q.Locale)
		if err != nil {
			return nil, err
		}
		lat, lon = geo.Latitude, geo.Longitude
		location = geo.Name
		if geo.Admin1 != "" {
			location += ", " + geo.Admin1
		}
		if geo.Country != "" {
			location += ", " + geo.Country
		}
	}

	if lat == 0 && lon == 0 {
		return nil, errors.New("city or latitude/longitude is required")
	}

	endpoint, err := url.Parse("https://api.open-meteo.com/v1/forecast")
	if err != nil {
		return nil, err
	}
	values := endpoint.Query()
	values.Set("latitude", fmt.Sprintf("%.6f", lat))
	values.Set("longitude", fmt.Sprintf("%.6f", lon))
	values.Set("timezone", "auto")
	values.Set("current", "temperature_2m,relative_humidity_2m,apparent_temperature,is_day,weather_code,wind_speed_10m,wind_direction_10m")
	endpoint.RawQuery = values.Encode()

	var payload forecastResponse
	if err := c.getJSON(ctx, endpoint.String(), &payload); err != nil {
		return nil, err
	}
	if payload.Current.Time == "" {
		return nil, errors.New("weather service returned an empty current report")
	}

	report := &Report{
		Location:         location,
		Latitude:         lat,
		Longitude:        lon,
		Timezone:         payload.Timezone,
		Temperature:      payload.Current.Temperature,
		ApparentTemp:     payload.Current.ApparentTemperature,
		RelativeHumidity: payload.Current.RelativeHumidity,
		WindSpeed:        payload.Current.WindSpeed,
		WindDirection:    payload.Current.WindDirection,
		WeatherCode:      payload.Current.WeatherCode,
		Condition:        conditionZH(payload.Current.WeatherCode),
		IsDay:            payload.Current.IsDay == 1,
		ObservedAt:       payload.Current.Time,
	}
	report.Summary = fmt.Sprintf("%s当前%s，气温%.1f°C，体感%.1f°C，湿度%d%%，风速%.1f km/h。",
		report.Location, report.Condition, report.Temperature, report.ApparentTemp, report.RelativeHumidity, report.WindSpeed)
	return report, nil
}

func (c *Client) geocode(ctx context.Context, city, locale string) (*geoResult, error) {
	endpoint, err := url.Parse("https://geocoding-api.open-meteo.com/v1/search")
	if err != nil {
		return nil, err
	}
	values := endpoint.Query()
	values.Set("name", city)
	values.Set("count", "1")
	values.Set("format", "json")
	if strings.HasPrefix(strings.ToLower(locale), "zh") {
		values.Set("language", "zh")
	}
	endpoint.RawQuery = values.Encode()

	var payload geoResponse
	if err := c.getJSON(ctx, endpoint.String(), &payload); err != nil {
		return nil, err
	}
	if len(payload.Results) == 0 {
		return nil, fmt.Errorf("no location found for %q", city)
	}
	return &payload.Results[0], nil
}

func (c *Client) getJSON(ctx context.Context, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "eino-weather-agent/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("weather service returned HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return err
	}
	return nil
}

type geoResponse struct {
	Results []geoResult `json:"results"`
}

type geoResult struct {
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Country   string  `json:"country"`
	Admin1    string  `json:"admin1"`
}

type forecastResponse struct {
	Timezone string `json:"timezone"`
	Current  struct {
		Time                string  `json:"time"`
		Temperature         float64 `json:"temperature_2m"`
		RelativeHumidity    int     `json:"relative_humidity_2m"`
		ApparentTemperature float64 `json:"apparent_temperature"`
		IsDay               int     `json:"is_day"`
		WeatherCode         int     `json:"weather_code"`
		WindSpeed           float64 `json:"wind_speed_10m"`
		WindDirection       int     `json:"wind_direction_10m"`
	} `json:"current"`
}

func conditionZH(code int) string {
	switch code {
	case 0:
		return "晴朗"
	case 1, 2:
		return "少云"
	case 3:
		return "多云"
	case 45, 48:
		return "有雾"
	case 51, 53, 55:
		return "毛毛雨"
	case 56, 57:
		return "冻毛毛雨"
	case 61, 63, 65:
		return "降雨"
	case 66, 67:
		return "冻雨"
	case 71, 73, 75:
		return "降雪"
	case 77:
		return "雪粒"
	case 80, 81, 82:
		return "阵雨"
	case 85, 86:
		return "阵雪"
	case 95:
		return "雷暴"
	case 96, 99:
		return "雷暴伴冰雹"
	default:
		return "未知天气"
	}
}
