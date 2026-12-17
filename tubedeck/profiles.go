package main

// ---------------- 여러 계정 (최대 4개) ----------------
// 계정마다 폴더를 따로 둠: accounts/<id>/ 안에 로그인 정보(cookies.dat, account.json), 설정·기록(library.json),
// 구글 로그인 창 프로필(google-login). 로그인 안 한 '기본 모드'는 프로그램 폴더 바로 아래의 library.json.
// 전환은 로그아웃 없이 바로: 지금 계정의 기록을 저장하고 다른 계정의 로그인 정보·설정·기록을 불러옴.

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxProfiles = 4

type Profile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Handle string `json:"handle,omitempty"`
	Avatar string `json:"avatar,omitempty"`
	Email  string `json:"email,omitempty"`
	Added  int64  `json:"added"`
	Used   int64  `json:"used,omitempty"`
}

type profSaved struct {
	Active string     `json:"active"` // "" = 기본 모드 (로그인 안 함)
	List   []*Profile `json:"list"`
}

var (
	profMu sync.Mutex
	profs  profSaved
	// 로그인 창이 지금 어느 계정 폴더로 로그인하는지 (새 계정이면 아직 목록에 없는 id)
	loginTarget string
)

func profilesPath() string { return filepath.Join(appDir, "profiles.json") }

func profDir(id string) string {
	if id == "" {
		return appDir
	}
	return filepath.Join(appDir, "accounts", id)
}

func activeProfile() string {
	profMu.Lock()
	defer profMu.Unlock()
	return profs.Active
}

func curDir() string { return profDir(activeProfile()) }

func saveProfilesLocked() {
	b, _ := json.MarshalIndent(profs, "", " ")
	tmp := profilesPath() + ".tmp"
	if os.WriteFile(tmp, b, 0600) == nil {
		os.Remove(profilesPath())
		os.Rename(tmp, profilesPath())
	}
}

// 처음 한 번: 예전처럼 한 계정으로 로그인돼 있었다면 그 계정을 1번 계정으로 옮김 (기록·설정 포함)
func loadProfiles() {
	b, err := os.ReadFile(profilesPath())
	if err == nil {
		profMu.Lock()
		json.Unmarshal(b, &profs)
		valid := profs.List[:0]
		for _, p := range profs.List {
			if p != nil && p.ID != "" {
				if _, e := os.Stat(profDir(p.ID)); e == nil {
					valid = append(valid, p)
				}
			}
		}
		profs.List = valid
		if profs.Active != "" && profileByIDLocked(profs.Active) == nil {
			profs.Active = ""
		}
		profMu.Unlock()
		return
	}
	profMu.Lock()
	defer profMu.Unlock()
	if _, e := os.Stat(filepath.Join(appDir, "cookies.dat")); e == nil {
		id := randHex(5)
		dir := profDir(id)
		os.MkdirAll(dir, 0700)
		for _, f := range []string{"cookies.dat", "account.json", "library.json", "google-login"} {
			if err := os.Rename(filepath.Join(appDir, f), filepath.Join(dir, f)); err != nil && !os.IsNotExist(err) {
				logf("profiles: move %s: %v", f, err)
			}
		}
		p := &Profile{ID: id, Name: "YouTube 계정", Added: time.Now().UnixMilli(), Used: time.Now().UnixMilli()}
		if ab, e := os.ReadFile(filepath.Join(dir, "account.json")); e == nil {
			var a Account
			if json.Unmarshal(ab, &a) == nil && a.Name != "" {
				p.Name, p.Handle, p.Avatar, p.Email = a.Name, a.Handle, a.Avatar, a.Email
			}
		}
		profs.List = []*Profile{p}
		profs.Active = id
		logf("profiles: 기존 로그인 계정을 계정 %s로 옮김", id)
	}
	saveProfilesLocked()
}

