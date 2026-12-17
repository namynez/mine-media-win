package main

import (
	"encoding/json"
	"strings"
)

// 폰 리모컨 화면의 '연결 지킴이' (세 프로그램 공통, rmInject가 머리에 넣음)
//
//   - 폰이 1분 넘게 화면을 꺼두거나 다른 앱에 있다 돌아오면, PC에 닿는지 먼저 확인하고 페이지를 새로 불러옴
//     (iOS는 쉬는 페이지를 얼리고 연결을 소리 없이 끊음. 새로 여는 게 가장 확실함)
//   - 보는 동안 15초마다 PC에 닿는지 확인. 두 번 연속 안 닿거나 폰이 오프라인이면
//     '연결 끊김' 안내를 화면 가득 보여 주고 3초마다 다시 확인 → 닿는 순간 저절로 새로 불러옴
//   - 안내에는 확인할 점과 다른 주소(이름 주소·IP 주소) 버튼을 보여 줌
//
// 앱을 완전히 닫았다 열 때 Wi-Fi가 끊겨 있으면 페이지 자체를 못 받아 와서 이 안내도 뜰 수 없음
// (http 주소라 iOS가 오프라인 페이지 저장을 허락하지 않음)
func rmGuardScript(tok string) string {
	alt := []string{}
	q := ""
	if rkScript(tok) != "" {
		q = "?rk=" + tok
	}
	if u := rmNameURL(); u != "" {
		alt = append(alt, u+q)
	}
	for _, ip := range lanIPs() {
		alt = append(alt, rmURL(ip)+q)
	}
	b, _ := json.Marshal(map[string]any{"alt": alt})
	// </script> 가 끼어들지 못하게
	return "window.__RG=" + strings.ReplaceAll(string(b), "</", "<\\/") + ";" + rmGuardJS
}

const rmGuardJS = `(function(){
var C=window.__RG||{alt:[]},P=0,H=0,T=Date.now(),B=0,R=0,fails=0,bad=false,stale=false,tries=0,ov=null,st=null,box=null;
function vis(){return document.visibilityState==='visible'}
function probe(url,same){
  var c=window.AbortController?new AbortController():null,k=setTimeout(function(){c&&c.abort()},4000);
  return fetch(url,{cache:'no-store',mode:same?'same-origin':'no-cors',signal:c?c.signal:undefined})
    .then(function(r){clearTimeout(k);return same?r.status<500:true},function(){clearTimeout(k);return false});
}
function again(){clearTimeout(R);R=0;if(vis())R=setTimeout(check,3000)}
function check(){
  if(B)return;B=1;
  probe('/manifest.webmanifest?alive='+Date.now(),1).then(function(ok){
    B=0;
    if(ok){fails=0;if(stale||bad){location.reload()}return}
    fails++;tries++;
    if(stale||fails>=2||navigator.onLine===false)show();
    again();
  });
}
function el(t,css,txt){var e=document.createElement(t);if(css)e.style.cssText=css;if(txt!=null)e.textContent=txt;return e}
function show(){
  bad=true;
  if(!ov){
    ov=el('div','position:fixed;inset:0;z-index:2147483647;background:rgba(10,12,16,.97);color:#e8eaf0;display:flex;align-items:center;justify-content:center;padding:calc(env(safe-area-inset-top) + 20px) 22px calc(env(safe-area-inset-bottom) + 20px);font:15px/1.5 -apple-system,BlinkMacSystemFont,"Apple SD Gothic Neo","Malgun Gothic",sans-serif;-webkit-user-select:none;user-select:none');
    var w=el('div','max-width:380px;width:100%;text-align:center');
    w.appendChild(el('div','font-size:44px;line-height:1;margin-bottom:12px','📡'));
    w.appendChild(el('div','font-size:19px;font-weight:700;margin-bottom:6px','PC와 연결이 끊겼어요'));
    st=el('div','color:#9aa3b5;font-size:14px;margin-bottom:16px;min-height:21px','');w.appendChild(st);
    var ul=el('div','text-align:left;background:#181b22;border-radius:12px;padding:12px 14px;font-size:14px;color:#c9cfdb;margin-bottom:14px');
    ['폰의 Wi-Fi가 켜져 있고, PC와 같은 네트워크(같은 공유기의 Wi-Fi·랜, 또는 핫스팟)에 있는지','PC가 켜져 있고 절전 상태가 아닌지, 프로그램이 실행 중인지(작업 표시줄 오른쪽 트레이 아이콘)'].forEach(function(t){
      var r=el('div','display:flex;gap:8px;margin:3px 0');r.appendChild(el('span','color:#5b8cff','•'));r.appendChild(el('span','',t));ul.appendChild(r);
    });
    w.appendChild(ul);
    var btn=el('button','width:100%;padding:12px;border:0;border-radius:12px;background:#3d6df2;color:#fff;font:inherit;font-weight:700;margin-bottom:10px','지금 다시 시도');
    btn.onclick=function(){st.textContent='확인하는 중…';fails=0;clearTimeout(R);R=0;check();altCheck()};
    w.appendChild(btn);
    box=el('div','');w.appendChild(box);
    w.appendChild(el('div','color:#6f788a;font-size:12px;margin-top:10px','연결되면 저절로 다시 열려요'));
    ov.appendChild(w);
    (document.body||document.documentElement).appendChild(ov);
    altCheck();
  }
  st.textContent=navigator.onLine===false?'폰이 Wi-Fi(네트워크)에 연결되어 있지 않아요':'PC에 닿지 않아요 — 다시 연결하는 중… ('+tries+')';
}
function altCheck(){
  if(!box)return;
  var list=(C.alt||[]).filter(function(u){try{return new URL(u).host!==location.host}catch(e){return false}});
  if(!list.length)return;
  list.forEach(function(u){
    probe(u.split('?')[0]+'icon.png?alive='+Date.now(),0).then(function(ok){
      if(!ok||!box||box.querySelector('[data-u="'+u+'"]'))return;
      if(!box.firstChild)box.appendChild(el('div','color:#9aa3b5;font-size:13px;margin:4px 0 6px','이 주소로는 닿아요'));
      var a=el('a','display:block;padding:10px;border-radius:10px;background:#232838;color:#cfe0ff;text-decoration:none;font-size:14px;margin:6px 0;word-break:break-all',u.split('?')[0]+' 로 열기');
      a.href=u;a.setAttribute('data-u',u);box.appendChild(a);
    });
  });
}
document.addEventListener('visibilitychange',function(){
  if(!vis()){if(!bad)H=Date.now();clearTimeout(R);R=0;return}
  if(H&&Date.now()-H>60000)stale=true;
  fails=0;check();
});
window.addEventListener('pageshow',function(e){if(e.persisted&&H&&Date.now()-H>60000){stale=true;check()}});
window.addEventListener('offline',function(){show();again()});
window.addEventListener('online',function(){fails=0;check()});
setInterval(function(){
  var n=Date.now();
  if(vis()){
    if(n-T>60000){stale=true;check()}
    else if(!bad&&!R&&++P%8===0)check();
  }
  T=n;
},2000);
})();`
