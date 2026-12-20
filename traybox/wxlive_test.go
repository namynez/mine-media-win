package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Open-Meteo 와 같은 모양의 대답으로 문장 만들기 확인
func TestWeatherSay(t *testing.T) {
	voiceCfgDirForTest(t)
	var opened string
	wxOpen = func(u string) { opened = u }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/search") {
			w.Write([]byte(`{"results":[{"name":"Gangnam","latitude":1,"longitude":1,"country_code":"US","admin1":"x"},{"name":"강남구","latitude":37.5,"longitude":127.0,"country_code":"KR","admin1":"서울특별시"}]}`))
			return
		}
		w.Write([]byte(`{"current":{"temperature_2m":-2.6,"weather_code":0},"daily":{"weather_code":[0,3,71],"temperature_2m_max":[2.2,5.1,-0.4],"temperature_2m_min":[-6.4,-1.5,-8],"precipitation_probability_max":[10,30,null]}}`))
	}))
	defer srv.Close()
	wxGeoBase, wxFcBase = srv.URL, srv.URL
	for _, c := range []struct {
		p    string
		d    int
		want string
	}{
		{"서울", 0, "서울은 지금 영하 3도, 맑아요. 오늘 최고 2도, 최저 영하 6도, 비 올 확률은 10퍼센트예요."},
		{"대구", 1, "내일 대구는 흐리겠어요. 최고 5도, 최저 영하 2도, 비 올 확률은 30퍼센트예요."},
		{"서울 강남구", 2, "모레 강남구는 눈이 오겠어요. 최고 0도, 최저 영하 8도예요."},
	} {
		m, s, err := voiceWeather(c.p, c.d)
		if err != nil || s != c.want || m != s {
			t.Errorf("%s %d → %q %v\n  기대 %q", c.p, c.d, s, err, c.want)
		}
	}
	if !strings.Contains(opened, "search.naver.com") {
		t.Error(opened)
	}
	m, s, _ := voiceWeather("", 0) // 지역 없음
	if !strings.Contains(m, "기본 지역") || s == "" {
		t.Error(m, s)
	}
}
