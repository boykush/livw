// Narrows the rules, and draws the lifecycle of whatever is left.
(function () {
  var rules = LIVW.rules, events = LIVW.events, words = LIVW.words;
  var form = document.getElementById('filters');
  var map = document.getElementById('map');
  var zoom = document.getElementById('zoom');
  var fit = true, around = '';
  var fold = function (s) { return s.normalize('NFKC').toLowerCase(); };
  rules.forEach(function (r) { r.folded = fold(r.search); r.in = r.in || []; r.from = r.from || []; r.out = r.out || []; r.does = r.does || []; r.kinds = r.kinds || []; });

  function idOf(p) { return p.arg ? p.event + ':' + p.arg : p.event; }
  function field(name) { return form.elements[name] ? form.elements[name].value : ''; }
  function has(p, kind) { return p.kinds.indexOf(kind) !== -1; }

  // Mirrors meets in internal/graph: a port without an argument stands for any.
  function meets(from, to) {
    var all = to.event.slice(-2) === '.*' && from.event.indexOf(to.event.slice(0, -1)) === 0;
    return (from.event === to.event || all) && !(from.arg && to.arg && from.arg !== to.arg);
  }

  // build gives the states and rules to draw, and the lines between them.
  function build(shown, kind) {
    var nodes = {}, edges = [], seen = {};
    function state(p) {
      var id = 's ' + idOf(p);
      return nodes[id] || (nodes[id] = { id: id, port: p, outside: true });
    }
    function link(from, to, how, aside) {
      var key = from.id + '>' + to.id;
      if (seen[key]) { if (how === 'yes') seen[key].how = how; return; }
      edges.push(seen[key] = { from: from, to: to, how: how, aside: aside || how === 'no' });
    }
    shown.forEach(function (r) {
      nodes['r ' + r.key] = { id: 'r ' + r.key, rule: r };
      r.in.forEach(function (p) { if (has(p, kind)) link(state(p), nodes['r ' + r.key], 'yes'); });
    });
    shown.forEach(function (r) {
      r.from.forEach(function (p) { if (has(p, kind)) link(state(p), nodes['r ' + r.key], 'from'); });
    });
    var ins = [];
    shown.forEach(function (r) { r.in.forEach(function (p) { if (has(p, kind)) ins.push({ port: p, rule: r }); }); });
    shown.forEach(function (r) {
      r.out.forEach(function (e) {
        if (!has(e, kind)) return;
        var next = ins.filter(function (i) { return meets(e, i.port); });
        if (!e.state && (!next.length || e.starts === 'no')) return;
        var s = state(e);
        if (e.starts !== 'no') s.outside = false;
        // A workflow opening an issue starts another life, not the next step of this one.
        link(nodes['r ' + r.key], s, next.length ? e.starts : 'yes', e.event === 'issues.opened');
        next.forEach(function (i) { link(s, nodes['r ' + i.rule.key], 'yes'); });
      });
    });
    return { nodes: Object.keys(nodes).map(function (k) { return nodes[k]; }), edges: edges };
  }

  // reach keeps what leads to a node and what follows from it, stopping where a
  // workflow would not start.
  function reach(g, id) {
    var keep = {};
    [['from', 'to'], ['to', 'from']].forEach(function (d) {
      var queue = [id], seen = {};
      seen[id] = keep[id] = true;
      while (queue.length) {
        var at = queue.shift();
        g.edges.forEach(function (e) {
          if (e[d[0]].id !== at || e.how === 'no' || seen[e[d[1]].id]) return;
          seen[e[d[1]].id] = keep[e[d[1]].id] = true;
          queue.push(e[d[1]].id);
        });
      }
    });
    return keep;
  }

  function apply() {
    var kind = field('kind'), on = field('on'), does = field('does');
    var terms = fold(field('q')).split(/\s+/).filter(Boolean);
    var shown = rules.filter(function (r) {
      return (has(r, kind) || (!kind && !r.kinds.length)) &&
        (!on || r.in.some(function (p) { return p.event === on && has(p, kind); })) &&
        (!does || r.does.some(function (d) { return d.kind === does; })) &&
        terms.every(function (t) { return r.folded.indexOf(t) !== -1; });
    });
    var g = build(shown, kind), name = '';
    if (around) {
      var at = g.nodes.filter(function (n) { return n.id === around; })[0];
      if (at) {
        var keep = reach(g, around);
        shown = shown.filter(function (r) { return keep['r ' + r.key]; });
        g.nodes = g.nodes.filter(function (n) { return keep[n.id]; });
        g.edges = g.edges.filter(function (e) { return keep[e.from.id] && keep[e.to.id]; });
        name = at.rule ? at.rule.name : at.port.arg || events[at.port.event].text;
      } else {
        around = '';
      }
    }
    var keys = {};
    shown.forEach(function (r) { keys[r.key] = true; });
    document.querySelectorAll('[data-rule]').forEach(function (el) { el.hidden = !keys[el.dataset.rule]; });
    document.getElementById('count').textContent = shown.length;
    document.getElementById('none').hidden = shown.length > 0;
    document.getElementById('map-section').hidden = document.getElementById('rules-section').hidden = !shown.length;
    document.getElementById('around').hidden = !around;
    document.querySelector('#around b').textContent = name;
    document.getElementById('clear').hidden = !(kind || on || does || terms.length || around);
    draw(g);
  }

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text) n.textContent = text;
    return n;
  }

  function box(n) {
    var b;
    if (n.rule) {
      b = el('a', 'node rule');
      b.href = 'rule/' + encodeURIComponent(n.rule.key) + '.html';
      b.append(el('b', '', n.rule.name));
      n.rule.does.slice(0, 4).forEach(function (d) {
        var row = el('span', 'does tone-' + d.tone), text = el('span', '', d.text + ' ');
        if (d.arg) text.append(el('code', '', d.arg));
        row.append(el('i'), text);
        b.append(row);
      });
      return b;
    }
    var ev = events[n.port.event], issue = /^issue/.test(n.port.event);
    b = el('button', 'node state tone-' + ev.tone);
    b.type = 'button';
    b.setAttribute('aria-pressed', around === n.id);
    b.title = n.port.event;
    b.append(el('b', '', n.port.arg || ev.text));
    if (n.port.arg) b.append(el('small', '', ev.text));
    if (n.outside && issue) {
      var who = el('span', 'person');
      who.title = words.outside;
      b.append(who);
    }
    b.addEventListener('click', function () { around = around === n.id ? '' : n.id; apply(); save(); });
    return b;
  }

  // arrange lays the graph out in columns, left to right: longest path first,
  // then each column ordered and placed by what its neighbours average to.
  function arrange(g) {
    var out = {}, mark = {}, order = [];
    g.nodes.forEach(function (n) { out[n.id] = []; n.col = 0; });
    var fed = {};
    g.edges.forEach(function (e) { e.back = false; if (!e.aside) { out[e.from.id].push(e); fed[e.to.id] = true; } });
    function visit(n) {
      mark[n.id] = 1;
      out[n.id].forEach(function (e) {
        e.back = mark[e.to.id] === 1;
        if (!mark[e.to.id]) visit(e.to);
      });
      mark[n.id] = 2;
      order.unshift(n);
    }
    g.nodes.slice().sort(function (a, b) {
      function rank(n) { return n.id === 's issues.opened' ? 0 : !fed[n.id] ? 1 : 2; }
      return rank(a) - rank(b);
    }).forEach(function (n) { if (!mark[n.id]) visit(n); });

    function line(e) { return { e: e, a: e.back ? e.to : e.from, b: e.back ? e.from : e.to }; }
    var lines = g.edges.filter(function (e) { return !e.aside; }).map(line);
    order.forEach(function (n) {
      lines.forEach(function (l) { if (l.a === n) l.b.col = Math.max(l.b.col, n.col + 1); });
    });
    // A start nothing leads to sits right before the rule it begins.
    g.nodes.forEach(function (n) {
      if (lines.some(function (l) { return l.b === n; })) return;
      var next = lines.filter(function (l) { return l.a === n; }).map(function (l) { return l.b.col; });
      if (next.length) n.col = Math.max(0, Math.min.apply(null, next) - 1);
    });

    g.edges.forEach(function (e) {
      if (!e.aside) return;
      e.back = e.to.col < e.from.col;
      lines.push(line(e));
    });

    var cols = [], near = new Map();
    function put(n) { (cols[n.col] = cols[n.col] || []).push(n); near.set(n, [[], []]); }
    order.forEach(put);
    lines.forEach(function (l) {
      l.via = [l.a];
      for (var c = l.a.col + 1; c < l.b.col; c++) {
        var d = { col: c, w: 0, h: 6, bend: true };
        put(d);
        l.via.push(d);
      }
      l.via.push(l.b);
      for (var i = 1; i < l.via.length; i++) {
        near.get(l.via[i - 1])[1].push(l.via[i]);
        near.get(l.via[i])[0].push(l.via[i - 1]);
      }
    });
    for (var c = 0; c < cols.length; c++) cols[c] = cols[c] || [];
    function rank() { cols.forEach(function (col) { col.forEach(function (n, i) { n.at = i / Math.max(1, col.length - 1); }); }); }
    function mean(list, f) { return list.reduce(function (s, n) { return s + f(n); }, 0) / list.length; }
    rank();
    for (var sweep = 0; sweep < 24; sweep++) {
      var side = sweep % 2;
      (side ? cols.slice().reverse() : cols).forEach(function (col) {
        col.forEach(function (n) { var m = near.get(n)[side]; n.want = m.length ? mean(m, function (x) { return x.at; }) : n.at; });
        col.sort(function (a, b) { return a.want - b.want; });
        rank();
      });
    }

    var x = 28;
    cols.forEach(function (col) {
      var w = Math.max.apply(null, col.map(function (n) { return n.w; }).concat(0));
      col.forEach(function (n) { n.x = x + (n.bend ? 0 : (w - n.w) / 2); if (n.bend) n.w = w; });
      x += w + 46;
    });
    cols.forEach(function (col) { var y = 0; col.forEach(function (n) { n.y = y; y += n.h + 24; }); });
    for (var pass = 0; pass < 30; pass++) {
      (pass % 2 ? cols.slice().reverse() : cols).forEach(function (col) {
        col.forEach(function (n) {
          var m = near.get(n)[0].concat(near.get(n)[1]);
          n.want = (m.length ? mean(m, function (p) { return p.y + p.h / 2; }) : n.y + n.h / 2) - n.h / 2;
        });
        settle(col);
      });
    }
    var top = Infinity, bottom = 0;
    cols.forEach(function (col) { col.forEach(function (n) { top = Math.min(top, n.y); }); });
    cols.forEach(function (col) { col.forEach(function (n) { n.y += 24 - top; bottom = Math.max(bottom, n.y + n.h); }); });
    return { lines: lines, w: x - 46 + 28, h: bottom + 24 };
  }

  // settle moves a column as near to where its boxes want to be as it can
  // without changing their order or letting two overlap.
  function settle(col) {
    var offset = 0, blocks = [];
    col.forEach(function (n) {
      n.offset = offset;
      offset += n.h + 24;
      blocks.push({ sum: n.want - n.offset, n: 1 });
      while (blocks.length > 1) {
        var b = blocks[blocks.length - 1], a = blocks[blocks.length - 2];
        if (a.sum / a.n <= b.sum / b.n) break;
        a.sum += b.sum; a.n += b.n;
        blocks.pop();
      }
    });
    var i = 0;
    blocks.forEach(function (b) { for (var k = 0; k < b.n; k++, i++) col[i].y = b.sum / b.n + col[i].offset; });
  }

  var NS = 'http://www.w3.org/2000/svg';
  function svg(tag, attrs) {
    var n = document.createElementNS(NS, tag);
    Object.keys(attrs).forEach(function (k) { n.setAttribute(k, attrs[k]); });
    return n;
  }

  function draw(g) {
    map.textContent = '';
    map.classList.remove('hover');
    if (!g.nodes.length) return;
    var canvas = el('div', 'canvas');
    map.append(canvas);
    g.nodes.forEach(function (n) { n.el = box(n); canvas.append(n.el); });
    g.nodes.forEach(function (n) { n.w = n.el.offsetWidth; n.h = n.el.offsetHeight; });
    var size = arrange(g);
    var lines = svg('svg', { 'class': 'lines', width: size.w, height: size.h });
    var defs = svg('defs', {});
    [['yes', '#7b8494'], ['from', '#aab1bd'], ['unknown', '#7b8494'], ['no', '#b93838']].forEach(function (m) {
      var marker = svg('marker', { id: 'tip-' + m[0], viewBox: '0 0 8 8', refX: 7, refY: 4, markerWidth: 7, markerHeight: 7, orient: 'auto-start-reverse' });
      marker.append(svg('path', { d: 'M0 0L8 4L0 8z', fill: m[1] }));
      defs.append(marker);
    });
    lines.append(defs);
    size.lines.forEach(function (l) {
      var d = '', px, py;
      l.via.forEach(function (n, i) {
        var y = n.y + n.h / 2;
        if (i) {
          var mid = (px + n.x) / 2;
          d += 'C' + mid + ' ' + py + ' ' + mid + ' ' + y + ' ' + n.x + ' ' + y;
        } else {
          d = 'M' + (n.x + n.w) + ' ' + y;
        }
        if (n.bend) d += 'H' + (n.x + n.w);
        px = n.x + n.w; py = y;
      });
      var tip = 'url(#tip-' + l.e.how + ')';
      var path = svg('path', { 'class': 'edge ' + l.e.how, d: d });
      path.setAttribute(l.e.back ? 'marker-start' : 'marker-end', tip);
      l.e.el = path;
      lines.append(path);
    });
    canvas.prepend(lines);
    g.nodes.forEach(function (n) {
      n.el.style.left = n.x + 'px';
      n.el.style.top = n.y + 'px';
      function light(on) {
        map.classList.toggle('hover', on);
        n.el.classList.toggle('on', on);
        g.edges.forEach(function (e) {
          if (e.from !== n && e.to !== n) return;
          e.el.classList.toggle('on', on);
          e.from.el.classList.toggle('on', on);
          e.to.el.classList.toggle('on', on);
        });
      }
      n.el.addEventListener('mouseenter', function () { light(true); });
      n.el.addEventListener('mouseleave', function () { light(false); });
    });
    ['from', 'no', 'unknown'].forEach(function (how) {
      document.querySelector('[data-legend="' + how + '"]').hidden = !g.edges.some(function (e) { return e.how === how; });
    });
    document.querySelector('[data-legend="outside"]').hidden = !map.querySelector('.person');
    scale(canvas, size);
  }

  // Below this a box cannot be read, so a wide map scrolls instead.
  var SMALLEST = 0.6;
  function scale(canvas, size) {
    var whole = Math.min(1, map.clientWidth / size.w);
    var k = fit ? Math.max(whole, SMALLEST) : 1;
    canvas.style.transform = k === 1 ? '' : 'scale(' + k + ')';
    canvas.style.width = size.w + 'px';
    canvas.style.height = size.h + 'px';
    canvas.style.marginRight = -size.w * (1 - k) + 'px';
    canvas.style.marginBottom = -size.h * (1 - k) + 'px';
    zoom.hidden = whole === 1;
    zoom.textContent = fit ? words.full : words.fit;
  }

  // The filters live in the address, so a narrowed view can be sent to someone.
  function save() {
    var q = new URLSearchParams();
    ['q', 'kind', 'on', 'does'].forEach(function (k) { if (field(k)) q.set(k, field(k)); });
    if (around) q.set('around', around);
    var s = q.toString();
    try { history.replaceState(null, '', location.pathname + (s ? '?' + s : '')); } catch (e) { /* a preview frame may refuse */ }
  }

  var query = new URLSearchParams(location.search);
  ['q', 'kind', 'on', 'does'].forEach(function (k) { if (query.get(k) && form.elements[k]) form.elements[k].value = query.get(k); });
  around = query.get('around') || '';
  form.addEventListener('input', function () { apply(); save(); });
  form.addEventListener('submit', function (e) { e.preventDefault(); });
  document.getElementById('clear').addEventListener('click', function () { form.reset(); around = ''; apply(); save(); });
  document.querySelectorAll('[data-around]').forEach(function (b) {
    b.addEventListener('click', function () { around = 'r ' + b.dataset.around; apply(); save(); map.scrollIntoView({ block: 'center' }); });
  });
  zoom.addEventListener('click', function () { fit = !fit; apply(); });
  var width = 0;
  window.addEventListener('resize', function () { if (width !== innerWidth) { width = innerWidth; apply(); } });
  // Tailwind's script restyles the page once it has run, which moves the text.
  window.addEventListener('load', function () { setTimeout(apply, 60); });
  apply();
})();
