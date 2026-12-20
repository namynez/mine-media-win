#!/usr/bin/env python3
"""곡 사이 찾기 공용 코드를 MineMusic(kpopplayer) → TubeDeck 으로 복사 (12-20~).
kpopplayer/silence.go 의 findSongGaps·musicNov·findSongGapsM·musicCut + kpopplayer/music.go 를 tubedeck/gaps_shared.go·music.go 로.
고친 뒤: python3 tools/sync_gaps.py && (cd tubedeck && go vet .)"""
import os, re
R = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
s = open(os.path.join(R, 'kpopplayer/silence.go'), encoding='utf-8').read()
def block(start_marker, func_name):
    a = s.index(start_marker)
    b = s.index('\n}\n', s.index('func ' + func_name)) + 3
    return s[a:b]
body = block('// 곡 사이 찾기 v2', 'findSongGapsM(') + '\n' + block('// [lo, hi] 에서 음악 변화가', 'musicCut(')
head = '''package main

// 자동 복사 (tools/sync_gaps.py) — 원본은 kpopplayer/silence.go. 여기서 고치지 말 것.

import (
\t"math"
\t"sort"
)

'''
open(os.path.join(R, 'tubedeck/gaps_shared.go'), 'w', encoding='utf-8').write(head + body)
m = open(os.path.join(R, 'kpopplayer/music.go'), encoding='utf-8').read()
m = m.replace('package main\n', 'package main\n\n// 자동 복사 (tools/sync_gaps.py) — 원본은 kpopplayer/music.go. 여기서 고치지 말 것.\n', 1)
open(os.path.join(R, 'tubedeck/music.go'), 'w', encoding='utf-8').write(m)
import subprocess
subprocess.run(['gofmt', '-w', os.path.join(R, 'tubedeck/gaps_shared.go'), os.path.join(R, 'tubedeck/music.go')])
print('ok', len(body), len(m))
