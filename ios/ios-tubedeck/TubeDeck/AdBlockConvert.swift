// 자동 생성: ios-tubedeck/adblock/tdab-convert.js 를 고친 뒤 이 파일로 옮김 (앱 안 변환기)
enum AdBlockConvert {
    static let js = #"""
// TubeDeck 아이폰 광고 차단: 공개 차단 목록 → 유튜브 화면용 스크립트 + 아이폰 차단 규칙
// 앱이 하루에 한 번 AdGuard 차단 목록(AdguardTeam/AdguardFilters)과 AdGuard 스크립트 모음(@adguard/scriptlets
// scriptlets.corelibs.json)을 받아 이 함수로 바꿈 → 앱을 고치지 않아도 차단 규칙이 계속 새것으로 (12-25 사용자)
// · 유튜브 화면(www.youtube.com·m.youtube.com·youtube-nocookie.com)에 해당하는 규칙만
// · 봇 확인(기기 인증 attestation 등)을 건드리는 규칙은 빼고 (봇 확인을 피하는 일은 하지 않음)
// · 그대로 실행하는 JS 규칙(#%# 뒤 코드)은 쓰지 않고, 스크립트 모음(이름 있는 것)만
// JavaScriptCore 에서도 돌도록 DOM 을 쓰지 않음. 결과: { script, rules(JSON 글자), stats }
var tdabConvert = (function () {
  var TARGETS = ['www.youtube.com', 'm.youtube.com', 'youtube.com', 'www.youtube-nocookie.com', 'youtube-nocookie.com'];
  var BLOCKED_TOPIC = /attestation|botguard|potoken|po_token|serializedThirdPartyEmbedConfig|clientScreen|userAgent|visitorData|integrity/i;
  var UBO_ALIAS = { 'trusted-rpfr': 'trusted-replace-fetch-response', 'trusted-rpxr': 'trusted-replace-xhr-response', 'rpnt': 'trusted-replace-node-text', 'trusted-rpnt': 'trusted-replace-node-text', 'rmnt': 'remove-node-text' };

  function domMatch(d, h) { // d: youtube.com · youtube.* · m.youtube.com
    if (d.slice(-2) === '.*') { var b = d.slice(0, -1); return h.indexOf(b) === 0 || h.indexOf('.' + b) >= 0; }
    return h === d || h.slice(-d.length - 1) === '.' + d;
  }
  function forUs(domains) { // 대상 화면 하나라도 해당하면
    var inc = false;
    for (var i = 0; i < TARGETS.length; i++) {
      var h = TARGETS[i], hit = false, neg = false;
      for (var j = 0; j < domains.length; j++) {
        var d = domains[j];
        if (d.charAt(0) === '~') { if (domMatch(d.slice(1), h)) neg = true; }
        else if (domMatch(d, h)) hit = true;
      }
      if (hit && !neg) inc = true;
    }
    return inc;
  }
  function splitDomains(s) { return s.split(',').map(function (x) { return x.trim(); }).filter(Boolean); }

  // AdGuard: 'a', 'b' (따옴표 안 \' 허용) · uBO: a, b (\, 허용, 따옴표로 감싸도 됨)
  function parseArgs(s) {
    var out = [], i = 0, n = s.length;
    while (i < n) {
      while (i < n && (s[i] === ' ' || s[i] === '\t')) i++;
      if (i >= n) break;
      var q = s[i], v = '';
      if (q === "'" || q === '"' || q === '`') {
        i++;
        while (i < n && s[i] !== q) { if (s[i] === '\\' && i + 1 < n && s[i + 1] === q) { v += q; i += 2; continue; } v += s[i++]; }
        i++;
        while (i < n && s[i] !== ',') i++;
        i++;
      } else {
        while (i < n && s[i] !== ',') { if (s[i] === '\\' && s[i + 1] === ',') { v += ','; i += 2; continue; } v += s[i++]; }
        v = v.trim(); i++;
      }
      out.push(v);
    }
    return out;
  }
  // 둘러싼 괄호 안 (끝의 ) 하나만 뗌)
  function inner(s, open) { var a = s.indexOf(open); if (a < 0) return null; var b = s.lastIndexOf(')'); if (b <= a) return null; return s.slice(a + open.length, b); }

  // ---- 주소 차단 (아이폰 차단 규칙) ----
  var NET_TYPES = { script: 'script', xmlhttprequest: 'raw', xhr: 'raw', image: 'image', media: 'media', ping: 'raw', fetch: 'raw', other: 'raw' };
  function esc(s) { return s.replace(/[.+?${}()|[\]\\\/]/g, function (c) { return '\\' + c; }); }
  function netRule(line) {
    if (line.indexOf('@@') === 0) return null;
    var di = line.lastIndexOf('$'), pat = di >= 0 ? line.slice(0, di) : line, opt = di >= 0 ? line.slice(di + 1) : '';
    if (pat.charAt(0) === '/' || pat.indexOf('||') !== 0) return null; // 정규식·주소 앞부분 규칙은 안 씀
    var host = pat.slice(2), types = [], ifd = [], unl = [], load = null;
    var opts = opt ? opt.split(',') : [];
    for (var i = 0; i < opts.length; i++) {
      var o = opts[i].trim(), neg = o.charAt(0) === '~';
      var k = neg ? o.slice(1) : o;
      if (k.indexOf('domain=') === 0) {
        k.slice(7).split('|').forEach(function (d) { if (!d) return; if (d.charAt(0) === '~') unl.push('*' + d.slice(1)); else ifd.push('*' + d); });
      } else if (NET_TYPES[k] && !neg) { if (types.indexOf(NET_TYPES[k]) < 0) types.push(NET_TYPES[k]); }
      else if (k === 'third-party' || k === '3p') load = neg ? 'first-party' : 'third-party';
      else if (k === 'first-party' || k === '1p') load = neg ? 'third-party' : 'first-party';
      else if (k === 'important') { }
      else return null; // redirect·removeparam·jsonprune 같은 건 아이폰 규칙으로 못 바꿈
    }
    if (ifd.length && unl.length) return null;
    var dom = [];
    ifd.forEach(function (d) { dom.push(d.slice(1)); });
    unl.forEach(function (d) { dom.push('~' + d.slice(1)); });
    var hostOnly = host.split(/[\/^*]/)[0];
    var mine = /(^|\.)(youtube|youtube-nocookie|googlevideo|doubleclick|googlesyndication|googleadservices)\.(com|net)$/.test(hostOnly);
    if (!(dom.length ? forUs(dom) : mine)) return null;
    if (!/^[a-z0-9.\-]+([\/^*][\x21-\x7e]*)?$/i.test(host)) return null;
    var body = host.split('').map(function (c) { return c === '*' ? '.*' : c === '^' ? '[/:?=&]' : esc(c); }).join('');
    body = body.replace(/(\[\/:\?=&\])+$/, ''); // 끝의 ^ 는 '여기서 끝나도 됨'
    var trig = { 'url-filter': '^https?://([^/]*\\.)?' + body };
    if (types.length) trig['resource-type'] = types;
    if (load) trig['load-type'] = [load];
    if (ifd.length) trig['if-domain'] = ifd;
    if (unl.length) trig['unless-domain'] = unl;
    return { trigger: trig, action: { type: 'block' } };
  }

  // 표준 CSS 로 안 되는 선택자(:has-text 등)는 안 씀
  var BAD_SEL = /:(has-text|contains|matches-css|matches-attr|matches-path|matches-property|xpath|upward|remove|style|min-text-length|watch-attr|others|-abp-|if|if-not|nth-ancestor)\b/;

  return function (texts, corelibsJSON) {
    var lib = JSON.parse(corelibsJSON), byName = {}, canon = {};
    lib.scriptlets.forEach(function (s) { s.names.forEach(function (n) { byName[n] = s.scriptlet; canon[n] = s.names[0]; }); });
    function find(n) {
      n = UBO_ALIAS[n] || n;
      var c = [n, n + '.js', 'ubo-' + n, 'ubo-' + n + '.js'];
      for (var i = 0; i < c.length; i++) if (byName[c[i]]) return canon[c[i]];
      return null;
    }
    var R = [], X = [], C = [], CX = [], N = [], used = {}, st = { scriptlet: 0, css: 0, net: 0, skipped: 0, blockedTopic: 0, unknown: {} };
    texts.forEach(function (text) {
      text.split(/\r?\n/).forEach(function (raw) {
        var line = raw.trim();
        if (!line || line[0] === '!' || line[0] === '[' || line.indexOf('#') === 0) return;
        if (!/youtube/i.test(line)) return;
        if (BLOCKED_TOPIC.test(line)) { st.blockedTopic++; return; }
        var m, sep;
        // 스크립트 규칙
        if ((sep = line.indexOf('#%#//scriptlet(')) > 0 || (sep = line.indexOf('#@%#//scriptlet(')) > 0 || (sep = line.indexOf('##+js(')) > 0 || (sep = line.indexOf('#@#+js(')) > 0) {
          var exc = line.indexOf('#@%#') === sep || line.indexOf('#@#+js(') === sep;
          var doms = splitDomains(line.slice(0, sep));
          if (!forUs(doms)) return;
          var body = line.indexOf('//scriptlet(') > 0 ? inner(line.slice(sep), '//scriptlet(') : inner(line.slice(sep), '+js(');
          if (body == null) { st.skipped++; return; }
          var a = parseArgs(body); var name = a.shift();
          if (!name) return;
          var cn = find(name);
          if (!cn) { st.unknown[name] = (st.unknown[name] || 0) + 1; return; }
          if (/create-element/.test(cn) && /^script$/i.test(a[1] || '')) { st.skipped++; return; } // 스크립트를 만들어 넣는 규칙 = 그대로 실행하는 JS 와 같아서 안 씀
          var r = { d: doms, n: cn, a: a, t: line };
          if (exc) X.push(r); else { R.push(r); used[cn] = byName[cn]; st.scriptlet++; }
          return;
        }
        if (line.indexOf('#%#') > 0 || line.indexOf('#@%#') > 0) { st.skipped++; return; } // 그대로 실행하는 JS 규칙은 안 씀
        if ((sep = line.indexOf('#@#')) > 0 || (sep = line.indexOf('##')) > 0) {
          var cexc = line.indexOf('#@#') === sep, sel = line.slice(sep + (cexc ? 3 : 2));
          var cd = splitDomains(line.slice(0, sep));
          if (!cd.length || !forUs(cd) || sel.charAt(0) === '^' || sel.charAt(0) === '+' || BAD_SEL.test(sel)) { st.skipped++; return; }
          (cexc ? CX : C).push({ d: cd, s: sel }); if (!cexc) st.css++;
          return;
        }
        if (line.indexOf('#$#') > 0 || line.indexOf('#?#') > 0 || line.indexOf('$$') > 0) { st.skipped++; return; }
        var nr = netRule(line);
        if (nr) { N.push(nr); st.net++; } else st.skipped++;
      });
    });
    // 예외 규칙 적용
    R = R.filter(function (r) { return !X.some(function (x) { return x.n === r.n && (!x.a.length || JSON.stringify(x.a) === JSON.stringify(r.a)) && forUs(x.d); }); });
    C = C.filter(function (c) { return !CX.some(function (x) { return x.s === c.s; }); });
    var fns = Object.keys(used).filter(function (k) { return R.some(function (r) { return r.n === k; }); })
      .map(function (k) { return JSON.stringify(k) + ':' + used[k]; }).join(',\n');
    var script = '(function(){\n'
      + 'var h=location.hostname; if(!/(^|\\.)youtube(-nocookie)?\\.com$/.test(h) || window.__tdABr) return; window.__tdABr=1;\n'
      + 'function dm(d){ if(d.slice(-2)===".*"){var b=d.slice(0,-1); return h.indexOf(b)===0||h.indexOf("."+b)>=0;} return h===d||h.slice(-d.length-1)==="."+d; }\n'
      + 'function ok(ds){ var inc=false; for(var i=0;i<ds.length;i++){ var d=ds[i]; if(d.charAt(0)==="~"){ if(dm(d.slice(1))) return false; } else if(dm(d)) inc=true; } return inc; }\n'
      + 'var F={\n' + fns + '\n};\n'
      + 'var R=' + JSON.stringify(R.map(function (r) { return { d: r.d, n: r.n, a: r.a }; })) + ';\n'
      + 'var C=' + JSON.stringify(C) + ';\n'
      + 'R.forEach(function(r,i){ if(!ok(r.d)||!F[r.n]) return; try{ F[r.n]({name:r.n,args:r.a,engine:"corelibs",verbose:false,uniqueId:"tdab"+i,domainName:h}, r.a); }catch(e){} });\n'
      + 'var css=C.filter(function(c){return ok(c.d);}).map(function(c){return c.s+"{display:none!important}";}).join("\\n");\n'
      + 'if(css){ var add=function(){ var s=document.createElement("style"); s.textContent=css; (document.head||document.documentElement).appendChild(s); }; if(document.documentElement) add(); else document.addEventListener("DOMContentLoaded",add); }\n'
      + '})();';
    return { script: script, rules: JSON.stringify(N), stats: st, version: lib.version };
  };
})();
if (typeof module !== 'undefined') module.exports = tdabConvert;

"""#
}
