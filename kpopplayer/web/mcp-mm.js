'use strict';
// Claude 연결(MCP): MineMusic 화면 기능을 직접 부르는 동작들 (mcpagent.js 의 MCPOPS 에 더함). 폰 리모컨과 별개.
(function () {
  if (!window.__mcpAgent || location.pathname === '/mini') return;
  const onOff = (v, cur) => v === undefined || v === null || v === '' ? !cur : (v === true || v === 'true' || v === 'on' || v === 1 || v === '1');
  const pickSong = s => ({ title: s.title, artist: s.artist, album: s.album, songId: s.songId, local: s.local });
  function state() {
    const el = A[ai];
    const out = { tab, view: view && view.title, queue: queue && queue.title, index: cur >= 0 ? cur : null, count: songs.length,
      song: cur >= 0 && songs[cur] ? pickSong(songs[cur]) : null, playing: !!(el && !el.paused && (el.getAttribute && el.getAttribute('src') || radioOn)),
      t: el ? +(+el.currentTime || 0).toFixed(1) : 0, d: +(curDuration() || 0).toFixed(1), volume: +$('vol').value, muted, shuffle, repeat: repeatMode, eq: eqKey,
      eqPresets: Object.keys(EQ_PRESETS), normalize: normOn, radio: radioOn ? (radioOn.name || radioOn.id) : null, status: curStatus || ($('status') && $('status').textContent) || '' };
    if (sleepAt) out.sleep = Math.max(0, Math.round((sleepAt - Date.now()) / 60000)) + '분 뒤 멈춤'; else if (sleepEnd) out.sleep = '이 곡 끝나면 멈춤';
    if (curLyric) out.lyric = curLyric;
    return out;
  }
  function queueList(x) {
    const from = Math.max(0, +(x.from ?? Math.max(0, cur - 2))), n = Math.min(200, +(x.n || 30));
    return { queue: queue && queue.title, index: cur, count: songs.length, items: songs.slice(from, from + n).map((s, k) => Object.assign({ i: from + k, now: from + k === cur }, pickSong(s))) };
  }
  function player(x) {
    const action = x.action, val = x.value;
    switch (action) {
      case 'state': return state();
      case 'queue': return queueList(x);
      case 'play': if (A[ai].paused) togglePlay(); break;
      case 'pause': if (!A[ai].paused) togglePlay(); break;
      case 'toggle': togglePlay(); break;
      case 'next': next(); break;
      case 'prev': prev(); break;
      case 'seek': if (!canSeek()) throw new Error('지금은 위치를 옮길 수 없습니다'); A[ai].currentTime = Math.max(0, Math.min(curDuration() - 0.5, +val || 0)); syncLyrics(true); break;
      case 'seek_by': seekBy(+val || 0); break;
      case 'volume': $('vol').value = Math.max(0, Math.min(100, +val || 0)); $('vol').oninput(); break;
      case 'mute': if (onOff(val, muted) !== muted) $('bMute').onclick(); break;
      case 'shuffle': if (onOff(val, shuffle) !== shuffle) $('bShuffle').onclick(); break;
      case 'repeat': setRepeat(val === 'one' || val === 'off' ? val : 'all'); break;
      case 'eq': if (!EQ_PRESETS[val]) throw new Error('EQ: ' + Object.entries(EQ_PRESETS).map(([k, v]) => k + '(' + v[0] + ')').join(', ')); setEq(val); break;
      case 'normalize': setNorm(onOff(val, normOn)); break;
      case 'sleep': setSleep(val === 'end' ? 'end' : (+val || 0)); break;
      case 'jump': { const k = +val; if (!songs[k]) throw new Error('0~' + (songs.length - 1) + ' 사이 번호'); if (cur >= 0) hist.push({ q: queue.id, i: cur }); playIndex(k); break; }
      case 'remove': { const k = +val; if (!songs[k] || k === cur) throw new Error('지금 곡이 아닌 재생 목록 번호'); songs.splice(k, 1); if (k < cur) cur--; queuedNext = null; if (preId) { clearEl(A[1 - ai]); preId = null; } updQueueBadge(); break; }
      case 'clear_queue': songs = songs.filter((s, k) => !(k > cur && s._q)); queuedNext = null; if (preId) { clearEl(A[1 - ai]); preId = null; } updQueueBadge(); break;
      case 'similar': { const s = x.song || songs[cur]; if (!s) throw new Error('기준 곡이 없습니다'); startRadio(s); break; }
      case 'mv': { const s = x.song || songs[cur]; if (!s) throw new Error('곡이 없습니다'); openMV(s); break; }
      case 'lyrics_big': bigLyrics(onOff(val, $('lyrBig').classList.contains('on'))); break;
      case 'station': playStation(val); break;
      case 'stop_radio': stopRadio(); setPlayIcon(false); break;
      case 'tab': setTab(val); break;
      default: throw new Error('모르는 동작: ' + action);
    }
    return new Promise(r => setTimeout(() => r(state()), 300));
  }
  Object.assign(window.MCPOPS, {
    state, player, queue: queueList,
    load(x) { // 곡들로 재생 목록을 바꾸고 i 번째부터
      if (!x.songs || !x.songs.length) throw new Error('곡이 없습니다');
      if (x.queue && x.queue.id === queue.id && cur >= 0) hist.push({ q: queue.id, i: cur }); else hist = [];
      songs = x.songs; queue = x.queue || { id: 'mcp', title: 'Claude가 고른 곡', kind: 'now' };
      playIndex(+x.i || 0);
      // 내 리스트에서 트는 것(TubeDeck 에서 넘긴 'TubeDeck' 리스트 등)이면 오른쪽도 그 리스트로 (전에는 보던 TOP 100 그대로였음)
      const lid = queue.kind === 'my' && String(queue.id).startsWith('list:') ? String(queue.id).slice(5) : '';
      if (lid) (async () => {
        try { await loadAllLists(); } catch (e) { }
        if (lists.some(l => l.id === lid)) { listId = lid; store.set('listId', listId); setTab('my'); refreshAddButtons(); }
      })();
      return new Promise(r => setTimeout(() => r(state()), 400));
    },
    enqueue(x) { for (const s of (x.songs || [])) queueSong(s, !!x.next); return { done: (x.songs || []).length + '곡 넣음', count: songs.length }; },
    async showList(x) { // 리스트 화면 (새로 만든 리스트도 보이게 다시 읽음)
      await loadAllLists();
      listId = lists.some(l => l.id === x.id) ? x.id : 'my';
      store.set('listId', listId);
      setTab('my');
      refreshAddButtons();
      return { done: '리스트: ' + listNameOf(listId) };
    },
    async reloadLists() { await loadAllLists(); if (tab === 'my') { renderListBar(); openList(listId); } refreshAddButtons(); return { done: '리스트를 다시 읽었습니다' }; },
  });
})();
