package main

// 음성 명령 "오늘 날씨 알려 줘": 브라우저에 네이버 날씨를 띄우고, Open-Meteo(가입·키 없음) 숫자로 요약을 만들어 읽어 줌.
// 지역: 말한 곳 → voice.json "region" (위치를 짐작하지 않음. 정하지 않았으면 브라우저만, 네이버가 접속 위치로 보여 줌)

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	wxHTTP    = &http.Client{Timeout: 10 * time.Second}
	wxGeoBase = "https://geocoding-api.open-meteo.com"
	wxFcBase  = "https://api.open-meteo.com"
	wxOpen    = func(u string) { shellOpen(u) }
)

// 자주 말하는 곳은 바로 (지오코딩이 동네 이름을 엉뚱하게 고르지 않게)
var wxCities = map[string][2]float64{
	"서울": {37.5665, 126.978}, "부산": {35.1796, 129.0756}, "인천": {37.4563, 126.7052}, "대구": {35.8714, 128.6014},
	"대전": {36.3504, 127.3845}, "광주": {35.1595, 126.8526}, "울산": {35.5384, 129.3114}, "세종": {36.48, 127.289},
	"수원": {37.2636, 127.0286}, "성남": {37.4201, 127.1262}, "고양": {37.6584, 126.832}, "용인": {37.2411, 127.1776},
	"제주": {33.4996, 126.5312}, "서귀포": {33.2541, 126.56}, "춘천": {37.8813, 127.7298}, "강릉": {37.7519, 128.8761},
	"청주": {36.6424, 127.489}, "천안": {36.8151, 127.1139}, "전주": {35.8242, 127.148}, "포항": {36.019, 129.3435},
	"창원": {35.2281, 128.6811}, "여수": {34.7604, 127.6622}, "목포": {34.8118, 126.3922}, "경주": {35.8562, 129.2247},
}

