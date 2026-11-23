// Browser-only scoring for the discussion draft. Each ticket has an independent storage key.
globalThis.WhiteboardDesk = (() => {
  const session = new URLSearchParams(location.search).get('from') === 'practice' ? 'practice' : 'example';
  const oldPrefix = 'shinpanda.whiteboard.desk.v1.';
  const prefix = 'shinpanda.whiteboard.desk.v2.' + session + '.';
  function legacyId(id) {
    try { return JSON.parse(id)[0] === 'shinpanda.whiteboard.v1.' + session; } catch { return false; }
  }
  const memory = new Map();
  const sides = ['red', 'white'];
  const targets = {men:'Men', kote:'Kote', do:'Do', tsuki:'Tsuki', hansoku:'Hansoku'};
  let dialog, ticket, timer, interval, form, correcting, storageFailed;
  const esc = value => String(value).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const cap = s => s[0].toUpperCase() + s.slice(1);

  function load(id) {
    if (!storageFailed || !memory.has(id)) {
      try {
        const saved = localStorage.getItem(prefix + id) || (legacyId(id) && localStorage.getItem(oldPrefix + id));
        if (saved) return JSON.parse(saved);
      } catch { /* Keep this view usable when storage is disabled. */ }
    }
    return memory.get(id);
  }
  function save() {
    memory.set(ticket.id, ticket);
    try { localStorage.setItem(prefix + ticket.id, JSON.stringify(ticket)); }
    catch { storageFailed = true; }
    window.dispatchEvent(new CustomEvent('whiteboard-deskchange',{detail:summary(ticket)}));
  }
  function totals(b) {
    const score = DraftScoring.scoreline(b.marks, globalThis.DraftCircleRule?.value());
    return {...score, ...Object.fromEntries(sides.map(side => [side+'Points',score.points.filter(p => p.side === side).length]))};
  }
  function summary(b) {
    const {redPoints, whitePoints} = totals(b);
    return {id:b.id, red:b.red, white:b.white, quick:b.quick, session, editing:Boolean(b.editing), history:b.results.map(r => ({...r})), redPoints, whitePoints, winner:null, ...b.results.at(-1)};
  }
  function result(id) {
    const b = load(String(id));
    return b?.results.length ? summary(b) : null;
  }
  function list() {
    const ids = new Set(memory.keys());
    try { for (const key of Object.keys(localStorage)) {
      if (key.startsWith(prefix)) ids.add(key.slice(prefix.length));
      else if (key.startsWith(oldPrefix) && legacyId(key.slice(oldPrefix.length))) ids.add(key.slice(oldPrefix.length));
    } } catch { storageFailed = true; }
    return [...ids].map(load).filter(Boolean).map(summary);
  }
  function mount() {
    if (!dialog) {
      dialog = document.createElement('dialog');
      dialog.className = 'wb-desk';
      dialog.setAttribute('aria-labelledby','wb-desk-title');
      document.body.append(dialog);
      dialog.addEventListener('click',click);
      dialog.addEventListener('submit',submit);
      dialog.addEventListener('close',() => { if (!dialog.open) clearInterval(interval); });
    }
    clearInterval(interval);
    if (!dialog.open) dialog.showModal();
    form = '';
  }
  function begin(b) {
    ticket = b;
    correcting = Boolean(b.editing);
    const elapsed = Math.max(0, b.seconds*1000 - b.remainingMs);
    const restoredAt = b.startedAt ?? Date.now();
    let restoring = true;
    timer = DraftScoring.clock(b.seconds, () => restoring ? 0 : elapsed + Math.max(0,Date.now() - restoredAt));
    if (elapsed || b.startedAt != null) {
      timer.start();
      restoring = false;
      if (b.startedAt == null) timer.stop();
    }
    restoring = false;
    if ((!b.results.length || correcting) && DraftScoring.atPointLimit(b.marks)) { clockStop(); form = 'result'; }
    save();
    render();
    interval = setInterval(clockDisplay,250);
  }
  function open({id, red, white, minutes = 3, allowDraw = true}) {
    mount();
    const seconds = Math.max(1,Math.round(Number(minutes)*60) || 180);
    const b = load(String(id)) || {id:String(id),red:String(red),white:String(white),quick:false,seconds,remainingMs:seconds*1000,startedAt:null,marks:[],results:[]};
    b.allowDraw = allowDraw;
    begin(b);
  }
  function resume(id) {
    const saved = load(String(id));
    if (saved) { mount(); begin(saved); }
  }
  let quickMinutes = 2;
  function quick(minutes = 2) {
    quickMinutes = minutes;
    mount();
    ticket = null;
    const previous = list().filter(b => b.quick);
    dialog.innerHTML = header('At the table') + '<form data-form="quick"><div class="wb-sides">'+sides.map(side =>
      '<label>'+cap(side)+' competitor<input required maxlength="100" name="'+side+'"></label>').join('')+
      '</div><button class="wb-primary">Open scorecard</button></form>'+
      (previous.length ? '<h3>Earlier quick bouts</h3>'+previous.reverse().map(b => '<button data-resume="'+esc(b.id)+'">'+esc(b.red)+' / '+esc(b.white)+(b.winner?' · Confirmed':' · In progress')+'</button>').join('') : '');
    dialog.querySelector('input').focus();
  }
  function header(title) {
    return '<header><h2 id="wb-desk-title">'+title+'</h2><button type="button" data-act="close" aria-label="Close scorecard">Close</button></header>';
  }
  function clockDisplay() {
    const clock = dialog.querySelector('[data-clock]');
    if (!clock) return;
    clock.textContent = DraftScoring.formatTime(timer.remaining());
    const button = dialog.querySelector('[data-act="clock"]');
    button.textContent = timer.running() ? 'Pause timer' : timer.remaining() ? 'Start timer' : 'Time expired';
    button.disabled = !timer.remaining();
    DraftScoring.paintClock(clock.parentElement,timer);
  }
  function clockStop() {
    const now = Date.now();
    if (ticket.startedAt != null) ticket.remainingMs = Math.max(0,ticket.remainingMs - Math.max(0,now-ticket.startedAt));
    timer.stop();
    ticket.startedAt = null;
  }
  function initials() {
    return '<label>Your initials<input name="initials" required maxlength="8" pattern="[\\p{L}]{1,8}" autocomplete="off" title="Enter one to eight letters"></label>';
  }
  function render() {
    const score = totals(ticket);
    const locked = ticket.results.length && !correcting;
    const atLimit = DraftScoring.atPointLimit(ticket.marks);
    const last = ticket.results.at(-1);
    const outcome = winner => winner === 'draw' ? 'Draw' : ticket[winner]+' wins';
    dialog.innerHTML = header('At the table')+'<div class="wb-sides">'+sides.map(side => {
      const marks = score.points.filter(p => p.side === side).map(p => '<span class="wb-mark '+(p.first?'wb-circle':'')+'">'+DraftScoring.symbol(p.type,false)+'</span>').join(' ');
      return '<section class="wb-'+side+'"><small>'+cap(side)+'</small><h3>'+esc(ticket[side])+'</h3><div class="wb-tally"><strong>'+score[side+'Points']+'</strong> '+marks+(score.hansoku[side]?' △':'')+'</div>'+
        (locked || atLimit?'':'<div class="wb-targets">'+Object.entries(targets).map(([type,label]) => '<button aria-label="'+cap(side)+' '+label+'" data-side="'+side+'" data-type="'+type+'">'+label+'</button>').join('')+'</div>')+'</section>';
    }).join('')+'</div>'+
    (locked ? '<p><strong>'+esc(outcome(last.winner))+'</strong> · Confirmed by '+esc(last.initials)+'</p><button data-act="correct">Correct scorecard</button>' :
      '<div class="wb-clock"><strong data-clock></strong><button data-act="clock"></button><button data-act="ask-reset">Reset timer…</button><button data-act="result" class="wb-primary">Record result</button></div>')+
    (atLimit && !locked ? '<p class="wb-limit">Two points reached. Confirm the result or undo a mark. <button data-act="extra">Record an exceptional mark</button></p>' : '')+
    '<div data-editor></div>'+
    (ticket.marks.length?'<h3>Score history</h3><ol>'+ticket.marks.map((m,i) => '<li>'+cap(m.side)+' · '+targets[m.type]+(m.override?' · Exception by '+esc(m.override.by)+' · '+esc(m.override.reason):'')+(m.voided?' · '+esc(m.reason)+' by '+esc(m.by):locked?'':' <button data-undo="'+i+'">Undo / '+(m.type==='hansoku'?'withdraw penalty':'Torikeshi')+'</button>')+'</li>').join('')+'</ol>':'')+
    (ticket.results.length ? '<details'+(ticket.results.length > 1?' open':'')+'><summary>Result history ('+ticket.results.length+')</summary><ol>'+ticket.results.map(r => '<li>'+esc(outcome(r.winner))+' · '+r.redPoints+'–'+r.whitePoints+' · '+esc(r.initials)+(r.reason?' · '+esc(r.reason):'')+'</li>').join('')+'</ol></details>' : '')+
    (storageFailed?'<p role="status">Browser storage is unavailable. This scorecard is held in this tab.</p>':'');
    clockDisplay();
    const editor = dialog.querySelector('[data-editor]');
    if (form === 'result') {
      editor.innerHTML = '<form data-form="result"><label>Result<select name="winner" required><option value="">Choose result</option>'+sides.map(side => '<option value="'+side+'">'+esc(outcome(side))+'</option>').join('')+(ticket.allowDraw?'<option value="draw">Draw</option>':'')+'</select></label>'+initials()+'<button class="wb-primary">Confirm result</button><button type="button" data-act="cancel">Cancel</button></form>';
      editor.querySelector('select').value = DraftScoring.suggestedResult(score.redPoints,score.whitePoints,'red','white') || (ticket.allowDraw ? 'draw' : '');
      const winner = editor.querySelector('select');
      const suggested = winner.value;
      const reason = document.createElement('label');
      reason.textContent = 'Reason for exceptional result';
      const input = document.createElement('input');
      input.name = 'reason';
      input.maxLength = 140;
      reason.append(input);
      winner.closest('label').after(reason);
      function updateReason() {
        const exceptional = Boolean(suggested && winner.value && winner.value !== suggested);
        reason.hidden = !exceptional;
        input.required = exceptional;
      }
      winner.addEventListener('change',updateReason);
      updateReason();
    } else if (form === 'reset') {
      editor.innerHTML = '<p>Restore the full bout time and leave the clock stopped?</p><button data-act="reset">Confirm timer reset</button> <button data-act="cancel">Keep time</button>';
    } else if (form === 'extra') {
      editor.innerHTML = '<form data-form="extra"><label>Side<select name="side">'+sides.map(s => '<option value="'+s+'">'+cap(s)+' · '+esc(ticket[s])+'</option>').join('')+'</select></label><label>Mark<select name="type">'+Object.entries(targets).map(([k,v]) => '<option value="'+k+'">'+v+'</option>').join('')+'</select></label><label>Reason for exceptional mark<input required maxlength="140" name="reason"></label>'+initials()+'<button class="wb-primary">Record mark</button><button type="button" data-act="cancel">Cancel</button></form>';
    } else if (Number.isInteger(form)) {
      editor.innerHTML = '<form data-form="undo"><strong>Undo '+cap(ticket.marks[form].side)+' '+targets[ticket.marks[form].type]+'</strong><label>Reason<select name="reason"><option>Mistaken entry</option><option>'+(ticket.marks[form].type==='hansoku'?'Withdrawn penalty':'Torikeshi (referee wave-off)')+'</option></select></label>'+initials()+'<button class="wb-primary">Confirm undo</button><button type="button" data-act="cancel">Cancel</button></form>';
    }
    editor.querySelector('select')?.focus();
  }
  function click(e) {
    const btn = e.target.closest('button');
    if (!btn) return;
    const {act,side,type,undo} = btn.dataset;
    if (btn.dataset.resume) { resume(btn.dataset.resume); return; }
    if (act === 'close') { dialog.close(); return; }
    if (!ticket) return;
    if (side) {
      if (DraftScoring.atPointLimit(ticket.marks)) return;
      ticket.marks.push({side,type});
      form = '';
      if (DraftScoring.atPointLimit(ticket.marks)) { clockStop(); form = 'result'; }
    }
    else if (act === 'extra') form = 'extra';
    else if (undo !== undefined) form = Number(undo);
    else if (act === 'cancel') form = '';
    else if (act === 'correct') { correcting = true; ticket.editing = true; }
    else if (act === 'result') { clockStop(); form = 'result'; }
    else if (act === 'ask-reset') form = 'reset';
    else if (act === 'reset' && form === 'reset') {
      clockStop();
      ticket.remainingMs = ticket.seconds * 1000;
      timer = DraftScoring.clock(ticket.seconds);
      form = '';
    }
    else if (act === 'clock') {
      if (timer.running()) clockStop();
      else { timer.start(); ticket.startedAt = Date.now(); }
    } else return;
    save();
    render();
  }
  function submit(e) {
    e.preventDefault();
    const fields = new FormData(e.target);
    const get = key => String(fields.get(key) || '').trim();
    const action = e.target.dataset.form;
    if (action !== 'quick' && !/^\p{L}{1,8}$/u.test(get('initials'))) { e.target.elements.initials.focus(); return; }
    if (e.target.elements.reason?.required && !get('reason')) { e.target.elements.reason.focus(); return; }
    if (action === 'quick') {
      for (const side of sides) {
        if (!get(side)) { e.target.elements[side].focus(); return; }
      }
      open({id:'quick-'+crypto.randomUUID(), red:get('red'), white:get('white'), minutes:quickMinutes});
      ticket.quick = true;
    } else if (action === 'extra') {
      ticket.marks.push({side:get('side'),type:get('type'),override:{by:get('initials'),reason:get('reason')}});
      clockStop();
    } else if (action === 'undo') {
      Object.assign(ticket.marks[form],{voided:true,reason:get('reason'),by:get('initials')});
    } else {
      clockStop();
      const {redPoints,whitePoints} = totals(ticket);
      ticket.results.push({winner:get('winner'),redPoints,whitePoints,initials:get('initials'),reason:e.target.elements.reason?.required ? get('reason') : ''});
      ticket.editing = correcting = false;
    }
    form = action === 'extra' ? 'result' : '';
    save();
    render();
    if (e.target.dataset.form === 'result') window.dispatchEvent(new CustomEvent('whiteboard-result',{detail:summary(ticket)}));
  }
  return {open,resume,quick,result,list,storageAvailable:() => !storageFailed};
})();
