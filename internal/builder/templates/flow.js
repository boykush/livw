// Lays out each Project's declared transitions in two dimensions into its
// .flow-map: the Statuses go left to right in the order an item reaches them,
// turning back at the end of a row so that the next row runs the other way,
// and each transition carries a card for every rule that moves an item along
// it. A card leads to the transition in the list under the picture.
(function () {
  var data = window.LIVW || {}, flows = data.flows || [], words = data.words || {};
  var NW = 128, NH = 44, CW = 180, LP = CW + 50, STEP = NW + CW + 40;
  var SVG = 'http://www.w3.org/2000/svg';

  function el(name, attrs, parent) {
    var e = document.createElementNS(SVG, name);
    for (var k in attrs) e.setAttribute(k, attrs[k]);
    if (parent) parent.appendChild(e);
    return e;
  }

  function draw(host) {
    var g = flows[+host.dataset.flow], room = host.parentElement.clientWidth;
    if (!g || !room) return;
    var names = g.states.map(function (s) { return s.name; });
    var at = function (s) { return names.indexOf(s); };
    // A transition to an earlier Status goes back; ranks follow the others.
    var rank = {};
    names.forEach(function (s) { rank[s] = 0; });
    names.forEach(function (s) {
      g.edges.forEach(function (e) {
        if (e.from.indexOf(s) >= 0 && at(e.to) > at(s)) rank[e.to] = Math.max(rank[e.to], rank[s] + 1);
      });
    });
    var top = Math.max.apply(null, names.map(function (s) { return rank[s]; }).concat([0]));
    var one = room < LP + STEP + NW + 20, W = one ? Math.max(room, 560) : room;
    var K = one ? 1 : Math.max(2, Math.min(top + 1, Math.floor((W - LP - NW - 20) / STEP) + 1));
    var byRank = [];
    names.forEach(function (s) { (byRank[rank[s]] = byRank[rank[s]] || []).push(s); });
    var pos = {}, y = 170, bottom = 0, left = one ? Math.round((W - NW) / 2) : LP;
    for (var b = 0; b * K <= top; b++) {
      var stack = 1;
      for (var i = 0; i < K; i++) {
        var r = b * K + i, list = byRank[r];
        if (!list) continue;
        stack = Math.max(stack, list.length);
        var col = b % 2 ? K - 1 - i : i;
        list.forEach(function (s, j) {
          pos[s] = { x: left + col * STEP, y: y + j * (NH + 70), row: b, col: col };
          bottom = Math.max(bottom, pos[s].y + NH);
        });
      }
      y += stack * (NH + 70) - 70 + NH + 190;
    }
    var H = bottom + 110;
    var cx = function (s) { return pos[s].x + NW / 2; }, cy = function (s) { return pos[s].y + NH / 2; };

    host.textContent = '';
    host.style.width = W + 'px';
    host.style.height = H + 'px';
    var svg = el('svg', { width: W, height: H, viewBox: '0 0 ' + W + ' ' + H, role: 'img' }, host);
    var defs = el('defs', {}, svg);
    ['ruled', 'manual'].forEach(function (k) {
      var m = el('marker', { id: 'flow-' + k + '-' + host.dataset.flow, viewBox: '0 0 10 10', refX: 9, refY: 5, markerWidth: 8, markerHeight: 8, orient: 'auto' }, defs);
      el('path', { d: 'M0 0L10 5L0 10z', 'class': 'flow-head ' + k }, m);
    });
    var lines = el('g', {}, svg), boxes = el('g', {}, svg);

    // above puts the cards over the point, not across it.
    function cards(e, mx, my, above) {
      var rules = e.rules.length ? e.rules : [{ rule: words.hand, trigger: '' }];
      var div = document.createElement('div');
      div.className = 'flow-cards';
      div.style.left = (mx - CW / 2) + 'px';
      div.style.width = CW + 'px';
      rules.forEach(function (r) {
        var a = document.createElement('a');
        // A rule's card opens its page; a person's, the transition below.
        a.href = r.href || '#' + e.id;
        a.className = e.rules.length ? 'ruled' : 'manual';
        a.title = r.rule;
        var b = document.createElement('b');
        b.textContent = r.rule;
        a.appendChild(b);
        if (r.trigger) {
          var i = document.createElement('i');
          i.textContent = r.trigger;
          a.appendChild(i);
        }
        div.appendChild(a);
      });
      host.appendChild(div);
      var h = div.offsetHeight;
      div.style.top = (above ? my - h - 8 : my - h / 2) + 'px';
    }
    function line(d, e, end) {
      var k = e.rules.length ? 'ruled' : 'manual';
      var p = el('path', { d: d, 'class': 'flow-line ' + k }, lines);
      if (end) p.setAttribute('marker-end', 'url(#flow-' + k + '-' + host.dataset.flow + ')');
    }
    function bezier(t, a, b, c, d) { var u = 1 - t; return u * u * u * a + 3 * u * u * t * b + 3 * u * t * t * c + t * t * t * d; }

    g.edges.forEach(function (e) {
      var t = pos[e.to];
      if (!t) return;
      if (!e.from.length) {
        var dir = t.row % 2 ? 1 : -1, x0 = dir < 0 ? t.x - CW - 30 : t.x + NW + CW + 30;
        el('circle', { cx: x0, cy: cy(e.to), r: 7, 'class': 'flow-start' }, lines);
        line('M' + (x0 - 7 * dir) + ' ' + cy(e.to) + 'L' + (dir < 0 ? t.x - 2 : t.x + NW + 2) + ' ' + cy(e.to), e, true);
        cards(e, (x0 + (dir < 0 ? t.x : t.x + NW)) / 2, cy(e.to), true);
        return;
      }
      if (e.from.length > 1) {
        // The same rules move an item from each: the lines join, then one card.
        var tx = cx(e.to), ty = t.y - 2, sx = 0, sy = 0;
        e.from.forEach(function (s) { sx += cx(s); sy += pos[s].y + NH; });
        sx /= e.from.length; sy /= e.from.length;
        var jx = tx + 0.55 * (sx - tx), jy = ty + 0.55 * (sy - ty);
        e.from.forEach(function (s) {
          var x1 = cx(s), y1 = pos[s].y + NH;
          line('M' + x1 + ' ' + y1 + 'C' + x1 + ' ' + (y1 + jy) / 2 + ',' + jx + ' ' + (y1 + jy) / 2 + ',' + jx + ' ' + jy, e, false);
        });
        el('circle', { cx: jx, cy: jy, r: 4.5, 'class': 'flow-join ' + (e.rules.length ? 'ruled' : 'manual') }, lines);
        line('M' + jx + ' ' + jy + 'C' + jx + ' ' + (jy + ty) / 2 + ',' + tx + ' ' + (jy + ty) / 2 + ',' + tx + ' ' + ty, e, true);
        cards(e, (jx + tx) / 2, (jy + ty) / 2);
        return;
      }
      var s = e.from[0], f = pos[s];
      if (!f) return;
      var back = at(e.to) <= at(s), d, mx, my;
      if (!back && f.row === t.row && f.y === t.y && Math.abs(f.col - t.col) === 1) {
        var right = t.col > f.col, x1 = right ? f.x + NW : f.x, x2 = right ? t.x - 2 : t.x + NW + 2;
        d = 'M' + x1 + ' ' + cy(s) + 'L' + x2 + ' ' + cy(e.to); mx = (x1 + x2) / 2; my = cy(s);
      } else if (!back && f.col === t.col && t.row === f.row + 1 && byRank[rank[s]].length === 1) {
        d = 'M' + cx(s) + ' ' + (f.y + NH) + 'L' + cx(e.to) + ' ' + (t.y - 2); mx = cx(s); my = (f.y + NH + t.y) / 2;
      } else if (f.row === t.row && f.y === t.y) {
        var up = !back, yy = up ? f.y - 120 : f.y + NH + 90, y0 = up ? f.y : f.y + NH, y1 = up ? t.y - 2 : t.y + NH + 2;
        d = 'M' + cx(s) + ' ' + y0 + 'C' + cx(s) + ' ' + yy + ',' + cx(e.to) + ' ' + yy + ',' + cx(e.to) + ' ' + y1;
        mx = bezier(0.5, cx(s), cx(s), cx(e.to), cx(e.to)); my = bezier(0.5, y0, yy, yy, y1);
      } else {
        var ax = cx(s), ay = f.y + (t.y < f.y ? 0 : NH), bx = cx(e.to), by = t.y + (t.y < f.y ? NH + 2 : -2);
        var bend = Math.max(60, Math.abs(by - ay) / 2) * (t.y < f.y ? -1 : 1);
        var ox = ax !== bx ? 0 : one ? (back ? -260 : 260) : (f.col === 0 ? 260 : -260);
        d = 'M' + ax + ' ' + ay + 'C' + (ax + ox) + ' ' + (ay + bend) + ',' + (bx + ox) + ' ' + (by - bend) + ',' + bx + ' ' + by;
        var T = ox ? 0.5 : 0.65;
        mx = bezier(T, ax, ax + ox, bx + ox, bx); my = bezier(T, ay, ay + bend, by - bend, by);
      }
      line(d, e, true);
      cards(e, mx, my);
    });

    g.states.forEach(function (s) {
      var p = pos[s.name];
      var box = el('g', { 'class': 'flow-state tone-' + s.tone + (s.undeclared ? ' undeclared' : '') }, boxes);
      el('rect', { x: p.x, y: p.y, width: NW, height: NH, rx: 10 }, box);
      var label = el('text', { x: p.x + NW / 2, y: p.y + NH / 2 + 5, 'text-anchor': 'middle' }, box);
      label.textContent = s.name;
      if (s.description || s.undeclared) el('title', {}, box).textContent = s.undeclared ? words.undeclared : s.description;
    });
  }

  var maps = Array.prototype.slice.call(document.querySelectorAll('.flow-map'));
  var watch = new ResizeObserver(function () { maps.forEach(draw); });
  maps.forEach(function (m) { watch.observe(m.parentElement); });
})();