func wxPlace(name string) (string, float64, float64, error) {
	n := strings.TrimSpace(name)
	for _, suf := range []string{"특별시", "광역시", "특별자치시", "특별자치도", "시"} {
		if k := strings.TrimSuffix(n, suf); k != n {
			if c, ok := wxCities[k]; ok {
				return k, c[0], c[1], nil
			}
		}
	}
	if c, ok := wxCities[n]; ok {
		return n, c[0], c[1], nil
	}
	// "서울 강남구" → 마지막 말로 찾음
	q := n
	if f := strings.Fields(n); len(f) > 1 {
		q = f[len(f)-1]
	}
	var r struct {
		Results []struct {
			Name      string  `json:"name"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
			Country   string  `json:"country_code"`
			Admin1    string  `json:"admin1"`
		} `json:"results"`
	}
	resp, err := wxHTTP.Get(wxGeoBase + "/v1/search?count=10&language=ko&format=json&name=" + url.QueryEscape(q))
	if err != nil {
		return "", 0, 0, fmt.Errorf("날씨 서비스에 연결하지 못했어요")
	}
	defer resp.Body.Close()
	json.NewDecoder(resp.Body).Decode(&r)
	for _, pass := range []int{0, 1} {
		for _, x := range r.Results {
			if pass == 0 && x.Country != "KR" {
				continue
			}
			if f := strings.Fields(n); pass == 0 && len(f) > 1 && !strings.Contains(x.Admin1, strings.TrimSuffix(f[0], "시")) {
				continue
			}
			return x.Name, x.Latitude, x.Longitude, nil
		}
	}
	return "", 0, 0, fmt.Errorf("'%s' 이(가) 어딘지 찾지 못했어요", n)
}

// 날씨 코드(WMO) → 지금 / 예보 말
func wxWords(code int) (now, later string) {
	switch {
	case code == 0:
		return "맑아요", "맑겠어요"
	case code <= 2:
		return "구름이 조금 있어요", "구름이 조금 끼겠어요"
	case code == 3:
		return "흐려요", "흐리겠어요"
	case code == 45 || code == 48:
		return "안개가 꼈어요", "안개가 끼겠어요"
	case code >= 51 && code <= 57:
		return "이슬비가 와요", "이슬비가 오겠어요"
	case code >= 61 && code <= 67:
		return "비가 와요", "비가 오겠어요"
	case code >= 71 && code <= 77:
		return "눈이 와요", "눈이 오겠어요"
	case code >= 80 && code <= 82:
		return "소나기가 와요", "소나기가 오겠어요"
	case code == 85 || code == 86:
		return "눈발이 날려요", "눈발이 날리겠어요"
	case code >= 95:
		return "천둥 번개가 쳐요", "천둥 번개가 치겠어요"
	}
	return "", ""
}

func wxDeg(v float64) string {
	n := int(math.Round(v))
	if n < 0 {
		return fmt.Sprintf("영하 %d도", -n)
	}
	return fmt.Sprintf("%d도", n)
}

func voiceWeather(place string, day int) (string, string, error) {
	dayWord := []string{"오늘", "내일", "모레"}[day]
	q := strings.TrimSpace(place + " " + map[int]string{0: "", 1: "내일", 2: "모레"}[day] + " 날씨")
	wxOpen("https://search.naver.com/search.naver?query=" + url.QueryEscape(q))
	if place == "" {
		place = strings.TrimSpace(voiceUser().Region)
	}
	if place == "" {
		return "날씨를 띄웠어요 (기본 지역을 정하면 읽어 드려요)", "날씨를 띄웠어요. 기본 지역을 정해 두면 읽어 드릴게요.", nil
	}
	name, lat, lon, err := wxPlace(place)
	if err != nil {
		return "", "", err
	}
	u := wxFcBase + fmt.Sprintf("/v1/forecast?latitude=%.4f&longitude=%.4f&current=temperature_2m,weather_code"+
		"&daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max&timezone=Asia%%2FSeoul&forecast_days=3", lat, lon)
	resp, err := wxHTTP.Get(u)
	if err != nil {
		return "", "", errors.New("날씨 서비스에 연결하지 못했어요")
	}
	defer resp.Body.Close()
	var r struct {
		Current struct {
			T    float64 `json:"temperature_2m"`
			Code int     `json:"weather_code"`
		} `json:"current"`
		Daily struct {
			Code []int      `json:"weather_code"`
			Max  []float64  `json:"temperature_2m_max"`
			Min  []float64  `json:"temperature_2m_min"`
			Rain []*float64 `json:"precipitation_probability_max"`
		} `json:"daily"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || len(r.Daily.Max) <= day || len(r.Daily.Min) <= day {
		return "", "", errors.New("날씨를 받아 오지 못했어요")
	}
	rain := ""
	if len(r.Daily.Rain) > day && r.Daily.Rain[day] != nil {
		rain = fmt.Sprintf(", 비 올 확률은 %d퍼센트예요", int(math.Round(*r.Daily.Rain[day])))
	}
	var say string
	if day == 0 {
		now, _ := wxWords(r.Current.Code)
		say = fmt.Sprintf("%s 지금 %s", josa(name, "은", "는"), wxDeg(r.Current.T))
		if now != "" {
			say += ", " + now
		}
		say += fmt.Sprintf(". 오늘 최고 %s, 최저 %s", wxDeg(r.Daily.Max[0]), wxDeg(r.Daily.Min[0]))
	} else {
		_, later := wxWords(r.Daily.Code[day])
		say = fmt.Sprintf("%s %s", dayWord, josa(name, "은", "는"))
		if later != "" {
			say += " " + later + "."
		}
		say += fmt.Sprintf(" 최고 %s, 최저 %s", wxDeg(r.Daily.Max[day]), wxDeg(r.Daily.Min[day]))
	}
	if rain != "" {
		say += rain
	} else {
		say += "예요"
	}
	say += "."
	return say, say, nil
}

// 받침이 있으면 a, 없으면 b ("서울은", "대구는")
func josa(w, a, b string) string {
	r := []rune(w)
	if len(r) == 0 {
		return w + a
	}
	c := r[len(r)-1]
	if c >= 0xAC00 && c <= 0xD7A3 && (c-0xAC00)%28 == 0 {
		return w + b
	}
	return w + a
}
