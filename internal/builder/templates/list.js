// Narrows the list of workflows, and carries the filters along.
(function () {
  var box = document.getElementById('q');
  var list = document.querySelector('.list');
  var facets = [].slice.call(list.querySelectorAll('select'));
  var fold = function (s) { return s.normalize('NFKC').toLowerCase(); };
  var rows = [].map.call(list.querySelectorAll('li'), function (el) {
    var a = el.querySelector('a');
    return { text: fold(el.dataset.search), el: el, a: a, href: a.getAttribute('href') };
  });
  function apply() {
    var terms = fold(box.value).split(/\s+/).filter(Boolean), left = 0;
    var q = new URLSearchParams();
    if (box.value) q.set('q', box.value);
    facets.forEach(function (f) {
      f.classList.toggle('set', !!f.value);
      if (f.value) q.set(f.name, f.value);
    });
    var query = q.toString() ? '?' + q : '';
    rows.forEach(function (r) {
      r.el.hidden = !terms.every(function (t) { return r.text.indexOf(t) !== -1; }) ||
        !facets.every(function (f) { return !f.value || r.el.dataset[f.name].split('\n').indexOf(f.value) !== -1; });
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
  list.addEventListener('input', function () {
    var query = apply();
    try { history.replaceState(null, '', location.pathname + query + location.hash); } catch (e) { /* a preview frame may refuse */ }
  });
  apply();
  // Every workflow is a page of its own, so a long list would jump to its top.
  var at = list.querySelector('[aria-current]');
  if (at.offsetTop + at.offsetHeight > list.clientHeight) list.scrollTop = at.offsetTop - list.clientHeight / 2;
})();
