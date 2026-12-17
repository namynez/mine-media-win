package main

import (
	"regexp"
	"strings"
	"unicode"
)

// ---------------- 가사 언어 정리: 한글·영어만 표시 ----------------
// 한자·일본어·중국어 번역 줄 등은 빼고, 한글 줄에 한자가 몇 글자 섞인 경우엔 그 글자만 지움

func isKoEnLetter(r rune) bool {
	return unicode.Is(unicode.Hangul, r) || unicode.Is(unicode.Latin, r)
}

var reEmptyBrackets = regexp.MustCompile(`[\(\[（【「『]\s*[\)\]）】」』]`)

// 한 줄을 정리. 남길 줄이면 (정리된 줄, true)
func cleanLyricLine(s string) (string, bool) {
	var ko, other int
	for _, r := range s {
		if isKoEnLetter(r) {
			ko++
		} else if unicode.IsLetter(r) {
			other++
		}
	}
	if other == 0 {
		return s, true
	}
	// 대부분 한글·영어인 줄: 다른 글자만 지움
	if ko >= 2 && ko*10 >= (ko+other)*6 {
		var b strings.Builder
		for _, r := range s {
			if unicode.IsLetter(r) && !isKoEnLetter(r) {
				continue
			}
			b.WriteRune(r)
		}
		out := reEmptyBrackets.ReplaceAllString(b.String(), "")
		out = strings.TrimSpace(reSpace.ReplaceAllString(out, " "))
		return out, out != ""
	}
	return "", false
}

// 가사 전체에서 한글·영어 글자의 비율 (0~1)
func koEnRatio(text string) float64 {
	var ko, all int
	for _, r := range text {
		if unicode.IsLetter(r) {
			all++
			if isKoEnLetter(r) {
				ko++
			}
		}
	}
	if all == 0 {
		return 1
	}
	return float64(ko) / float64(all)
}

func filterSynced(lines []LyricLine) []LyricLine {
	var out []LyricLine
	for _, l := range lines {
		if strings.TrimSpace(l.Text) == "" {
			out = append(out, l) // 간주(빈 줄)는 그대로
			continue
		}
		if t, ok := cleanLyricLine(l.Text); ok {
			out = append(out, LyricLine{T: l.T, Text: t})
		}
	}
	// 앞뒤·연속 빈 줄 정리
	var res []LyricLine
	for i, l := range out {
		if l.Text == "" && (len(res) == 0 || res[len(res)-1].Text == "" || i == len(out)-1) {
			continue
		}
		res = append(res, l)
	}
	return res
}

func filterPlain(text string) string {
	var out []string
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		if t, ok := cleanLyricLine(ln); ok {
			out = append(out, t)
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func hasText(lines []LyricLine) bool {
	for _, l := range lines {
		if l.Text != "" {
			return true
		}
	}
	return false
}
