package main

import (
	"net"
	"net/http"
	"os"
	"time"
)

// 개발용: TD_TEST_MEDIA=폴더 를 주면 유튜브 대신 그 폴더의 시험용 영상으로 재생 엔진을 확인한다
func testResolve(id string) (*resolved, bool) {
	dir := os.Getenv("TD_TEST_MEDIA")
	if dir == "" {
		return nil, false
	}
	testSrvOnce.Do(func() {
		ln, _ := net.Listen("tcp", "127.0.0.1:0")
		testBase = "http://" + ln.Addr().String() + "/"
		go http.Serve(ln, http.FileServer(http.Dir(dir)))
	})
	size := func(n string) float64 {
		st, err := os.Stat(dir + "/" + n)
		if err != nil {
			return 0
		}
		return float64(st.Size())
	}
	info := &ytInfo{ID: id, Title: "시험 영상 " + id, Duration: 60, Channel: "시험 채널", ChannelID: "UCtest",
		Chapters: []map[string]any{{"start_time": 0.0, "end_time": 20.0, "title": "시작"}, {"start_time": 20.0, "end_time": 40.0, "title": "중간 부분"}, {"start_time": 40.0, "end_time": 60.0, "title": "끝"}},
		Formats: []ytFormat{
			{FormatID: "136", URL: testBase + "v720.mp4", Ext: "mp4", VCodec: "avc1.64001f", ACodec: "none", Width: 1280, Height: 720, FPS: 30, TBR: 2800, Filesize: size("v720.mp4"), Protocol: "https"},
			{FormatID: "134", URL: testBase + "v360.mp4", Ext: "mp4", VCodec: "avc1.4d401e", ACodec: "none", Width: 640, Height: 360, FPS: 30, TBR: 800, Filesize: size("v360.mp4"), Protocol: "https"},
			{FormatID: "140", URL: testBase + "a.m4a", Ext: "m4a", VCodec: "none", ACodec: "mp4a.40.2", ABR: 128, Filesize: size("a.m4a"), Protocol: "https"},
			{FormatID: "18", URL: testBase + "muxed.mp4", Ext: "mp4", VCodec: "avc1.42001e", ACodec: "mp4a.40.2", Width: 640, Height: 360, Protocol: "https"},
		},
	}
	r := &resolved{info: info, at: time.Now(), expires: time.Now().Add(time.Hour), byID: map[string]*ytFormat{}}
	for i := range info.Formats {
		r.byID[info.Formats[i].FormatID] = &info.Formats[i]
	}
	return r, true
}