func profileByIDLocked(id string) *Profile {
	for _, p := range profs.List {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func profilesState() map[string]any {
	profMu.Lock()
	defer profMu.Unlock()
	list := []map[string]any{}
	for _, p := range profs.List {
		_, err := os.Stat(filepath.Join(profDir(p.ID), "cookies.dat"))
		list = append(list, map[string]any{"id": p.ID, "name": p.Name, "handle": p.Handle, "avatar": p.Avatar, "active": p.ID == profs.Active, "out": err != nil})
	}
	return map[string]any{"active": profs.Active, "list": list, "max": maxProfiles}
}

// 지금 계정 정보(이름·사진)를 계정 목록에도 반영
func syncActiveProfileInfo(a *Account) {
	if a == nil {
		return
	}
	profMu.Lock()
	defer profMu.Unlock()
	if p := profileByIDLocked(profs.Active); p != nil {
		p.Name, p.Handle, p.Avatar, p.Email = a.Name, a.Handle, a.Avatar, a.Email
		saveProfilesLocked()
	}
}

// 계정이 바뀌면 그 계정으로 받아 둔 것들은 버림
func clearAccountCaches() {
	resMu.Lock()
	resCache = map[string]*resolved{}
	resErr = map[string]error{}
	resMu.Unlock()
	fastMu.Lock()
	fastCache = map[string]*fastInfo{}
	fastMu.Unlock()
	chanFeedMu.Lock()
	chanFeedCache = map[string]chanCache{}
	chanFeedMu.Unlock()
}

// 지금 계정의 로그인 정보·기록을 저장해 두고, id 계정(""=기본 모드)으로 바꿈
func switchProfile(id string) error {
	profMu.Lock()
	if id != "" && profileByIDLocked(id) == nil {
		profMu.Unlock()
		return errors.New("없는 계정이에요")
	}
	same := profs.Active == id
	profMu.Unlock()
	if same {
		return nil
	}
	// 1) 지금 계정 저장
	if libTimer != nil {
		libTimer.Stop()
	}
	saveLibraryNow()
	authMu.Lock()
	if saveTimer != nil {
		saveTimer.Stop()
	}
	if activeProfile() != "" && len(jar) > 0 {
		saveCookiesLocked()
	}
	authMu.Unlock()
	// 2) 바꾸기
	os.MkdirAll(profDir(id), 0700) // 계정 폴더가 있어야 로그인·기록이 저장되고, 다음 실행 때 계정이 남음
	profMu.Lock()
	profs.Active = id
	if p := profileByIDLocked(id); p != nil {
		p.Used = time.Now().UnixMilli()
	}
	saveProfilesLocked()
	profMu.Unlock()
	loadCookies()
	loadLibrary()
	clearAccountCaches()
	logf("profiles: 계정 전환 → %q", id)
	return nil
}

func jarLoggedIn(j map[string]*cookie) bool {
	now := float64(time.Now().Unix())
	val := func(name string) string {
		for _, c := range j {
			if c.Name == name && strings.Contains(c.Domain, "youtube.com") && (c.Expires <= 0 || c.Expires > now) {
				return c.Value
			}
		}
		return ""
	}
	return (val("SAPISID") != "" || val("__Secure-3PAPISID") != "") && val("LOGIN_INFO") != "" || (val("SAPISID") != "" && val("SID") != "")
}

// 로그인 창에서 읽은 쿠키를 loginTarget 계정으로 저장하고 그 계정으로 전환
func saveLoginCookies(cookies []cookie) {
	target := loginTarget
	newJar := map[string]*cookie{}
	for _, c := range cookies {
		if strings.HasSuffix(c.Domain, "youtube.com") {
			cc := c
			newJar[c.Name+"|"+c.Domain] = &cc
		}
	}
	profMu.Lock()
	known := profileByIDLocked(target) != nil
	profMu.Unlock()
	if target != "" && jarLoggedIn(newJar) {
		os.MkdirAll(profDir(target), 0700)
	}
	if target == "" || !jarLoggedIn(newJar) {
		if target != "" && !known {
			os.RemoveAll(profDir(target)) // 새 계정을 추가하다 그만둔 경우
		}
		setLogin("error", "로그인이 확인되지 않았습니다. 로그인 창에서 유튜브 화면까지 들어간 뒤 닫아 주세요")
		return
	}
	// 새 계정이면 목록에 넣고 그 계정으로 전환
	if !known {
		profMu.Lock()
		profs.List = append(profs.List, &Profile{ID: target, Name: "YouTube 계정", Added: time.Now().UnixMilli()})
		profMu.Unlock()
	}
	if err := switchProfile(target); err != nil {
		setLogin("error", err.Error())
		return
	}
	authMu.Lock()
	jar = newJar
	authBroken = false
	saveCookiesLocked()
	authMu.Unlock()
	fetchAccountInfo()
	authMu.Lock()
	a := account
	authMu.Unlock()
	// 이미 등록된 같은 계정을 다시 로그인한 것이면 그 계정에 합침 (기록·설정 유지)
	if a != nil && !known {
		profMu.Lock()
		var dup *Profile
		for _, p := range profs.List {
			if p.ID != target && ((a.Email != "" && p.Email == a.Email) || (a.Email == "" && a.Handle != "" && p.Handle == a.Handle)) {
				dup = p
			}
		}
		profMu.Unlock()
		if dup != nil {
			src, dst := profDir(target), profDir(dup.ID)
			os.RemoveAll(filepath.Join(dst, "google-login"))
			os.Rename(filepath.Join(src, "google-login"), filepath.Join(dst, "google-login"))
			os.Rename(filepath.Join(src, "cookies.dat"), filepath.Join(dst, "cookies.dat"))
			os.Rename(filepath.Join(src, "account.json"), filepath.Join(dst, "account.json"))
			// 지금(새로 만든) 계정 폴더는 지울 것이라 저장하지 않고 바로 dup 계정을 불러옴
			if libTimer != nil {
				libTimer.Stop()
			}
			profMu.Lock()
			keep := profs.List[:0]
			for _, p := range profs.List {
				if p.ID != target {
					keep = append(keep, p)
				}
			}
			profs.List = keep
			profs.Active = dup.ID
			dup.Used = time.Now().UnixMilli()
			saveProfilesLocked()
			profMu.Unlock()
			os.RemoveAll(src)
			loadCookies()
			loadLibrary()
			clearAccountCaches()
			target = dup.ID
		}
	}
	authMu.Lock()
	a = account
	authMu.Unlock()
	syncActiveProfileInfo(a)
	name := ""
	if a != nil {
		name = a.Name
	}
	setLogin("done", strings.TrimSpace(name+" 계정으로 로그인했습니다"))
	logf("login ok → 계정 %s", target)
}

// 로그아웃: 그 계정의 로그인 정보(쿠키·구글 로그인 창의 쿠키)만 지우고, 지금 계정이었으면 기본 모드로.
// 계정은 목록에 '로그아웃됨'으로 남고, 설정·기록도 남아 있어서 다시 로그인하면 그대로 이어짐.
func logoutProfile(id string) {
	if activeProfile() == id {
		switchProfile("")
	}
	dir := profDir(id)
	os.Remove(filepath.Join(dir, "cookies.dat"))
	go func() {
		prof := filepath.Join(dir, "google-login")
		closeLoginWindow(0, prof)
		for i := 0; i < 20 && profileOpen(prof); i++ {
			time.Sleep(500 * time.Millisecond)
		}
		clearProfileCookies(prof)
	}()
	logf("profiles: 로그아웃 %s", id)
}

// 계정 지우기: 그 계정의 로그인 정보·설정·기록을 이 PC에서 지움 (구글 계정 자체와는 무관)
func removeProfile(id string) {
	if activeProfile() == id {
		switchProfile("")
	}
	profMu.Lock()
	keep := profs.List[:0]
	for _, p := range profs.List {
		if p.ID != id {
			keep = append(keep, p)
		}
	}
	profs.List = keep
	saveProfilesLocked()
	profMu.Unlock()
	go func() {
		prof := filepath.Join(profDir(id), "google-login")
		for i := 0; i < 20 && profileOpen(prof); i++ {
			time.Sleep(500 * time.Millisecond)
		}
		os.RemoveAll(profDir(id))
	}()
}

func registerProfileHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/api/profiles", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, profilesState()) })
	mux.HandleFunc("/api/profile/switch", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID string }
		json.NewDecoder(r.Body).Decode(&b)
		if err := switchProfile(b.ID); err != nil {
			rmJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, profilesState())
	})
	mux.HandleFunc("/api/profile/remove", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID string }
		json.NewDecoder(r.Body).Decode(&b)
		if b.ID == "" {
			http.Error(w, "id", 400)
			return
		}
		removeProfile(b.ID)
		writeJSON(w, profilesState())
	})
}
