// Narrows the rules, and draws the lifecycle of whatever is left.
(function () {
  var rules = LIVW.rules, events = LIVW.events, statuses = {};
  (LIVW.statuses || []).forEach(function (s) { statuses[s.name] = s; });
  var form = document.getElementById('filters');
  var around = '';
  var fold = function (s) { return s.normalize('NFKC').toLowerCase(); };
  rules.forEach(function (r) { r.folded = fold(r.search); r.in = r.in || []; r.from = r.from || []; r.out = r.out || []; r.does = r.does || []; r.kinds = r.kinds || []; r.after = r.after || []; });

  function idOf(p) { return p.arg ? p.event + ':' + p.arg : p.event; }
  function field(name) { return form.elements[name] ? form.elements[name].value : ''; }
  function has(p, kind) { return p.kinds.indexOf(kind) !== -1; }

  // Mirrors meets in internal/graph: a rule that names no label starts on any.
  function meets(from, to) {
    var all = to.event.slice(-2) === '.*' && from.event.indexOf(to.event.slice(0, -1)) === 0;
    return (from.event === to.event || all) && !(to.arg && from.arg !== to.arg);
  }

  // build gives the states and rules to draw, and the lines between them.
  function build(shown, kind, on) {
    // A chosen trigger leaves a workflow's other starts out.
    function starts(p) { return has(p, kind) && (!on || p.event === on); }
    var nodes = {}, edges = [], seen = {};
    function state(p) {
      var id = 'state ' + idOf(p), ev = events[p.event];
      return nodes[id] || (nodes[id] = {
        id: id, type: 'state', title: p.arg || ev.text, small: p.arg && p.event !== 'issues.labeled' ? ev.text : '', tone: ev.tone, code: p.event,
        people: /^issue/.test(p.event), pressed: around === id,
        press: function () { around = around === id ? '' : id; apply(); save(); }
      });
    }
    function link(from, to, how, aside) {
      var key = from.id + '>' + to.id;
      if (seen[key]) { if (how === 'yes') seen[key].how = how; return; }
      edges.push(seen[key] = { from: from, to: to, how: how, aside: aside || how === 'no' });
    }
    shown.forEach(function (r) {
      nodes['r ' + r.key] = { id: 'r ' + r.key, type: 'rule', title: r.name, guard: r.guard, does: r.does.slice(0, 4), href: 'rule/' + encodeURIComponent(r.key) + '.html' };
    });
    // A rule that waits for others starts when they are done, not on its triggers.
    shown.forEach(function (r) {
      var to = nodes['r ' + r.key];
      if (r.after.length) {
        r.after.forEach(function (k) { if (nodes['r ' + k]) link(nodes['r ' + k], to, 'yes'); });
        return;
      }
      r.in.forEach(function (p) { if (starts(p)) link(state(p), to, 'yes'); });
    });
    shown.forEach(function (r) {
      r.from.forEach(function (p) { if (has(p, kind)) link(state(p), nodes['r ' + r.key], 'from'); });
    });
    var ins = [];
    shown.forEach(function (r) { if (!r.after.length) r.in.forEach(function (p) { if (starts(p)) ins.push({ port: p, rule: r }); }); });
    shown.forEach(function (r) {
      r.out.forEach(function (e) {
        if (!has(e, kind)) return;
        // A rule that would start itself is left out, as in internal/builder.
        var next = ins.filter(function (i) { return i.rule !== r && meets(e, i.port); });
        if (!e.state && (!next.length || e.starts === 'no')) return;
        var s = state(e);
        if (e.starts !== 'no') s.people = false;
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

  // status draws a declared list's states, with a box on each line for the
  // rule moving an issue along it. A state's column is its place in the list.
  function status(list, shown) {
    var byKey = {}, nodes = [], edges = [];
    shown.forEach(function (r) { byKey[r.key] = r; });
    var states = list.states.map(function (name, i) {
      var n = { id: 'status ' + i, type: 'state', title: name, tone: 'blue', fixed: 2 * i };
      nodes.push(n);
      return n;
    });
    list.moves.forEach(function (m) {
      var r = byKey[m.rule];
      if (!r) return;
      var n = { id: 'move ' + m.from + '>' + m.to + ' ' + m.rule + ' ' + m.on, type: 'move', title: r.name, small: m.on,
        href: 'rule/' + encodeURIComponent(r.key) + '.html', fixed: 2 * Math.min(m.from, m.to) + 1 };
      nodes.push(n);
      edges.push({ from: states[m.from], to: n, how: 'yes' }, { from: n, to: states[m.to], how: 'yes' });
    });
    var unknown = document.querySelector('#status-unknown ul');
    unknown.textContent = '';
    list.unknown.forEach(function (k) {
      var r = byKey[k];
      if (!r) return;
      var a = document.createElement('a');
      a.href = 'rule/' + encodeURIComponent(r.key) + '.html';
      a.textContent = r.name;
      var li = document.createElement('li');
      li.append(a);
      unknown.append(li);
    });
    document.getElementById('status-unknown').hidden = !unknown.children.length;
    return { nodes: nodes, edges: edges, fixed: true };
  }

  function apply() {
    var kind = field('kind'), on = field('on'), flow = field('flow'), list = statuses[field('status')];
    var terms = fold(field('q')).split(/\s+/).filter(Boolean);
    // A workflow keeps its rules and the states on either side of them, so its
    // branches show side by side.
    var shown = rules.filter(function (r) {
      return (!flow || r.flow === flow) && (has(r, kind) || (!kind && !r.kinds.length)) &&
        (!on || r.in.some(function (p) { return p.event === on && has(p, kind); })) &&
        terms.every(function (t) { return r.folded.indexOf(t) !== -1; });
    });
    var g = list ? status(list, shown) : build(shown, kind, on), name = '';
    if (!list) document.getElementById('status-unknown').hidden = true;
    if (around && !list) {
      var at = g.nodes.filter(function (n) { return n.id === around; })[0];
      if (at) {
        var keep = reach(g, around);
        shown = shown.filter(function (r) { return keep['r ' + r.key]; });
        g.nodes = g.nodes.filter(function (n) { return keep[n.id]; });
        g.edges = g.edges.filter(function (e) { return keep[e.from.id] && keep[e.to.id]; });
        name = at.title;
      } else {
        around = '';
      }
    }
    document.getElementById('none').hidden = shown.length > 0;
    document.getElementById('map-section').hidden = !shown.length;
    document.getElementById('around').hidden = !around || !!list;
    document.querySelector('#around b').textContent = name;
    document.getElementById('clear').hidden = !(kind || on || terms.length || around || flow || list);
    drawGraph(g);
  }

  // The filters live in the address, so a narrowed view can be sent to someone.
  function save() {
    var q = new URLSearchParams();
    ['q', 'kind', 'on', 'flow', 'status'].forEach(function (k) { if (field(k)) q.set(k, field(k)); });
    if (around) q.set('around', around);
    var s = q.toString();
    try { history.replaceState(null, '', location.pathname + (s ? '?' + s : '')); } catch (e) { /* a preview frame may refuse */ }
  }

  var query = new URLSearchParams(location.search);
  ['q', 'kind', 'on', 'flow', 'status'].forEach(function (k) { if (query.get(k) && form.elements[k]) form.elements[k].value = query.get(k); });
  around = query.get('around') || '';
  form.addEventListener('input', function () { apply(); save(); });
  form.addEventListener('submit', function (e) { e.preventDefault(); });
  document.getElementById('clear').addEventListener('click', function () { form.reset(); around = ''; apply(); save(); });
  apply();
})();
