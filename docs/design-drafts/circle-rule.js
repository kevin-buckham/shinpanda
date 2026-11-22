// The drafts share one fictional event. Its scorecard convention applies to every desk and TV.
globalThis.DraftCircleRule = (() => {
  const key = 'shinpanda.draft.event.firstPointCircle';
  let rule = 'side';
  try {
    if (localStorage.getItem(key) === 'bout') rule = 'bout';
  } catch { /* File previews may disable storage. */ }

  function attach(notation, redraw) {
    const label = document.createElement('label');
    label.append('Circle ');
    const select = document.createElement('select');
    select.add(new Option('First point per side', 'side'));
    select.add(new Option('First point of bout', 'bout'));
    select.value = rule;
    label.append(select);
    notation.closest('label').after(label);
    select.addEventListener('change', () => {
      rule = select.value;
      try { localStorage.setItem(key, rule); } catch { /* Keep this view usable offline. */ }
      redraw();
    });
    window.addEventListener('storage', event => {
      if (event.key !== key && event.key !== null) return;
      rule = event.newValue === 'bout' ? 'bout' : 'side';
      select.value = rule;
      redraw();
    });
  }

  return { value: () => rule, attach };
})();
