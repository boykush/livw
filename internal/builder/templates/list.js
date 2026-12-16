// Narrows the list of workflows as you type.
(function () {
  var box = document.getElementById('q');
  var fold = function (s) { return s.normalize('NFKC').toLowerCase(); };
  var rows = LIVW.rules.map(function (r) { return { text: fold(r.search), el: document.querySelector('[data-rule="' + CSS.escape(r.key) + '"]') }; });
  function apply() {
    var terms = fold(box.value).split(/\s+/).filter(Boolean), left = 0;
    rows.forEach(function (r) {
      r.el.hidden = !terms.every(function (t) { return r.text.indexOf(t) !== -1; });
      if (!r.el.hidden) left++;
    });
    document.getElementById('none').hidden = left > 0;
    document.getElementById('list').hidden = !left;
  }
  box.value = new URLSearchParams(location.search).get('q') || '';
  box.addEventListener('input', function () {
    apply();
    try { history.replaceState(null, '', location.pathname + (box.value ? '?' + new URLSearchParams({ q: box.value }) : '')); } catch (e) { /* a preview frame may refuse */ }
  });
  apply();
})();
