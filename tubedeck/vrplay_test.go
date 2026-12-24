package main

import "testing"

func TestVRInfo(t *testing.T) {
	j := map[string]any{
		"videoDetails": map[string]any{"title": "t", "author": "a", "channelId": "c", "lengthSeconds": "123", "isLive": false},
		"streamingData": map[string]any{
			"formats": []any{map[string]any{"itag": 18.0, "url": "https://x/18?expire=9999999999", "mimeType": `video/mp4; codecs="avc1.42001E, mp4a.40.2"`, "width": 640.0, "height": 360.0, "bitrate": 500000.0}},
			"adaptiveFormats": []any{
				map[string]any{"itag": 136.0, "url": "https://x/136", "mimeType": `video/mp4; codecs="avc1.4d401f"`, "width": 1280.0, "height": 720.0, "fps": 30.0, "bitrate": 1500000.0, "contentLength": "1000", "qualityLabel": "720p"},
				map[string]any{"itag": 140.0, "url": "https://x/140", "mimeType": `audio/mp4; codecs="mp4a.40.2"`, "bitrate": 130000.0, "averageBitrate": 128000.0, "audioTrack": map[string]any{"id": "ko.4", "audioIsDefault": true}},
				map[string]any{"itag": 251.0, "signatureCipher": "s=..", "mimeType": `audio/webm; codecs="opus"`},
			},
		},
	}
	info := vrInfo("abc", j)
	if len(info.Formats) != 3 || info.Duration != 123 || info.Height != 720 {
		t.Fatalf("%+v", info)
	}
	f18, v, a := info.Formats[0], info.Formats[1], info.Formats[2]
	if f18.VCodec != "avc1.42001E" || f18.ACodec != "mp4a.40.2" || v.ACodec != "none" || v.FormatID != "136" || a.VCodec != "none" || a.ABR != 128 || a.Language != "ko" || a.LangPref != 10 {
		t.Fatalf("%+v %+v %+v", f18, v, a)
	}
	if v.Headers["User-Agent"] != vrUA {
		t.Fatal("UA")
	}
	r := newResolved(info)
	if r.byID["140"] == nil || r.expires.IsZero() {
		t.Fatal("resolved")
	}
}
