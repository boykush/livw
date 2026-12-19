// Draws a graph of states and workflows into #map.
(function () {
  var words = LIVW.words;
  var map = document.getElementById('map');
  var zoom = document.getElementById('zoom');
  var fit = true, last;

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text) n.textContent = text;
    return n;
  }

  // cond writes a condition out: its clauses in words, or the code where livw
  // has none.
  function cond(c) {
    if (!c.clauses) return el('code', 'cond', c.raw);
    var all = el('div', 'clauses');
    all.title = c.raw;
    c.clauses.forEach(function (k) {
      if (k.join) { all.append(el('span', 'join', k.join)); return; }
      var one = el('span', 'clause'), test = el('span', 'test');
      if (k.before) one.append(el('span', 'join', k.before));
      (k.test || []).forEach(function (t) {
        var part = el('span', t.kind, t.text);
        if (t.path) part.title = t.path;
        test.append(part);
      });
      one.append(test);
      if (k.after) one.append(el('span', 'join', k.after));
      all.append(one);
    });
    return all;
  }

  // act writes out one call of a job: what it does, what for, and where.
  function act(a) {
    var row = el('div', 'act'), pills = el('div', 'pills');
    a.does.forEach(function (d) {
      var pill = el('span', 'pill tone-' + d.tone, d.text + (d.arg ? ' ' : ''));
      if (d.arg) pill.append(el('code', '', d.arg));
      pills.append(pill);
    });
    row.append(pills);
    if (a.purpose) row.append(el('p', '', a.purpose));
    else if (a.unsaid) row.append(el('p', 'quiet', words.unsaid));
    if (a.if) row.append(cond(a.if));
    [['stops', 'stops'], ['unsure', 'quiet']].forEach(function (n) {
      if (a[n[0]]) row.append(el('p', n[1], [n[0] === 'stops' ? words.stops : words.unknown].concat(a[n[0]]).join('\n')));
    });
    var call = el(a.href ? 'a' : 'code', 'call', a.raw);
    if (a.href) call.href = a.href;
    row.append(call);
    return row;
  }

  // does writes what a job does to an issue, a line for each kind.
  function does(to, list) {
    list.forEach(function (d) {
      var row = el('span', 'does', d.text + ' ');
      if (d.arg) row.append(el('code', '', d.arg));
      to.append(row);
    });
  }

  // box makes the element for a node: { type, title, small, hint, tone, code, href,
  // does, jobs, acts, people, pressed, press }. A rule's jobs each say what they
  // test, since a condition is a job's and not the workflow's.
  function box(n) {
    var b = el(n.href ? 'a' : n.press ? 'button' : 'div', 'node ' + n.type + (n.tone ? ' tone-' + n.tone : '') + (n.acts ? ' whole' : ''));
    if (n.href) b.href = n.href;
    if (n.press) {
      b.type = 'button';
      b.setAttribute('aria-pressed', !!n.pressed);
      b.addEventListener('click', n.press);
    }
    if (n.code) b.title = n.code;
    b.append(el('b', '', n.title));
    if (n.small) {
      var small = el('small', '', n.small);
      if (n.hint) small.title = n.hint;
      b.append(small);
    }
    (n.acts || []).forEach(function (a) { b.append(act(a)); });
    (n.jobs || []).forEach(function (j) {
      var row = el('span', 'part');
      if (j.guard) row.append(el('span', 'guard named', '[' + j.guard + ']'), ' ');
      row.append(j.name);
      b.append(row);
      does(b, j.does);
    });
    if (!n.acts && !n.jobs) does(b, n.does || []);
    if (n.people) {
      var who = el('span', 'person');
      who.title = words.outside;
      b.append(who);
    }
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
      // Last first, since each visit puts its nodes in front of the ones before.
      out[n.id].slice().reverse().forEach(function (e) {
        e.back = mark[e.to.id] === 1;
        if (!mark[e.to.id]) visit(e.to);
      });
      mark[n.id] = 2;
      order.unshift(n);
    }
    g.nodes.slice().sort(function (a, b) {
      function rank(n) { return n.id === 'state issues.opened' ? 0 : !fed[n.id] ? 1 : 2; }
      return rank(a) - rank(b);
    }).forEach(function (n) { if (!mark[n.id]) visit(n); });

    function line(e) { return { e: e, a: e.back ? e.to : e.from, b: e.back ? e.from : e.to }; }
    // A test is written in a column of its own, between the two ends.
    function step(l) { return l.e.tag ? 2 : 1; }
    var lines = g.edges.filter(function (e) { return !e.aside; }).map(line);
    order.forEach(function (n) {
      lines.forEach(function (l) { if (l.a === n) l.b.col = Math.max(l.b.col, n.col + step(l)); });
    });
    // A start nothing leads to sits right before the rule it begins.
    g.nodes.forEach(function (n) {
      if (lines.some(function (l) { return l.b === n; })) return;
      var next = lines.filter(function (l) { return l.a === n; }).map(function (l) { return l.b.col - step(l); });
      if (next.length) n.col = Math.max(0, Math.min.apply(null, next));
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
        // The guard sits next to what it guards, where the line arrives.
        if (l.e.tag && c === l.b.col - 1) { d.w = l.e.tag.offsetWidth; d.h = l.e.tag.offsetHeight; l.e.at = d; }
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

  // draw puts a graph on the page: { nodes, edges }, where an edge is
  // { from, to, how, aside, test } and an aside line does not count as a step onward.
  // A test is what the job at the line's end tests, written beside the line.
  window.drawGraph = function (g) {
    last = g;
    map.textContent = '';
    map.classList.remove('hover');
    if (!g.nodes.length) return;
    var canvas = el('div', 'canvas');
    map.append(canvas);
    g.nodes.forEach(function (n) { n.el = box(n); canvas.append(n.el); });
    g.nodes.forEach(function (n) { n.w = n.el.offsetWidth; n.h = n.el.offsetHeight; });
    g.edges.forEach(function (e) {
      e.tag = e.at = null;
      if (!e.test) return;
      canvas.append(e.tag = el('div', 'guard whole'));
      e.tag.append(cond(e.test));
    });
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
    g.edges.forEach(function (e) {
      if (!e.tag) return;
      // With no column between the ends, there is no room to write it.
      if (!e.at) { e.tag.remove(); e.tag = null; return; }
      e.tag.style.left = e.at.x + (e.at.w - e.tag.offsetWidth) / 2 + 'px';
      e.tag.style.top = e.at.y + 'px';
    });
    g.nodes.forEach(function (n) {
      n.el.style.left = n.x + 'px';
      n.el.style.top = n.y + 'px';
      function light(on) {
        map.classList.toggle('hover', on);
        n.el.classList.toggle('on', on);
        g.edges.forEach(function (e) {
          if (e.from !== n && e.to !== n) return;
          e.el.classList.toggle('on', on);
          if (e.tag) e.tag.classList.toggle('on', on);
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
    document.querySelector('[data-legend="guard"]').hidden = !map.querySelector('.guard.named');
    document.querySelector('[data-legend="outside"]').hidden = !map.querySelector('.person');
    document.querySelector('[data-legend="yes"]').hidden = !document.querySelector('[data-legend]:not([data-legend="yes"]):not([hidden])');
    scale(canvas, size);
  };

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

  function again() { if (last) drawGraph(last); }
  zoom.addEventListener('click', function () { fit = !fit; again(); });
  var width = 0;
  window.addEventListener('resize', function () { if (width !== innerWidth) { width = innerWidth; again(); } });
  // Tailwind's script restyles the page once it has run, which moves the text.
  window.addEventListener('load', function () { setTimeout(again, 60); });
  document.fonts.ready.then(again);

  if (LIVW.picture) {
    var byID = {};
    LIVW.picture.boxes.forEach(function (b) { byID[b.id] = b; });
    drawGraph({
      nodes: LIVW.picture.boxes,
      edges: (LIVW.picture.lines || []).map(function (l) { return { from: byID[l.from], to: byID[l.to], how: l.how, test: l.test }; })
    });
  }
})();
