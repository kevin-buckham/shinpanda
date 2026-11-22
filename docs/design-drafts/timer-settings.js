// Optional local desk controls, shared by the offline prototypes.
globalThis.DraftTimerSettings = (() => {
  const controls = new WeakMap();
  const lastHost = new WeakMap();
  let editor = null;

  function duration(value) {
    const match = /^(\d+)(?::([0-5]\d))?$/.exec(value.trim());
    if (!match) return null;
    const seconds = Number(match[1]) * 60 + Number(match[2] || 0);
    return Number.isSafeInteger(seconds) && seconds > 0 ? seconds : null;
  }

  function button(text, action) {
    const item = document.createElement('button');
    item.type = 'button';
    item.textContent = text;
    item.onclick = action;
    return item;
  }

  function closeEditor(changed) {
    const {dialog, host, action, clock} = editor;
    const ui = controls.get(host);
    editor = null;
    dialog.close();
    dialog.remove();
    if (changed) ui.options.onChange();
    const target = host.isConnected ? host : lastHost.get(clock);
    if (target?.isConnected && controls.get(target)?.options.clock === clock) {
      const current = controls.get(target);
      (current[action].hidden || current[action].disabled ? current.settings : current[action]).focus();
    }
  }

  function open(host, action) {
    const {clock, canEncho} = controls.get(host).options;
    if (editor || (action === 'encho' && (clock.running() || !canEncho()))) return;
    const dialog = document.createElement('dialog');
    dialog.className = 'ts-dialog';
    dialog.setAttribute('aria-labelledby', 'ts-title');
    const preparing = action === 'encho';
    const heading = preparing ? 'Prepare encho ' + (clock.enchoNumber + 1) + '?' : 'Division timers';
    const body = preparing
      ? '<p id="ts-description"></p>'
      : '<label class="ts-division">Division<select name="division"></select></label><p>Enter minutes or minutes:seconds (for example, 2 or 2:30).</p>' +
        '<div class="ts-fields"><label>Regulation<input name="regulation" type="text" list="ts-durations" required autocomplete="off"></label>' +
        '<label>Encho<input name="encho" type="text" list="ts-durations" required autocomplete="off"></label></div>' +
        '<datalist id="ts-durations"><option value="1:00"><option value="2:00"><option value="3:00"></datalist>' +
        '<p id="ts-description"></p>';
    dialog.innerHTML = '<form><h2 id="ts-title"></h2>' + body +
      '<p class="ts-error" role="alert"></p><div class="ts-actions"><button type="button" class="ts-cancel">Cancel</button>' +
      '<button type="submit"></button></div></form>';
    const form = dialog.querySelector('form'), cancel = dialog.querySelector('.ts-cancel');
    dialog.querySelector('#ts-title').textContent = heading;
    dialog.querySelector('button[type=submit]').textContent = preparing ? 'Confirm encho' : 'Save durations';
    const description = dialog.querySelector('#ts-description');
    const divisions = DraftScoring.divisions || [];
    let division, applyToBout, original;
    function showDivision() {
      division = clock.division && (divisions.find(d => d.id === form.elements.division.value) || clock.division);
      applyToBout = (!division || division === clock.division) && !clock.running();
      const source = applyToBout ? clock : division || clock;
      original = [source.regulationSeconds, source.enchoSeconds];
      form.elements.regulation.value = DraftScoring.formatTime(original[0]);
      form.elements.encho.value = DraftScoring.formatTime(original[1]);
      for (const input of [form.elements.regulation, form.elements.encho]) input.setCustomValidity('');
      const scope = division ? 'future bouts of ' + division.label : '';
      if (applyToBout) {
        description.textContent = 'Changed durations apply to this bout' + (scope ? ' and ' + scope : '') + '. Elapsed time is kept.';
        if (division && (division.regulationSeconds !== original[0] || division.enchoSeconds !== original[1])) {
          description.textContent += ' Current division defaults: regulation ' + DraftScoring.formatTime(division.regulationSeconds) + ', encho ' + DraftScoring.formatTime(division.enchoSeconds) + '.';
        }
      } else {
        description.textContent = division ? 'Changes apply to ' + scope + ' only.' : 'Stop this clock to change its durations.';
        if (division === clock.division && clock.running()) {
          description.textContent += ' This bout uses ' + DraftScoring.formatTime(clock.regulationSeconds) +
            ' for regulation and ' + DraftScoring.formatTime(clock.enchoSeconds) + ' for encho.';
        }
      }
    }
    if (preparing) {
      description.textContent = 'Set the clock to ' + DraftScoring.formatTime(clock.enchoSeconds) + ' for encho. Press Start when the shushin resumes the bout.';
    } else {
      const select = form.elements.division;
      for (const item of divisions) {
        const option = document.createElement('option');
        option.value = item.id;
        option.textContent = item.label;
        select.append(option);
      }
      select.parentNode.hidden = !clock.division;
      select.value = clock.division?.id || '';
      select.onchange = showDivision;
      showDivision();
    }
    editor = {host, clock, action, dialog};
    cancel.onclick = () => closeEditor(false);
    dialog.oncancel = event => {event.preventDefault(); closeEditor(false)};
    dialog.onkeydown = event => event.stopPropagation();
    form.oninput = event => event.target.setCustomValidity('');
    form.onsubmit = event => {
      event.preventDefault();
      const currentHost = editor.host;
      const options = controls.get(currentHost).options;
      if (!currentHost.isConnected || options.clock !== clock || (clock.running() && (preparing || applyToBout)) || (preparing && !options.canEncho())) {
        dialog.querySelector('.ts-error').textContent = 'The bout or timer changed. Close these settings and check the clock.';
        return;
      }
      if (preparing) {
        if (clock.prepareEncho(options.markCount()) === false) {
          dialog.querySelector('.ts-error').textContent = 'Check the bout and timer before preparing encho.';
          return;
        }
      } else {
        const values = [];
        for (const input of [form.elements.regulation, form.elements.encho]) {
          const seconds = duration(input.value);
          if (seconds === null) {
            input.setCustomValidity('Enter a positive duration, such as 2 or 2:30.');
            input.reportValidity();
            return;
          }
          values.push(seconds);
        }
        const changed = values.map((seconds, index) => seconds !== original[index]);
        if (!changed.some(Boolean)) {closeEditor(false); return}
        function update(target) {
          return target.configure(changed[0] ? values[0] : target.regulationSeconds,
            changed[1] ? values[1] : target.enchoSeconds);
        }
        if ((applyToBout && update(clock) === false) || (division && update(division) === false)) {
          dialog.querySelector('.ts-error').textContent = 'Check the clock and the two durations before saving.';
          return;
        }
      }
      closeEditor(true);
    };
    document.body.append(dialog);
    dialog.showModal();
    (preparing ? cancel : form.elements.regulation).focus();
  }

  function attach(host, options) {
    if (!host) return;
    let ui = controls.get(host);
    if (!ui) {
      ui = {settings:button('Division timers', () => open(host, 'settings')),
        encho:button('Prepare encho', () => open(host, 'encho'))};
      controls.set(host, ui);
      host.classList.add('ts-controls');
    }
    ui.options = options;
    if (ui.settings.parentNode !== host) host.replaceChildren(ui.settings, ui.encho);
    lastHost.set(options.clock, host);
    const running = options.clock.running();
    ui.settings.disabled = running && !options.clock.division;
    ui.settings.title = running ? 'Edit division defaults for future bouts.' : '';
    ui.encho.hidden = !options.canEncho();
    ui.encho.disabled = running;
    if (editor && !editor.host.isConnected && editor.clock === options.clock) editor.host = host;
  }

  return {attach};
})();
