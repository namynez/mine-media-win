package main

// 폰 TubeDeck 의 구간 분석 — 3단계에서 채움 (지금은 저장된 것만)

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

var segPhoneMu sync.Mutex

func segPhonePath() string { return filepath.Join(appDir, "segments.json") }

func segPhoneAll() map[string][]segMark {
	all := map[string][]segMark{}
	if b, err := os.ReadFile(segPhonePath()); err == nil {
		json.Unmarshal(b, &all)
	}
	return all
}

func segPhoneKnown(id string) []segMark {
	segPhoneMu.Lock()
	defer segPhoneMu.Unlock()
	return segPhoneAll()[id]
}

func segPhonePut(id string, m []segMark) {
	segPhoneMu.Lock()
	defer segPhoneMu.Unlock()
	all := segPhoneAll()
	all[id] = m
	if b, err := json.Marshal(all); err == nil {
		os.WriteFile(segPhonePath(), b, 0644)
	}
}

// 3단계 전까지: 폰은 분석을 못 함
func segStartPhone(id string, dur float64) *segJob { return nil }
