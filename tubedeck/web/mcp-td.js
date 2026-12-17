'use strict';
// Claude 연결(MCP): TubeDeck 화면 기능을 직접 부르는 동작들 (mcpagent.js 의 MCPOPS 에 더함). 폰 리모컨과 별개.
(function () {
  if (!window.__mcpAgent) return;
  const onOff = (v, cur) => v === undefined || v === null || v === '' ? !cur : (v === true || v === 'true' || v === 'on' || v === 1 || v === '1');
  function act() { // 지금 조작할 플레이어
    if (document.body.classList.contains('miniwin') && MiniWin.player) return { p: MiniWin.player, kind: 'miniwin' };
    const a = RC.active();
    return a || null;
  }
  function needP() {
    const a = act();
    if (!a || !a.p) throw new Error(a && a.kind === 'deck' ? '멀티뷰 화면입니다 (td_ui deck 동작을 쓰세요)' : '재생 중인 영상이 없습니다');
    return a;
  }
  // 플레이어 ⚙ 메뉴의 한 칸을 글자로 골라 누름 (화면에서 고르는 것과 똑같이)
  function menuPick(p, page, want) {
    p.openMenu(page);
    const items = [...(p.menuEl ? p.menuEl.querySelectorAll('.mi') : [])];
    const w = String(want).toLowerCase().replace(/p$/, '');
    const hit = items.find(i => i.textContent.trim().toLowerCase() === w) || items.find(i => i.textContent.trim().toLowerCase().startsWith(w)) || items.find(i => i.textContent.toLowerCase().includes(w));
    const names = items.map(i => i.textContent.trim());
    if (!hit) { p.closeMenu(); throw new Error('고를 수 있는 것: ' + names.join(' | ')); }
    hit.click();
    if (p.menuOpen) p.closeMenu();
    return hit.textContent.trim();
  }
  function menuList(p, page) {
    p.openMenu(page);
    const names = [...(p.menuEl ? p.menuEl.querySelectorAll('.mi') : [])].map(i => ({ name: i.textContent.trim(), on: i.classList.contains('on') }));
    p.closeMenu();
    return names;
  }
  function state() {
    const a = act(), out = { where: location.hash, window: document.body.classList.contains('miniwin') ? 'mini' : 'main' };
    out.autoplay = !!S.autoplay; out.theater = !!S.theater; out.audioOnly = !!S.audioOnly; out.normalize = !!S.normalize; out.deck = Deck.count();
    if (!a) { out.playing = false; return out; }
    out.kind = a.kind;
    const p = a.p;
    if (!p) return out;
    const v = p.v, m = p.meta || {};
    Object.assign(out, { id: m.id, title: m.title || (p.info && p.info.title), channel: m.channel, t: +v.currentTime.toFixed(1), d: p.duration() ? +p.duration().toFixed(1) : null, paused: v.paused,
      volume: Math.round(v.volume * 100), muted: v.muted, speed: v.playbackRate, loop: v.loop, live: !!(p.info && p.info.live), fullscreen: !!p.fsOn,
      quality: (p.prefQ === 'auto' || !p.prefQ ? '자동 ' : '') + p.qLabel(), captions: p.capCur ? p.capCur.name : '끔' });
    if (p.ab) out.ab = p.ab;
    return out;
  }
  function player(x) {
    const action = x.action, val = x.value;
    if (action === 'state') return state();
    const a = needP(), p = a.p, v = p.v;
    switch (action) {
      case 'play': p.play(); break;
      case 'pause': p.pause(); break;
      case 'toggle': p.toggle(); break;
      case 'seek': p.seek(Math.max(0, +val || 0)); break;
      case 'seek_by': p.seek(Math.max(0, Math.min((p.duration() || 1e9) - 1, v.currentTime + (+val || 0)))); break;
      case 'live': if (p.info && p.info.live) p.liveJump(); else throw new Error('실시간 방송이 아닙니다'); break;
      case 'volume': v.muted = false; v.volume = Math.max(0, Math.min(1, (+val || 0) / 100)); p.updVol && p.updVol(); if (p.mode === 'main') { S.volume = v.volume; saveSettingsLater({ volume: v.volume }); } break;
      case 'mute': p.setMuted(onOff(val, v.muted)); break;
      case 'speed': v.playbackRate = Math.max(0.1, Math.min(4, +val || 1)); break;
      case 'loop': v.loop = onOff(val, v.loop); break;
      case 'ab': p.abStep(); break; // 누를 때마다 A → B → 끔
      case 'quality': return { done: '화질: ' + menuPick(p, 'quality', val || '자동') };
      case 'captions': if (!(p.info && (p.info.captions || []).length)) throw new Error('이 영상에는 자막이 없습니다');
        if (!val || val === 'off' || val === '끔') return { done: '자막: ' + menuPick(p, 'cc', '사용 안 함') }; return { done: '자막: ' + menuPick(p, 'cc', val) };
      case 'audio_lang': { const at = p.audioTracks(); return { done: '오디오: ' + menuPick(p, at.length > 1 ? 'audio' : p.info && p.info.localAudio && p.info.localAudio.length > 1 ? 'laudio' : 'daudio', val) }; }
      case 'options': return { quality: menuList(p, 'quality'), captions: p.info && (p.info.captions || []).length ? menuList(p, 'cc') : [], speed: menuList(p, 'speed'), audio: p.audioTracks().length > 1 ? menuList(p, 'audio') : [] };
      case 'audio_only': if (onOff(val, S.audioOnly) !== !!S.audioOnly) p.toggleAudioOnly(); break;
      case 'normalize': S.normalize = onOff(val, S.normalize); saveSettings({ normalize: S.normalize }); p.applyGain(); break;
      case 'snapshot': p.snapshot(); return { done: '장면을 사진 폴더\\TubeDeck 에 저장했습니다' };
      case 'stats': p.toggleStats(); break;
      case 'fullscreen': if (onOff(val, !!p.fsOn) !== !!p.fsOn) p.toggleFS(); break;
      case 'theater': if (a.kind === 'watch' && onOff(val, S.theater) !== !!S.theater) Watch.toggleTheater(); break;
      case 'next': if (a.next) a.next(); else throw new Error('다음이 없습니다'); break;
      case 'prev': if (a.prev) a.prev(); else throw new Error('이전이 없습니다'); break;
      case 'autoplay': S.autoplay = onOff(val, S.autoplay); saveSettings({ autoplay: S.autoplay }); { const t = document.querySelector('.upNext .tog2'); if (t) t.classList.toggle('on', S.autoplay); } break;
      case 'mini': { // 항상 위 미니 창으로
        const m = p.meta || {};
        MiniWin.open({ id: m.id, title: m.title, thumb: m.thumb, type: 'video' }, Math.floor(v.currentTime));
        return { done: '미니 창으로 옮겼습니다' };
      }
      case 'deck_add': if (a.kind === 'watch') { Watch.addToDeck(); break; } throw new Error('영상 보기 화면에서만 멀티뷰에 넣을 수 있습니다');
      case 'stop': if (a.kind === 'watch' && Watch.docked) Watch.close(); else go('#/home'); break;
      default: throw new Error('모르는 동작: ' + action);
    }
    return new Promise(r => setTimeout(() => r(state()), 350));
  }
  function deck(x) { // 멀티뷰: play·pause·all·tog(i)·snd(i)·big(i)·del(i)·clear·mix(m)·lay(l)·crop(on)·ind(on)·mv(i,d)
    if (parseHash().parts[0] !== 'deck') go('#/deck');
    const d = Object.assign({}, x); d.a = x.action;
    if (d.i !== undefined) d.i = +d.i;
    switch (d.a) {
      case 'play': Deck.tiles.forEach(t => t.player && t.player.play()); break;
      case 'pause': Deck.tiles.forEach(t => t.player && t.player.pause()); break;
      case 'clear': Deck.clear(); break;
      case 'tog': { const t = Deck.tiles[d.i]; if (t && t.player) t.player.toggle(); break; }
      case 'snd': if (Deck.tiles[d.i]) Deck.soundBtn(d.i); break;
      case 'big': if (Deck.tiles[d.i]) Deck.toggleSpot(d.i); break;
      case 'del': if (Deck.tiles[d.i]) Deck.remove(d.i); break;
      case 'mix': Deck.setAudio(d.m || 'focus'); break;
      case 'lay': Deck.setLayout(String(d.l)); break;
      case 'crop': Deck.fill = !!d.on; Deck.save(); Deck.render(); break;
      case 'mv': if (Deck.tiles[d.i]) Deck.swap(d.i, d.i + (+d.d || 0)); break;
      case 'add': if (d.item && d.item.id) Deck.add(d.item, true); break;
      case 'state': break;
      default: throw new Error('모르는 멀티뷰 동작: ' + d.a);
    }
    return new Promise(r => setTimeout(() => r({ tiles: Deck.tiles.map((t, i) => ({ i, id: t.item.id, title: t.item.title, playing: !!(t.player && t.player.v && !t.player.v.paused), muted: !!(t.player && t.player.v && t.player.v.muted), big: Deck.spot === i })), audio: Deck.audio, layout: String(Deck.layout), max: Deck.max }), 300));
  }
  Object.assign(window.MCPOPS, {
    state, player, deck,
    nav(x) { if (!String(x.hash || '').startsWith('#/')) throw new Error("hash 는 '#/' 로 시작해야 합니다"); window.focus(); go(x.hash); return new Promise(r => setTimeout(() => r({ done: '이동: ' + x.hash }), 500)); },
    // 실시간 번역·통역 (aitrans.js): action on|off|status
    async translate(x) {
      if (!window.AITrans) throw new Error('이 판에는 실시간 번역이 없습니다');
      if (x.action === 'off') return AITrans.stop();
      if (x.action === 'status' || !x.action) return AITrans.status();
      const a = needP();
      await AITrans.start(a.p, { to: x.to ?? 'ko', voice: !!x.voice, voice_name: x.voice_name, speed: x.speed, original: !!x.original, from: x.from });
      return new Promise(r => setTimeout(() => r(AITrans.status()), 1500));
    },
    // 해설: [{at, text}] 을 정한 시각에 읽어 줌
    async narrate(x) {
      if (!window.AITrans) throw new Error('이 판에는 해설 기능이 없습니다');
      if (x.action === 'off') return AITrans.stop();
      const a = needP();
      if (a.p.info && a.p.info.live) throw new Error('생방송에는 미리 쓴 해설을 얹을 수 없습니다 (live_translate 를 쓰세요)');
      await AITrans.start(a.p, { to: '', voice: true, voice_name: x.voice_name, speed: x.speed || 1.0, original: false, segments: x.segments || [] });
      if (x.from !== undefined && x.from !== null) a.p.seek(Math.max(0, +x.from || 0));
      if (x.play !== false) a.p.play();
      return new Promise(r => setTimeout(() => r(AITrans.status()), 1500));
    },
  });
})();
