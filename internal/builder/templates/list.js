// Narrows the list of workflows, and carries the filters along.
(function () {
  var box = document.getElementById('q');
  var list = document.querySelector('.list');
  var chosen = document.getElementById('chosen');
  var facets = [].slice.call(list.querySelectorAll('select'));
  var fold = function (s) { return s.normalize('NFKC').toLowerCase(); };
  var rows = [].map.call(list.querySelectorAll('li'), function (el) {
    var a = el.querySelector('a');
    return { text: fold(el.dataset.search), has: JSON.parse(el.dataset.facets), el: el, a: a, href: a.getAttribute('href') };
  });
  function apply() {
    var terms = fold(box.value).split(/\s+/).filter(Boolean), left = 0;
    var q = new URLSearchParams();
    if (box.value) q.set('q', box.value);
    chosen.textContent = '';
    facets.forEach(function (f) {
      if (!f.value) return;
      q.set(f.name, f.value);
      var chip = document.createElement('button');
      chip.type = 'button';
      chip.textContent = f.previousElementSibling.textContent + ': ' + f.selectedOptions[0].dataset.text;
      chip.setAttribute('aria-label', chip.textContent + ' ' + chosen.dataset.clear);
      chip.addEventListener('click', function () { f.value = ''; change(); box.focus(); });
      chosen.append(chip);
    });
    var query = q.toString() ? '?' + q : '';
    rows.forEach(function (r) {
      r.el.hidden = !terms.every(function (t) { return r.text.indexOf(t) !== -1; }) ||
        !facets.every(function (f) { return !f.value || (r.has[f.name] || []).indexOf(f.value) !== -1; });
      r.a.href = r.href + query;
      if (!r.el.hidden) left++;
    });
    document.getElementById('none').hidden = left > 0;
    return query;
  }
  var given = new URLSearchParams(location.search);
  box.value = given.get('q') || '';
  facets.forEach(function (f) {
    f.value = given.get(f.name) || '';
    if (f.selectedIndex < 0) f.value = '';
  });
  function change() {
    var query = apply();
    try { history.replaceState(null, '', location.pathname + query + location.hash); } catch (e) { /* a preview frame may refuse */ }
  }
  list.addEventListener('input', change);
  apply();
  // Every workflow is a page of its own, so a long list would jump to its top.
  var at = list.querySelector('[aria-current]');
  if (at.offsetTop + at.offsetHeight > list.clientHeight) list.scrollTop = at.offsetTop - list.clientHeight / 2;
})();
