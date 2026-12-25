// Narrows the rules, and draws the lifecycle of whatever is left.
(function () {
  var rules = LIVW.rules, events = LIVW.events;
  var form = document.getElementById('filters');
  var around = '';
  var fold = function (s) { return s.normalize('NFKC').toLowerCase(); };
  rules.forEach(function (r) { r.folded = fold(r.search); r.in = r.in || []; r.from = r.from || []; r.out = r.out || []; r.does = r.does || []; r.kinds = r.kinds || []; r.after = r.after || []; r.owners = r.owners || []; });

  // Mirrors Port.Word and Port.ID in internal/graph: a port narrowed to a case,
  // a merge or a comment on a pull request, is a state of its own.
  function wordOf(p) { return p.only ? p.event + '#' + p.only : p.event; }
  function idOf(p) { return p.arg ? wordOf(p) + ':' + p.arg : wordOf(p); }
  // writtenOf says the values a rule writes out with an event: a close's reason
  // as gh gives it, "not planned".
  function writtenOf(e) {
    var v = e.values || {};
    return Object.keys(v).sort().map(function (k) {
      return k === 'github.event.issue.state_reason' ? v[k].replace(/_/g, ' ') : v[k];
    }).join(', ');
  }
  function field(name) { return form.elements[name] ? form.elements[name].value : ''; }
  function has(p, kind) { return p.kinds.indexOf(kind) !== -1; }

  // Mirrors meets in internal/graph: a rule that names no label starts on any.
  function meets(from, to) {
    var all = to.event.slice(-2) === '.*' && from.event.indexOf(to.event.slice(0, -1)) === 0;
    return (from.event === to.event || all) && !(to.arg && from.arg !== to.arg) && !(from.only && to.only && from.only !== to.only);
  }

  // build gives the states and rules to draw, and the lines between them.
  function build(shown, kind, on) {
    // A chosen trigger leaves a workflow's other starts out.
    function starts(p) { return has(p, kind) && (!on || p.event === on); }
    var nodes = {}, edges = [], seen = {};
    // written says the values an event is drawn apart with, if any.
    function state(p, written) {
      var id = 'state ' + idOf(p), ev = events[wordOf(p)];
      // A run is said with the workflow it is of, and a dispatch with its name,
      // as in internal/builder.
      var title = p.arg && ev.named ? ev.named.replace('%s', p.arg) : p.arg || ev.text;
      if (written) {
        id += '=' + written;
        title = LIVW.words.written.replace('%s', function () { return title; }).replace('%s', function () { return written; });
      }
      return nodes[id] || (nodes[id] = {
        id: id, type: 'state', title: title,
        small: p.arg && !ev.named && p.event !== 'issues.labeled' ? ev.text : '', tone: ev.tone, code: p.event,
        people: !!ev.people, pressed: around === id,
        press: function () { around = around === id ? '' : id; apply(); save(); }
      });
    }
    function link(from, to, how, aside) {
      var key = from.id + '>' + to.id;
      if (seen[key]) { if (how === 'yes') seen[key].how = how; return; }
      edges.push(seen[key] = { from: from, to: to, how: how, aside: aside || how === 'no' });
    }
    shown.forEach(function (r) {
      nodes['r ' + r.key] = { id: 'r ' + r.key, type: 'rule', title: r.name, guard: r.guard, agent: r.agent, does: r.does.slice(0, 4), href: 'rule/' + encodeURIComponent(r.key) + '.html' };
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
        // A rule that would start itself is left out, as in internal/builder,
        // and so is one whose conditions the event cannot meet.
        var next = ins.filter(function (i) { return i.rule !== r && meets(e, i.port) && (e.not || []).indexOf(i.rule.key) === -1; });
        // A run held for approval is pull_request's alone, as in internal/graph.
        var how = e.starts;
        if (how === 'approval' && next.length && next.every(function (i) { return i.port.target; })) how = 'no';
        if (!e.state && (!next.length || how === 'no')) return;
        // Where what the rule writes out keeps a rule here from starting, the
        // event is drawn apart with it, so no line through the state leads
        // there: see Emit.Not and Emit.Values in internal/graph.
        var cut = ins.some(function (i) { return i.rule !== r && meets(e, i.port) && (e.not || []).indexOf(i.rule.key) !== -1; });
        var s = state(e, cut ? writtenOf(e) : '');
        if (how !== 'no') s.people = false;
        // A workflow opening an issue starts another life, not the next step of this one.
        link(nodes['r ' + r.key], s, next.length ? how : 'yes', e.event === 'issues.opened');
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
    var kind = field('kind'), on = field('on'), flow = field('flow'), owner = field('owner');
    var terms = fold(field('q')).split(/\s+/).filter(Boolean);
    // A workflow keeps its rules and the states on either side of them, so its
    // branches show side by side.
    var shown = rules.filter(function (r) {
      return (!flow || r.flow === flow) && (!owner || r.owners.indexOf(owner) !== -1) && (has(r, kind) || (!kind && !r.kinds.length)) &&
        (!on || r.in.some(function (p) { return p.event === on && has(p, kind); })) &&
        terms.every(function (t) { return r.folded.indexOf(t) !== -1; });
    });
    var g = build(shown, kind, on), name = '';
    if (around) {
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
    document.getElementById('around').hidden = !around;
    document.querySelector('#around b').textContent = name;
    document.getElementById('clear').hidden = !(kind || on || terms.length || around || flow || owner);
    drawGraph(g);
  }

  // The filters live in the address, so a narrowed view can be sent to someone.
  function save() {
    var q = new URLSearchParams();
    ['q', 'kind', 'on', 'flow', 'owner'].forEach(function (k) { if (field(k)) q.set(k, field(k)); });
    if (around) q.set('around', around);
    var s = q.toString();
    try { history.replaceState(null, '', location.pathname + (s ? '?' + s : '')); } catch (e) { /* a preview frame may refuse */ }
  }

  var query = new URLSearchParams(location.search);
  ['q', 'kind', 'on', 'flow', 'owner'].forEach(function (k) { if (query.get(k) && form.elements[k]) form.elements[k].value = query.get(k); });
  around = query.get('around') || '';
  form.addEventListener('input', function () { apply(); save(); });
  form.addEventListener('submit', function (e) { e.preventDefault(); });
  document.getElementById('clear').addEventListener('click', function () { form.reset(); around = ''; apply(); save(); });
  apply();
})();
