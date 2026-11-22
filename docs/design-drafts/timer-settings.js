// Optional local desk controls, shared by the offline prototypes.
globalThis.DraftTimerSettings = (() => {
  const controls = new WeakMap();
  const lastHost = {};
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
    const current = controls.get(lastHost[action]);
    const trigger = current?.options.clock === clock && current?.trigger;
    (trigger && !trigger.hidden && !trigger.disabled ? trigger : controls.get(lastHost.settings)?.trigger)?.focus();
  }

  function describeTiming(source) {
    const format = DraftScoring.formatTime;
    const encho = source.enchoPolicy === 'single' ? 'one encho period of ' : 'unlimited encho periods of ';
    return format(source.regulationSeconds) + ' regulation and ' + encho + format(source.enchoSeconds);
  }

  function unfinishedEncho(clock) {
    return clock.enchoNumber > 0 && clock.remaining() > 0;
  }

  function extraPeriod(clock) {
    return clock.enchoPolicy === 'single' && clock.enchoNumber >= 1;
  }

  function open(host, action) {
    const {clock, canEncho, defaultDivision} = controls.get(host).options;
    if (editor || (action === 'encho' && (clock.running() || !canEncho()))) return;
    const dialog = document.createElement('dialog');
    dialog.className = 'ts-dialog';
    dialog.setAttribute('aria-labelledby', 'ts-title');
    const preparing = action === 'encho';
    const extra = preparing && extraPeriod(clock);
    const early = preparing && unfinishedEncho(clock);
    const heading = early ? 'Record a referee-called period?' : extra ? 'Prepare an extra encho period?' : preparing ? 'Prepare encho ' + (clock.enchoNumber + 1) + '?' : 'Timer setup';
    const body = preparing
      ? '<p id="ts-description"></p>'
      : '<label class="ts-division">Division<select name="division"></select></label><p>Enter minutes or minutes:seconds (for example, 2 or 2:30).</p>' +
        '<label>Encho format<select name="enchoPolicy"><option value="single">One period</option><option value="unlimited">Unlimited periods</option></select></label>' +
        '<div class="ts-fields"><label>Regulation<input name="regulation" type="text" list="ts-durations" required autocomplete="off"></label>' +
        '<label>Encho period<input name="encho" type="text" list="ts-durations" required autocomplete="off"></label></div>' +
        '<datalist id="ts-durations"><option value="1:00"><option value="2:00"><option value="3:00"></datalist>' +
        '<p id="ts-description"></p>';
    dialog.innerHTML = '<form><h2 id="ts-title"></h2>' + body +
      '<p class="ts-error" role="alert"></p><div class="ts-actions"><button type="button" class="ts-cancel">Cancel</button>' +
      '<button type="submit"></button></div></form>';
    const form = dialog.querySelector('form'), cancel = dialog.querySelector('.ts-cancel');
    dialog.querySelector('#ts-title').textContent = heading;
    dialog.querySelector('button[type=submit]').textContent = early ? 'Confirm referee-called period' : extra ? 'Confirm extra period' : preparing ? 'Confirm encho' : 'Save settings';
    const description = dialog.querySelector('#ts-description');
    const divisions = DraftScoring.divisions || [];
    let division, applyToBout, original;
    function showDivision() {
      division = divisions.find(d => d.id === form.elements.division.value);
      applyToBout = clock && division === clock.division && !clock.running();
      const source = applyToBout ? clock : division || clock;
      original = [source.regulationSeconds, source.enchoSeconds, source.enchoPolicy];
      form.elements.enchoPolicy.value = source.enchoPolicy;
      form.elements.regulation.value = DraftScoring.formatTime(original[0]);
      form.elements.encho.value = DraftScoring.formatTime(original[1]);
      for (const input of [form.elements.regulation, form.elements.encho]) input.setCustomValidity('');
      const scope = division ? 'future bouts of ' + division.label : '';
      if (applyToBout) {
        description.textContent = 'Changed settings apply to this bout' + (scope ? ' and ' + scope : '') + '. Elapsed time is kept.';
        if (division && (division.regulationSeconds !== original[0] || division.enchoSeconds !== original[1] || division.enchoPolicy !== original[2])) {
          description.textContent += ' Current division defaults are ' + describeTiming(division) + '.';
        }
      } else {
        description.textContent = division ? 'Changes apply to ' + scope + ' only.' : 'Stop this clock to change its durations.';
        if (clock && division === clock.division && clock.running()) {
          description.textContent += ' This bout uses ' + describeTiming(clock) + '.';
        }
      }
    }
    if (preparing) {
      const earlyNotice = early ? 'The desk clock shows ' + DraftScoring.formatTime(clock.remaining()) +
        ' remaining in encho ' + clock.enchoNumber + '. Confirm only if the referee has called another period, for example after the external timekeeper signalled time. ' : '';
      const extraNotice = extra ? 'Another period exceeds the configured one-period limit. ' : '';
      description.textContent = earlyNotice + extraNotice + 'Set the clock to ' + DraftScoring.formatTime(clock.enchoSeconds) + ' for this encho period. Press Start when the shushin resumes the bout.' +
        (clock.enchoPolicy === 'unlimited' ? ' If the period expires tied, prepare another period. First point wins.' : '');
    } else {
      const select = form.elements.division;
      for (const item of divisions) {
        const option = document.createElement('option');
        option.value = item.id;
        option.textContent = item.label;
        select.append(option);
      }
      select.value = (clock?.division || defaultDivision || divisions[0]).id;
      select.onchange = showDivision;
      const periodLengths = new Map();
      form.elements.enchoPolicy.onchange = () => {
        const policy = form.elements.enchoPolicy.value;
        const previous = policy === 'unlimited' ? 'single' : 'unlimited';
        periodLengths.set(select.value + previous, form.elements.encho.value);
        const fallback = policy === 'unlimited' ? 180 : original[1];
        form.elements.encho.value = periodLengths.get(select.value + policy) || DraftScoring.formatTime(fallback);
      };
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
      if (!currentHost.isConnected || options.clock !== clock || (clock?.running() && (preparing || applyToBout)) || (preparing && !options.canEncho())) {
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
        values.push(form.elements.enchoPolicy.value);
        const changed = values.map((value, index) => value !== original[index]);
        if (!changed.some(Boolean)) {closeEditor(false); return}
        function update(target) {
          return target.configure(changed[0] ? values[0] : target.regulationSeconds,
            changed[1] ? values[1] : target.enchoSeconds,
            changed[2] ? values[2] : target.enchoPolicy);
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
    const initialField = clock ? form.elements.regulation : form.elements.division;
    (preparing ? cancel : initialField).focus();
  }

  function attach(host, options, action = 'encho') {
    if (!host) return;
    let ui = controls.get(host);
    if (!ui) {
      const settings = action === 'settings';
      const trigger = button(settings ? 'Timer setup' : 'Prepare encho', () => open(host, action));
      if (settings) {
        trigger.classList.add('ts-setup');
        const gear = document.createElement('span');
        gear.setAttribute('aria-hidden', 'true');
        gear.textContent = '⚙ ';
        trigger.prepend(gear);
      }
      trigger.setAttribute('aria-haspopup', 'dialog');
      ui = {trigger};
      controls.set(host, ui);
      host.append(trigger);
    }
    ui.options = options;
    lastHost[action] = host;
    if (action === 'encho') {
      ui.trigger.hidden = !options.canEncho();
      ui.trigger.disabled = options.clock.running();
      ui.trigger.textContent = unfinishedEncho(options.clock) ? 'Record referee-called period' : extraPeriod(options.clock) ? 'Record extra encho' : 'Prepare encho';
    }
    if (editor?.action === action && !editor.host.isConnected && editor.clock === options.clock) editor.host = host;
  }

  return {attach};
})();
