// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.
(() => {
  const SECTIONS = ['Intro', 'Main A', 'Main B', 'Fill AB', 'Fill BA', 'Ending'];
  const ONE_BAR = ['Intro → A', 'A → B', 'B → A', 'Fill → B', 'Fill → A', 'End → Stop'];
  const ROOTS = ['C', 'C♯', 'D', 'E♭', 'E', 'F', 'F♯', 'G', 'A♭', 'A', 'B♭', 'B'];
  const TYPES = ['maj7', 'maj', '6', 'm7(11)', 'maj7(9)', 'add9', 'm', 'm6', 'm7', 'm7♭5', 'mMaj7', 'm7(9)', 'madd9', '7', '7♯5', '7♭9', '7(9)', '7♯9', '7♯11', '7♭13', '7(13)', '7sus4', 'sus4', 'dim', 'aug', '6(9)', '7♭5'];
  // Scales for filling the chord pads, as semitones above the key.
  const SCALES = {
    major: ['Major', [0, 2, 4, 5, 7, 9, 11]],
    minor: ['Natural minor', [0, 2, 3, 5, 7, 8, 10]],
    harmonic: ['Harmonic minor', [0, 2, 3, 5, 7, 8, 11]],
    dorian: ['Dorian', [0, 2, 3, 5, 7, 9, 10]],
    mixolydian: ['Mixolydian', [0, 2, 4, 5, 7, 9, 10]],
    // Eight roots a fifth apart from the key, each a major triad or dominant
    // seventh: ascending C G D A…, descending C F B♭ E♭….
    fifthsUp: ['Circle of fifths ascending', 7],
    fifthsDown: ['Circle of fifths descending', 5],
  };
  // The chord on each degree of a scale, stacked in thirds from the scale's own
  // notes, then the V7 that leads home. The unit has no diminished seventh or
  // major seventh sharp five, so those degrees fall back to dim and aug.
  const scaleChords = (key, scale, sevenths) => {
    const steps = SCALES[scale][1];
    if (!Array.isArray(steps)) return Array.from({length: 8}, (_, i) => [(key + i * steps) % 12, sevenths ? 13 : 1]);
    const pads = steps.map((root, i) => {
      const above = n => (steps[(i + n) % 7] - root + 12) % 12;
      const triad = above(2) + ',' + above(4);
      if (!sevenths) return [(key + root) % 12, {'4,7': 1, '3,7': 6, '3,6': 23, '4,8': 24}[triad]];
      return [(key + root) % 12, {'4,7,11': 0, '4,7,10': 13, '3,7,10': 8, '3,7,11': 10, '3,6,10': 9, '3,6,9': 23, '4,8,11': 24}[triad + ',' + above(6)]];
    });
    return [...pads, [(key + 7) % 12, 13]];
  };
  const TRACKS = ['Drums 1', 'Drums 2', 'Percussion', 'Bass', 'Chord 1', 'Chord 2', 'Chord 3', 'Chord 4'];
  const initial = {
    favorites: [], setlist: [], keepTempo: false, keepMutes: false, sectionGrid: 'bar', chordGrid: 'bar', transitionLengths: ['whole','whole','whole','whole','whole','whole'],
    pads: [[0, 1], [5, 1], [7, 1], [9, 6], [2, 6], [4, 6], [7, 13], [0, 6]],
    padFill: {key: 0, scale: 'major', sevenths: false},
    // Sixteen bars are kept whatever the length, so shortening a loop loses nothing.
    sequence: {bars: 8, chords: Array(16).fill(null), sections: Array(16).fill(-1)},
    scenes: [{name:'Full', mask:0}, {name:'Rhythm', mask:240}, {name:'Drums', mask:248}, {name:'Break', mask:255}],
  };
  let prefs = structuredClone(initial);
  try {
    const saved = JSON.parse(localStorage.getItem('qyo.performance') || 'null');
    if (saved) {
      for (const key of ['favorites', 'setlist']) if (Array.isArray(saved[key])) prefs[key] = saved[key].filter(n => Number.isInteger(n) && n >= 1 && n <= 128);
      prefs.keepTempo = saved.keepTempo === true;
      prefs.keepMutes = saved.keepMutes === true;
      const gridValue = g => ['quarter','half','bar','two','four'].includes(g);
      for (const key of ['sectionGrid','chordGrid']) if (gridValue(saved[key])) prefs[key] = saved[key];
      // Six 2-bar lengths are the old untouched default, which became whole sections.
      if (Array.isArray(saved.transitionLengths) && saved.transitionLengths.length === 6 && saved.transitionLengths.every(g => g === 'whole' || gridValue(g)) && !saved.transitionLengths.every(g => g === 'two')) prefs.transitionLengths = saved.transitionLengths;
      if (Array.isArray(saved.pads) && saved.pads.length === 8 && saved.pads.every(p => Array.isArray(p) && p[0]>=0 && p[0]<12 && p[1]>=0 && p[1]<TYPES.length)) prefs.pads = saved.pads;
      const fill = saved.padFill;
      if (fill && Number.isInteger(fill.key) && fill.key >= 0 && fill.key < 12 && SCALES[fill.scale]) prefs.padFill = {key: fill.key, scale: fill.scale, sevenths: fill.sevenths === true};
      const seq = saved.sequence;
      if (seq && [4, 8, 12, 16].includes(seq.bars) && Array.isArray(seq.chords) && seq.chords.length === 16 && Array.isArray(seq.sections) && seq.sections.length === 16
        && seq.chords.every(c => c === null || (Array.isArray(c) && c[0] >= 0 && c[0] < 12 && c[1] >= 0 && c[1] < TYPES.length))
        && seq.sections.every(v => Number.isInteger(v) && v >= -1 && v <= 5)) prefs.sequence = {bars: seq.bars, chords: seq.chords, sections: seq.sections};
      if (Array.isArray(saved.scenes) && saved.scenes.length === 4 && saved.scenes.every(s => Number.isInteger(s.mask) && s.mask>=0 && s.mask<=255)) prefs.scenes = saved.scenes;
    }
  } catch (_) {}
  const save = () => { try { localStorage.setItem('qyo.performance', JSON.stringify(prefs)); } catch (_) {} };
  const chordName = (root, type) => ROOTS[root] + (type === 1 ? '' : (TYPES[type] || ''));
  const number = n => String(n).padStart(3, '0');
  const button = (label, action) => {
    const el = document.createElement('button');
    el.type = 'button'; el.textContent = label;
    if (action) el.addEventListener('click', action);
    return el;
  };

  function initialize() {
    const root = document.documentElement;
    const classic = document.querySelector('main');
    classic.id = 'classic';
    const header = document.createElement('header');
    header.className = 'view-header';
    header.innerHTML = `<span class="workspace-title">QYΩ <span>Pattern performance</span></span><nav aria-label="Interface"><button type="button" data-view="workspace">Performance</button><button type="button" data-view="classic">Original panel</button></nav>`;
    const workspace = document.createElement('main');
    workspace.id = 'workspace';
    workspace.innerHTML = `
      <div class="performance-top">
        <div class="now-pattern"><span id="ws-number">—</span><div><h1 id="ws-name">Connecting…</h1><p id="ws-position">Pattern mode</p></div></div>
        <div class="transport"><button type="button" id="ws-play">▶ Play</button><button type="button" id="ws-stop">■ Stop</button></div>
        <div class="tempo-control"><label for="ws-tempo">BPM</label><input type="number" id="ws-tempo" min="25" max="300" step="1"><button type="button" id="ws-tap">Tap</button><label class="tempo-lock"><input type="checkbox" id="ws-lock"> Keep tempo</label></div>
        <div class="master-audio"><label>Sound <span id="ws-sound"></span></label><label for="vol">Master <span id="ws-master"></span></label></div>
      </div>
      <p id="ws-message" role="status" aria-live="polite"></p>
      <div class="performance-layout">
        <aside class="pattern-browser" aria-label="Pattern browser">
          <div class="browser-heading"><h2>Patterns</h2><button type="button" id="ws-favorites" aria-pressed="false" title="Show favorites">★</button></div>
          <input type="search" id="ws-search" placeholder="Find a pattern…" aria-label="Find a pattern">
          <div id="ws-patterns" class="pattern-list"></div>
          <div class="setlist-heading"><h2>Setlist</h2><button type="button" id="ws-add-current" title="Add current pattern to setlist">+ Current</button></div>
          <div id="ws-setlist"></div>
        </aside>
        <div class="performance-body">
          <section class="section-panel" aria-label="Pattern sections"><div class="section-heading"><h2>Sections</h2><label class="launch-grid">Change in <select id="ws-section-grid" aria-label="Section change boundary"></select></label><span id="ws-transition"></span><button type="button" id="ws-cancel-section" hidden>Cancel</button></div><div id="ws-transition-lengths" role="group" aria-label="How long each transition plays before moving on"></div><div id="ws-one-bar" role="group" aria-label="One-bar section actions"></div><div id="ws-sections"></div></section>
          <section class="harmony-panel" aria-label="Chords">
            <div class="chord-heading"><h2>Chord</h2><strong id="ws-current-chord">—</strong><label class="launch-grid">Launch on <select id="ws-chord-grid" aria-label="Chord launch boundary"></select></label><span id="ws-chord-pending"></span><button type="button" id="ws-cancel-chord" hidden>Cancel</button></div>
            <div class="chord-input"><div id="ws-roots" aria-label="Chord root"></div><select id="ws-chord-type" aria-label="Chord type"></select><button type="button" id="ws-chord-apply">Play chord</button></div>
            <div class="pad-heading"><span>Chord pads</span><button type="button" id="ws-store-pad" aria-pressed="false">Store chord</button></div><div id="ws-pad-fill" role="group" aria-label="Fill the pads with the chords of a scale"><select id="ws-fill-key" aria-label="Key"></select><select id="ws-fill-scale" aria-label="Scale"></select><select id="ws-fill-sevenths" aria-label="Triads or sevenths"><option value="">Triads</option><option value="7">Sevenths</option></select><button type="button" id="ws-fill-pads">Fill pads</button><button type="button" id="ws-undo-fill" hidden>Undo fill</button></div><div id="ws-pads"></div>
          </section>
          <section class="sequence-panel" aria-label="Chord and section sequence">
            <div class="sequence-heading"><h2>Sequence</h2><label class="launch-grid">Loop <select id="ws-seq-length" aria-label="Sequence length in bars"><option value="4">4 bars</option><option value="8">8 bars</option><option value="12">12 bars</option><option value="16">16 bars</option></select></label><button type="button" id="ws-seq-play" aria-pressed="false">Play sequence</button><button type="button" id="ws-seq-clear">Clear</button></div>
            <div id="ws-seq-grid" role="list" aria-label="Sequence bars"></div>
            <p class="sequence-hint">Drag chords (the pads or the Queue button) and section buttons into the bars. A blank box keeps what was playing. Drag a chord or section between bars to move it (Alt or Option copies it), or out of the grid to remove it.</p>
          </section>
          <section class="mixer-panel" aria-label="Pattern tracks">
            <div class="mixer-heading"><h2>Tracks</h2><div id="ws-scenes" aria-label="Mute scenes"></div><button type="button" id="ws-store-scene" aria-pressed="false">Store mutes</button><button type="button" id="ws-clear-solos">Clear solos</button><label class="mixer-keep" title="Keep the mutes and solos set here when switching patterns"><input type="checkbox" id="ws-keep-mutes"> Keep mutes</label></div>
            <div id="ws-tracks"></div>
          </section>
        </div>
      </div>
      <details id="ws-reference"><summary>Original display & controls</summary><div id="ws-panel"></div></details>
      <details id="ws-settings"><summary>Audio settings, files & MIDI</summary><div id="ws-device"></div><div id="ws-settings-content"></div></details>`;
    document.body.insertBefore(header, classic);
    document.body.insertBefore(workspace, classic);
    const get = id => document.getElementById(id);
    const moves = [];
    function move(element, target) {
      const marker = document.createComment('original control position');
      element.before(marker);
      moves.push({element, marker, target:get(target)});
    }
    const stageCard = classic.firstElementChild;
    move(get('sound'), 'ws-sound');
    move(get('vol'), 'ws-master');
    move(get('reset').closest('.strow'), 'ws-device');
    move(get('factory').closest('.strow'), 'ws-device');
    move(stageCard, 'ws-panel');
    for (const element of Array.from(classic.children)) {
      if (element !== stageCard) move(element, 'ws-settings-content');
    }
    function selectView(view) {
      const modern = view === 'workspace';
      // Restore nested nodes before their parent cards.
      for (const {element, marker, target} of moves) {
        if (modern) target.append(element); else marker.after(element);
      }
      root.dataset.view = view;
      workspace.hidden = !modern;
      classic.hidden = modern;
      for (const el of header.querySelectorAll('[data-view]')) el.setAttribute('aria-pressed', String(el.dataset.view===view));
      const url = new URL(location.href); url.searchParams.set('view', view); history.replaceState(null, '', url);
    }
    for (const el of header.querySelectorAll('[data-view]')) el.addEventListener('click', () => selectView(el.dataset.view));
    const query = new URLSearchParams(location.search);
    selectView(query.get('view')==='classic'||query.has('ad') ? 'classic' : 'workspace');
    // Form controls keep their normal keyboard behavior, including Enter and Space.
    // Only key presses are kept from the panel: a key-up still reaches it, so a
    // panel key pressed elsewhere is released even if focus moved to a control.
    for (const container of [header, workspace]) {
      container.addEventListener('keydown', event => {
        if (!event.target.closest('#ws-panel') && event.target.closest('button,input,select,textarea,summary')) event.stopPropagation();
      });
    }

    let state = null, patterns = [], favoritesOnly = false, storePad = false, storeScene = false;
    let lastSection = null, lastPattern = null, selectedRoot = 0, selectedType = 1;
    let queue = Promise.resolve(), launchQueue = Promise.resolve(), fetching = false, pending = 0, lastError = '';
    const trackElements = [];
    const noteTimes = Array(32).fill(0);
    if (window.QYPanel) window.QYPanel.sound.parser.onNote = part => { noteTimes[part] = performance.now(); };
    const message = text => { get('ws-message').textContent = text; };
    // ---- sequence ----
    // Drag sources hand their payload over in a variable: a page drag only
    // carries strings, and dragover cannot read them.
    let dragPayload = null, dragDropped = false;
    function draggable(el, payload) {
      el.draggable = true;
      el.addEventListener('dragstart', event => {
        dragPayload = payload(); dragDropped = false;
        event.dataTransfer.effectAllowed = 'copyMove';
        event.dataTransfer.setData('text/plain', el.textContent);
      });
      el.addEventListener('dragend', () => {
        // A bar's chord or section dragged out of the grid is removed.
        if (dragPayload && dragPayload.kind === 'slot' && !dragDropped) setSlot(dragPayload.part, dragPayload.from, null);
        dragPayload = null;
      });
    }
    const seq = prefs.sequence;
    let seqUndo = null;
    const seqPayload = () => ({chords: seq.chords.slice(0, seq.bars).map(c => c || []), sections: seq.sections.slice(0, seq.bars)});
    function seqChanged() {
      save(); renderSequence();
      if (seqUndo && seqUndo !== 'keep') { seqUndo = null; get('ws-seq-clear').textContent = 'Clear'; }
      if (state && state.sequence) command({action:'sequence', value:0, sequence:seqPayload()}).catch(() => {});
    }
    function setSlot(part, bar, value) {
      if (part === 'chord') seq.chords[bar] = value; else seq.sections[bar] = value === null ? -1 : value;
      seqChanged();
    }
    function renderSequence() {
      get('ws-seq-length').value = String(seq.bars);
      const grid = get('ws-seq-grid');
      grid.replaceChildren();
      for (let i = 0; i < seq.bars; i++) {
        const cell = document.createElement('div');
        cell.className = 'seq-bar'; cell.dataset.bar = i; cell.setAttribute('role', 'listitem');
        const label = (seq.chords[i] ? chordName(...seq.chords[i]) : 'same chord') + ', ' + (seq.sections[i] >= 0 ? SECTIONS[seq.sections[i]] : 'same section');
        cell.setAttribute('aria-label', 'Bar '+(i+1)+': '+label);
        const num = document.createElement('span'); num.className = 'seq-num'; num.textContent = i + 1; cell.append(num);
        for (const part of ['chord', 'section']) {
          const value = part === 'chord' ? seq.chords[i] : (seq.sections[i] >= 0 ? seq.sections[i] : null);
          const slot = document.createElement('div');
          slot.className = 'seq-' + part;
          if (value !== null) {
            const text = document.createElement('span');
            text.textContent = part === 'chord' ? chordName(...value) : SECTIONS[value];
            const clear = document.createElement('button');
            clear.type = 'button'; clear.className = 'seq-remove'; clear.textContent = '×';
            clear.setAttribute('aria-label', 'Remove the '+part+' from bar '+(i+1));
            clear.addEventListener('click', () => setSlot(part, i, null));
            slot.append(text, clear);
            draggable(slot, () => ({kind:'slot', part, from:i}));
          }
          cell.append(slot);
        }
        cell.addEventListener('dragover', event => { if (dragPayload) { event.preventDefault(); event.dataTransfer.dropEffect = event.altKey ? 'copy' : 'move'; cell.classList.add('over'); } });
        cell.addEventListener('dragleave', event => { if (!cell.contains(event.relatedTarget)) cell.classList.remove('over'); });
        cell.addEventListener('drop', event => {
          event.preventDefault(); cell.classList.remove('over');
          const p = dragPayload; if (!p) return;
          dragDropped = true;
          if (p.kind === 'chord') seq.chords[i] = p.chord;
          else if (p.kind === 'section') seq.sections[i] = p.value;
          else if (p.kind === 'slot' && p.from !== i) {
            const list = p.part === 'chord' ? seq.chords : seq.sections;
            list[i] = list[p.from];
            if (!event.altKey) list[p.from] = p.part === 'chord' ? null : -1;
          }
          seqChanged();
        });
        grid.append(cell);
      }
      renderSequencePosition();
    }
    function renderSequencePosition() {
      const running = state && state.sequence;
      get('ws-seq-play').setAttribute('aria-pressed', String(Boolean(running)));
      get('ws-seq-play').textContent = running ? 'Stop sequence' : 'Play sequence';
      for (const cell of get('ws-seq-grid').children) cell.classList.toggle('now', Boolean(running && running.bar === +cell.dataset.bar));
    }
    get('ws-seq-length').addEventListener('change', () => { seq.bars = +get('ws-seq-length').value; seqChanged(); });
    get('ws-seq-play').addEventListener('click', () => {
      const el = get('ws-seq-play');
      if (state && state.sequence) command({action:'stopSequence'}, el).catch(() => {});
      else command({action:'sequence', value:1, sequence:seqPayload()}, el).catch(() => {});
    });
    get('ws-seq-clear').addEventListener('click', () => {
      if (seqUndo) {
        seq.chords = seqUndo.chords; seq.sections = seqUndo.sections; prefs.sequence = seq; seqUndo = null;
        get('ws-seq-clear').textContent = 'Clear'; seqChanged(); return;
      }
      const before = {chords: [...seq.chords], sections: [...seq.sections]};
      seq.chords = Array(16).fill(null); seq.sections = Array(16).fill(-1);
      seqUndo = 'keep'; seqChanged(); seqUndo = before;
      get('ws-seq-clear').textContent = 'Undo clear';
    });

    function command(data, element) {
      pending++;
      if (element) element.disabled = true;
      workspace.setAttribute('aria-busy', 'true');
      message('Applying…');
      const musicalLaunch=Boolean(data.grid)||['cancelSection','cancelChord','sequence','stopSequence'].includes(data.action);
      const previous=musicalLaunch?launchQueue:queue;
      const request = previous.catch(() => {}).then(async () => {
        const response = await fetch('/performance', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(data)});
        if (!response.ok) throw new Error((await response.text()).trim());
        const next = await response.json();
        lastError = ''; render(next);
        return next;
      });
      if (musicalLaunch) launchQueue=request; else queue=request;
      request.catch(error => { lastError = error.message; }).finally(() => {
        pending--; if (element) element.disabled = false;
        workspace.setAttribute('aria-busy', String(pending>0));
        message(lastError || (pending ? 'Applying…' : ''));
      });
      return request;
    }
    function launchPattern(n, element) {
      // The server carries mutes and tempo across the load, which during playback
      // happens at the next bar line, after this request has returned.
      const data={action:'pattern', value:n};
      if (prefs.keepMutes) data.keepMutes=true;
      if (prefs.keepTempo) data.keepTempo=true;
      return command(data, element);
    }
    const grids=[['quarter','¼ bar'],['half','½ bar'],['bar','1 bar'],['two','2 bars'],['four','4 bars']];
    // Re-time a queued launch when its boundary changes.
    // Send a queued launch again with a changed boundary or transition length.
    const retime=(kind,change,matches)=>{
      const queued=state&&state[kind+'Launch'];
      if (!queued || queued.followUp || !matches(queued)) return;
      const data={action:kind,value:queued.value,root:queued.root,chordType:queued.chordType,grid:queued.grid};
      if (queued.oneBar) Object.assign(data,{oneBar:true,length:prefs.transitionLengths[queued.source]});
      command(Object.assign(data,change)).catch(()=>{});
    };
    for (const kind of ['section','chord']) {
      const select=get('ws-'+kind+'-grid');
      for (const [value,label] of grids) select.add(new Option(label,value));
      select.value=prefs[kind+'Grid'];
      select.addEventListener('change',()=>{prefs[kind+'Grid']=select.value;save();retime(kind,{grid:select.value},()=>true);});
    }
    // Each transition column sets how long its first section plays before moving on.
    ONE_BAR.forEach((name,i)=>{
      const select=document.createElement('select');
      select.setAttribute('aria-label',name+': how long '+SECTIONS[i]+' plays');
      select.title='How long '+SECTIONS[i]+' plays (Whole: once through) before '+(i===5?'stopping':'moving on to '+SECTIONS[[1,2,1,2,1][i]]);
      select.add(new Option('Whole','whole'));
      for (const [value,label] of grids) select.add(new Option(label,value));
      select.value=prefs.transitionLengths[i];
      select.addEventListener('change',()=>{prefs.transitionLengths[i]=select.value;save();retime('section',{length:select.value},q=>q.oneBar&&q.source===i);});
      get('ws-transition-lengths').append(select);
    });
    for (const kind of ['section','chord']) get('ws-cancel-'+kind).addEventListener('click',()=>command({action:kind==='section'?'cancelSection':'cancelChord'}).catch(()=>{}));
    const oneBarButtons = ONE_BAR.map((name, i) => {
      const el = button(name, () => command({action:'section', value:i, grid:prefs.sectionGrid, oneBar:true, length:prefs.transitionLengths[i]}, el).catch(() => {}));
      el.title='Play '+SECTIONS[i]+' for the length set above, then '+(i===5?'stop':SECTIONS[[1,2,1,2,1][i]])+'.';
      el.setAttribute('aria-label',el.title);
      get('ws-one-bar').append(el); return el;
    });
    const sectionButtons = SECTIONS.map((name, i) => {
      const el = button(name, () => command({action:'section', value:i, grid:prefs.sectionGrid}, el).catch(() => {}));
      el.dataset.section = i; draggable(el, () => ({kind:'section', value:i})); get('ws-sections').append(el); return el;
    });
    get('ws-play').addEventListener('click', () => command({action:'play'}, get('ws-play')).catch(() => {}));
    get('ws-stop').addEventListener('click', () => command({action:'stop'}, get('ws-stop')).catch(() => {}));
    get('ws-tempo').addEventListener('change', () => {
      const el = get('ws-tempo');
      if (el.checkValidity()) command({action:'tempo', value:el.valueAsNumber}, el).catch(() => {});
    });
    get('ws-lock').checked = prefs.keepTempo;
    get('ws-lock').addEventListener('change', () => { prefs.keepTempo=get('ws-lock').checked; save(); });
    get('ws-keep-mutes').checked = prefs.keepMutes;
    get('ws-keep-mutes').addEventListener('change', () => { prefs.keepMutes=get('ws-keep-mutes').checked; save(); });
    let taps = [];
    get('ws-tap').addEventListener('click', () => {
      const now = performance.now();
      if (taps.length && now-taps[taps.length-1]>2500) taps=[];
      taps.push(now); taps=taps.slice(-5);
      if (taps.length<2) return;
      const bpm=Math.round(60000*(taps.length-1)/(now-taps[0]));
      if (bpm>=25&&bpm<=300) { get('ws-tempo').value=bpm; command({action:'tempo',value:bpm}).catch(() => {}); }
    });

    for (let i=0; i<8; i++) {
      const strip=document.createElement('div'); strip.className='track-strip';
      strip.innerHTML=`<h3>${TRACKS[i]}</h3><div class="track-voice">Phrase voice</div><div class="track-meter"><i></i></div><output>100</output><input class="track-volume" type="range" min="0" max="127" value="100" aria-label="${TRACKS[i]} volume"><div class="track-switches"><button type="button" class="track-mute" aria-pressed="false">Mute</button><button type="button" class="track-solo" aria-pressed="false">Solo</button></div><details class="track-pan"><summary>Pan</summary><input type="range" min="0" max="127" value="64" aria-label="${TRACKS[i]} pan"></details>`;
      const volume=strip.querySelector('.track-volume'), level=strip.querySelector('output'), mute=strip.querySelector('.track-mute'), solo=strip.querySelector('.track-solo'), pan=strip.querySelector('.track-pan input');
      volume.addEventListener('input', () => {level.value=volume.value;});
      volume.addEventListener('change', () => command({action:'volume',track:i,value:volume.valueAsNumber},volume).catch(() => {}));
      mute.addEventListener('click', () => command({action:'mute',track:i,value:state&&state.tracks[i].muted?0:1},mute).catch(() => {}));
      solo.addEventListener('click', () => command({action:'solo',track:i,value:state&&state.tracks[i].solo?0:1},solo).catch(() => {}));
      pan.addEventListener('change', () => command({action:'pan',track:i,value:pan.valueAsNumber},pan).catch(() => {}));
      trackElements.push({strip,volume,level,mute,solo,pan,voice:strip.querySelector('.track-voice')});
      get('ws-tracks').append(strip);
    }
    get('ws-clear-solos').addEventListener('click', () => {
      if (!state) return;
      for (let i=0;i<8;i++) if (state.tracks[i].solo) command({action:'solo',track:i,value:0}).catch(() => {});
    });
    function renderScenes() {
      get('ws-scenes').replaceChildren();
      prefs.scenes.forEach((scene,i) => {
        const el=button(scene.name, () => {
          if (storeScene && state) {
            scene.mask=state.tracks.reduce((mask,t,i) => mask|(t.muted?1<<i:0),0);
            storeScene=false; get('ws-store-scene').setAttribute('aria-pressed','false'); save(); renderScenes();
          } else command({action:'scene',value:scene.mask},el).catch(() => {});
        });
        el.title='Recall mute setup. Use Store mutes to replace this setup.';
        el.dataset.scene=i; get('ws-scenes').append(el);
      });
    }
    get('ws-store-scene').addEventListener('click', () => {storeScene=!storeScene;get('ws-store-scene').setAttribute('aria-pressed',String(storeScene)); message(storeScene?'Choose a scene to store the current track mutes.':'');});
    renderScenes();

    const rootButtons=ROOTS.map((name,i) => {
      const el=button(name, () => {selectedRoot=i;renderChordSelection();});
      el.setAttribute('aria-label', name+' chord root'); get('ws-roots').append(el); return el;
    });
    for (let i=0;i<TYPES.length;i++) get('ws-chord-type').add(new Option(TYPES[i],i));
    get('ws-chord-type').value=selectedType;
    get('ws-chord-type').addEventListener('change', () => {selectedType=+get('ws-chord-type').value;renderChordSelection();});
    function renderChordSelection() {
      rootButtons.forEach((el,i) => el.setAttribute('aria-pressed',String(i===selectedRoot)));
      get('ws-chord-apply').textContent='Queue '+chordName(selectedRoot,selectedType);
    }
    draggable(get('ws-chord-apply'), () => ({kind:'chord', chord:[selectedRoot, selectedType]}));
    get('ws-chord-apply').addEventListener('click', () => command({action:'chord',root:selectedRoot,chordType:selectedType,grid:prefs.chordGrid},get('ws-chord-apply')).catch(() => {}));
    get('ws-store-pad').addEventListener('click', () => {storePad=!storePad;get('ws-store-pad').setAttribute('aria-pressed',String(storePad));message(storePad?'Choose a pad to store '+chordName(selectedRoot,selectedType)+'.':'');});
    function renderPads() {
      get('ws-pads').replaceChildren();
      prefs.pads.forEach((chord,i) => {
        const el=button(chordName(...chord), () => {
          if (storePad) {
            prefs.pads[i]=[selectedRoot,selectedType];storePad=false;padsBeforeFill=null;get('ws-undo-fill').hidden=true;get('ws-store-pad').setAttribute('aria-pressed','false');save();renderPads();message('');
          } else {
            selectedRoot=chord[0];selectedType=chord[1];get('ws-chord-type').value=selectedType;renderChordSelection();
            command({action:'chord',root:chord[0],chordType:chord[1],grid:prefs.chordGrid},el).catch(() => {});
          }
        });
        el.dataset.pad=i; draggable(el, () => ({kind:'chord', chord:[...prefs.pads[i]]})); get('ws-pads').append(el);
      });
    }
    // Fill all eight pads from a key and scale, keeping the pads it replaced
    // for one undo.
    let padsBeforeFill = null;
    const fillKey=get('ws-fill-key'), fillScale=get('ws-fill-scale'), fillSevenths=get('ws-fill-sevenths');
    ROOTS.forEach((name,i) => fillKey.add(new Option(name,i)));
    for (const [value,[label]] of Object.entries(SCALES)) fillScale.add(new Option(label,value));
    fillKey.value=prefs.padFill.key; fillScale.value=prefs.padFill.scale; fillSevenths.value=prefs.padFill.sevenths?'7':'';
    const fillChoice=() => {prefs.padFill={key:+fillKey.value,scale:fillScale.value,sevenths:fillSevenths.value==='7'};save();};
    for (const el of [fillKey,fillScale,fillSevenths]) el.addEventListener('change',fillChoice);
    get('ws-fill-pads').title='Replace the eight pads with the chords of this key and scale, then its V7, or with eight chords a fifth apart starting on the key';
    get('ws-fill-pads').addEventListener('click', () => {
      fillChoice();
      padsBeforeFill=structuredClone(prefs.pads);
      prefs.pads=scaleChords(prefs.padFill.key,prefs.padFill.scale,prefs.padFill.sevenths);
      storePad=false;get('ws-store-pad').setAttribute('aria-pressed','false');
      save();renderPads();get('ws-undo-fill').hidden=false;
      message('Pads filled with '+ROOTS[prefs.padFill.key]+' '+SCALES[prefs.padFill.scale][0].toLowerCase()+'.');
    });
    get('ws-undo-fill').addEventListener('click', () => {
      if (!padsBeforeFill) return;
      prefs.pads=padsBeforeFill;padsBeforeFill=null;
      save();renderPads();get('ws-undo-fill').hidden=true;message('Pads restored.');
    });
    renderChordSelection();renderPads();renderSequence();

    function patternRow(pattern, setIndex) {
      const row=document.createElement('div'); row.className='pattern-row'; row.dataset.pattern=pattern.number;
      const launch=button(number(pattern.number)+'  '+pattern.name, () => launchPattern(pattern.number,launch).catch(() => {}));
      launch.className='pattern-launch'; row.append(launch);
      if (setIndex===undefined) {
        const favorite=button(prefs.favorites.includes(pattern.number)?'★':'☆', () => {
          prefs.favorites=prefs.favorites.includes(pattern.number)?prefs.favorites.filter(n=>n!==pattern.number):[...prefs.favorites,pattern.number];save();renderBrowser();
        });
        favorite.setAttribute('aria-label','Favorite '+pattern.name);favorite.setAttribute('aria-pressed',String(prefs.favorites.includes(pattern.number)));
        const add=button('+', () => {prefs.setlist.push(pattern.number);save();renderSetlist();});
        add.setAttribute('aria-label','Add '+pattern.name+' to setlist');row.append(favorite,add);
      } else {
        const up=button('↑', () => {if(setIndex>0){[prefs.setlist[setIndex-1],prefs.setlist[setIndex]]=[prefs.setlist[setIndex],prefs.setlist[setIndex-1]];save();renderSetlist();}});
        up.setAttribute('aria-label','Move '+pattern.name+' earlier');up.disabled=setIndex===0;
        const remove=button('×', () => {prefs.setlist.splice(setIndex,1);save();renderSetlist();});
        remove.setAttribute('aria-label','Remove '+pattern.name+' from setlist');row.append(up,remove);
      }
      return row;
    }
    function renderBrowser() {
      const query=get('ws-search').value.toLowerCase().trim();
      const list=patterns.filter(p => (!favoritesOnly||prefs.favorites.includes(p.number)) && (number(p.number)+' '+p.name).toLowerCase().includes(query));
      get('ws-patterns').replaceChildren(...list.map(p=>patternRow(p)));
      if (!list.length) get('ws-patterns').textContent=patterns.length?'No matching patterns.':'Connecting…';
      highlightPattern();
    }
    function renderSetlist() {
      get('ws-setlist').replaceChildren(...prefs.setlist.map((n,i)=>patternRow(patterns.find(p=>p.number===n)||{number:n,name:'Pattern '+n},i)));
      if (!prefs.setlist.length) get('ws-setlist').textContent='Add patterns with + to prepare a set.';
      highlightPattern();
    }
    function highlightPattern() {
      if (!state) return;
      for (const row of workspace.querySelectorAll('.pattern-row')) row.classList.toggle('current',!state.userStyle&&+row.dataset.pattern===state.style);
    }
    get('ws-search').addEventListener('input',renderBrowser);
    get('ws-favorites').addEventListener('click', () => {favoritesOnly=!favoritesOnly;get('ws-favorites').setAttribute('aria-pressed',String(favoritesOnly));renderBrowser();});
    get('ws-add-current').addEventListener('click', () => {if(state&&!state.userStyle){prefs.setlist.push(state.style);save();renderSetlist();}});

    let voiceMap=null;
    fetch('/soundfonts/GeneralUser-GS.voicemap.json').then(r=>r.ok?r.json():null).then(data=>{voiceMap=data;}).catch(()=>{});
    function renderVoices() {
      const sound=window.QYPanel&&window.QYPanel.sound;
      if (!sound||!voiceMap) return;
      const parts=Array.from({length:32},()=>({bank:0,lsb:0,program:0}));
      for (const entry of sound.parser.journal.values()) {
        if (entry.kind==='ch') {
          const part=parts[entry.part];
          if (entry.status>>4===12) part.program=entry.data[0];
          if (entry.status>>4===11 && entry.data[0]===0) part.bank=entry.data[1];
          if (entry.status>>4===11 && entry.data[0]===32) part.lsb=entry.data[1];
        } else if (entry.kind==='sx'&&entry.bytes[3]===8&&entry.bytes[4]<32) {
          const part=parts[entry.bytes[4]], field={1:'bank',2:'lsb',3:'program'}[entry.bytes[5]];
          if (field) part[field]=entry.bytes[6];
        }
      }
      trackElements.forEach((el,i) => {
        const part=parts[16+i];
        const voice=part.bank>=126?voiceMap.drums[part.bank+':'+part.program]:voiceMap.voices[part.bank+':'+part.lsb+':'+part.program];
        el.voice.textContent=voice?voice.n:'Program '+(part.program+1);
        el.strip.querySelector('.track-meter i').style.transform='scaleX('+(performance.now()-noteTimes[16+i]<220 ? 1 : 0)+')';
      });
    }
    function render(next) {
      state=next;
      renderSequencePosition();
      if (next.patterns) {patterns=next.patterns;renderBrowser();renderSetlist();}
      if (!next.queued) {lastSection=next.section;lastPattern=next;}
      const current=next.queued&&lastPattern?lastPattern:next;
      get('ws-number').textContent=next.patternMode?(current.userStyle?'U':'')+number(current.style):'—';
      get('ws-name').textContent=next.patternMode?(current.name||'Untitled'):'Choose a pattern';
      get('ws-position').textContent=(next.playing?'Playing':'Stopped')+' · '+(SECTIONS[lastSection]||'Pattern')+(next.playing&&next.beatsPerBar?' · Bar '+next.bar+' · Beat '+next.beat+'/'+next.beatsPerBar:'');
      const sectionLaunch=next.sectionLaunch;
      const launchName=sectionLaunch&&(sectionLaunch.followUp?(sectionLaunch.value===-1?'Stop':SECTIONS[sectionLaunch.value]):sectionLaunch.oneBar?ONE_BAR[sectionLaunch.source]:SECTIONS[sectionLaunch.value]);
      get('ws-transition').textContent=sectionLaunch?(launchName+' · in '+sectionLaunch.beats.toFixed(1)+' beats'):(next.queued?'Next bar → '+(SECTIONS[next.section]||'section'):'');
      get('ws-cancel-section').hidden=!sectionLaunch;
      oneBarButtons.forEach((el,i) => {
        el.classList.toggle('queued',Boolean(sectionLaunch&&sectionLaunch.oneBar&&sectionLaunch.source===i&&!sectionLaunch.followUp));
        el.setAttribute('aria-pressed',String(Boolean(sectionLaunch&&sectionLaunch.oneBar&&sectionLaunch.source===i&&sectionLaunch.followUp)));
      });
      sectionButtons.forEach((el,i) => {
        el.setAttribute('aria-pressed',String(!next.queued&&i===next.section));
        el.classList.toggle('queued',sectionLaunch?i===sectionLaunch.value:next.queued&&i===next.section);
      });
      get('ws-chord-pending').textContent=next.chordLaunch?(chordName(next.chordLaunch.root,next.chordLaunch.chordType)+' · in '+next.chordLaunch.beats.toFixed(1)+' beats'):'';
      get('ws-cancel-chord').hidden=!next.chordLaunch;
      get('ws-play').setAttribute('aria-pressed',String(next.playing));
      if (document.activeElement!==get('ws-tempo')) get('ws-tempo').value=Math.round(next.tempo);
      get('ws-current-chord').textContent=next.chordType<27?chordName(next.root,next.chordType):'—';
      trackElements.forEach((el,i) => {
        const track=next.tracks[i];
        el.mute.setAttribute('aria-pressed',String(track.muted));el.solo.setAttribute('aria-pressed',String(track.solo));
        el.strip.classList.toggle('muted',track.muted);
        if (document.activeElement!==el.volume) {el.volume.value=track.volume;el.level.value=track.volume;}
        if (document.activeElement!==el.pan) el.pan.value=track.pan;
      });
      highlightPattern();renderVoices();
      if (next.error) message('Emulator stopped: '+next.error);
    }
    async function poll() {
      if (fetching) return;
      fetching=true;
      try {
        const response=await fetch('/performance'+(patterns.length?'':'?catalog=1'),{cache:'no-store'});
        if (!response.ok) throw new Error('Cannot read performance state.');
        render(await response.json());
      } catch(error) {message(error.message);} finally {fetching=false;}
    }
    poll();setInterval(poll,200);
  }
  if (document.body.dataset.panelReady) initialize();
  else document.addEventListener('qyo:panel-ready',initialize,{once:true});
})();
