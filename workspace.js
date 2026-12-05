// Copyright (C) 2026 Andrew Baker.
// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.

(() => {
  // Move the existing controls between layouts. Their listeners, audio engine,
  // live display and file transfers keep running throughout the switch.
  function initialize() {
    const root = document.documentElement;
    const classic = document.querySelector('main');
    const header = document.createElement('header');
    header.className = 'view-header';
    header.innerHTML = `
      <span class="workspace-title">QYΩ <span>Sequencer</span></span>
      <nav aria-label="Interface">
        <button type="button" data-view="workspace" aria-pressed="false">Workspace</button>
        <button type="button" data-view="classic" aria-pressed="false">Original panel</button>
      </nav>`;
    // Let keyboard activation operate the view buttons without also sending
    // Play or Enter to the emulated panel.
    for (const type of ['keydown', 'keyup']) {
      header.addEventListener(type, event => {
        if (event.code === 'Space' || event.code === 'Enter') event.stopPropagation();
      });
    }
    const workspace = document.createElement('main');
    workspace.id = 'workspace';
    workspace.hidden = true;
    workspace.innerHTML = `
      <section class="workspace-transport" aria-label="Transport">
        <div class="workspace-controls" id="ws-transport"></div>
        <div class="workspace-controls" id="ws-modes"></div>
      </section>
      <div class="workspace-columns">
        <section class="workspace-display" aria-label="Sequencer display">
          <div id="ws-screen"></div>
          <div id="ws-functions" aria-label="Display function keys"></div>
        </section>
        <section class="workspace-navigation" aria-labelledby="ws-navigation-title">
          <h2 id="ws-navigation-title">Navigate & edit</h2>
          <div class="workspace-controls" id="ws-pages"></div>
          <div class="workspace-arrows" id="ws-arrows"></div>
          <div class="workspace-controls" id="ws-values"></div>
          <div class="workspace-controls" id="ws-confirm"></div>
        </section>
        <section class="workspace-audio" aria-labelledby="ws-audio-title">
          <h2 id="ws-audio-title">Audio & device</h2>
          <div id="ws-audio"></div>
        </section>
      </div>
      <section class="workspace-keyboard" aria-labelledby="ws-keyboard-title">
        <div class="workspace-keyboard-heading">
          <h2 id="ws-keyboard-title">Keyboard & chords</h2>
          <div class="workspace-controls" id="ws-octaves"></div>
        </div>
        <div id="ws-sections" aria-label="Section key labels"></div>
        <div id="ws-keyboard"></div>
      </section>`;
    document.body.insertBefore(header, classic);
    document.body.insertBefore(workspace, classic);

    const moves = [];
    const labels = [];
    function move(element, target) {
      const marker = document.createComment('original control position');
      element.before(marker);
      moves.push({ element, marker, target: document.getElementById(target) });
    }
    function controls(target, names) {
      for (const [name, label] of names) {
        const element = document.querySelector(`[data-key="${name}"]`);
        if (!element) continue;
        const original = Array.from(element.childNodes);
        const caption = document.createElement('span');
        caption.textContent = label;
        labels.push({ element, original, caption });
        element.setAttribute('aria-label', ['UP', 'DOWN', 'LEFT', 'RIGHT'].includes(name) ? name.toLowerCase() : label);
        move(element, target);
      }
    }
    controls('ws-transport', [['TOP', 'Return to start'], ['STOP', 'Stop'], ['PLAY', 'Play'], ['REC', 'Record'], ['BWD', 'Rewind'], ['FWD', 'Forward']]);
    controls('ws-modes', [['PATTERN', 'Pattern'], ['SONG', 'Song']]);
    controls('ws-functions', [['F1', 'F1'], ['F2', 'F2'], ['F3', 'F3'], ['F4', 'F4']]);
    controls('ws-pages', [['PARAM', 'Parameters'], ['MENU', 'Menu'], ['CARD', 'Card'], ['AMP', 'Amp simulator']]);
    controls('ws-arrows', [['UP', '↑'], ['LEFT', '←'], ['DOWN', '↓'], ['RIGHT', '→']]);
    controls('ws-values', [['DEC/NO', '− Decrease / No'], ['INC/YES', '+ Increase / Yes']]);
    controls('ws-confirm', [['SHIFT', 'Shift'], ['EXIT', 'Exit'], ['ENTER', 'Enter']]);
    controls('ws-octaves', [['OCT DOWN', 'Octave −'], ['OCT UP', 'Octave +']]);
    move(document.getElementById('lcdwrap'), 'ws-screen');
    move(document.getElementById('piano'), 'ws-keyboard');
    move(document.getElementById('soundtab'), 'ws-audio');

    const sections = ['Intro', 'Main A', 'Main B', 'Fill AB', 'Fill BA', 'Ending', 'Blank'];
    const notes = ['E2', 'F2', 'Gb2', 'G2', 'Ab2', 'A2', 'Bb2', 'B2', 'C3', 'Db3', 'D3', 'Eb3', 'E3', 'F3', 'Gb3', 'G3', 'Ab3', 'A3', 'Bb3', 'B3', 'C4', 'Db4', 'D4', 'Eb4', 'E4'];
    let white = 0;
    for (const note of notes) {
      const key = document.querySelector(`[data-key="k:${note}"]`);
      if (!key) continue;
      const black = note.includes('b');
      key.style.setProperty('--key-left', `${(black ? white - 0.35 : white) / 15 * 100}%`);
      key.style.setProperty('--key-width', `${(black ? 0.7 : 1) / 15 * 100}%`);
      key.setAttribute('aria-label', note);
      if (!black) white++;
    }
    for (const section of sections) {
      const label = document.createElement('span');
      label.textContent = section;
      document.getElementById('ws-sections').append(label);
    }

    const views = header.querySelectorAll('[data-view]');
    function selectView(view) {
      const modern = view === 'workspace';
      for (const { element, marker, target } of moves) {
        if (modern) target.append(element);
        else marker.after(element);
      }
      for (const { element, original, caption } of labels) {
        if (modern) {
          element.replaceChildren(caption);
          const shortcut = original.find(node => node.nodeType === 1 && node.classList.contains('kb'));
          if (shortcut) element.append(shortcut);
        } else element.replaceChildren(...original);
      }
      root.dataset.view = view;
      workspace.hidden = !modern;
      for (const button of views) button.setAttribute('aria-pressed', String(button.dataset.view === view));
      const url = new URL(location.href);
      url.searchParams.set('view', view);
      history.replaceState(null, '', url);
    }
    for (const button of views) button.addEventListener('click', () => selectView(button.dataset.view));
    const query = new URLSearchParams(location.search);
    selectView(query.get('view') === 'classic' || query.has('ad') ? 'classic' : 'workspace');
  }
  if (document.body.dataset.panelReady) initialize();
  else document.addEventListener('qyo:panel-ready', initialize, { once: true });
})();
