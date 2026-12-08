/* Branded Consignment Tracking Link — the office interface.
 *
 * Every rule (numbering, the forward-only journey, the ETA, the reply parser)
 * lives in the Go package behind /api. This file only reads answers and draws
 * them, with createElement/textContent throughout: names, places and notes
 * are whatever somebody typed, and they go into the page as text, never as
 * markup. */
(function () {
  "use strict";

  var state = null;
  var current = null; // the consignment open in the detail panel
  var editing = null; // LR number being edited in the book form, or null

  function el(tag, className, text) {
    var n = document.createElement(tag);
    if (className) n.className = className;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function byId(id) { return document.getElementById(id); }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function api(method, path, body) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) {
      opts.headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(body);
    }
    return fetch(path, opts).then(function (res) {
      return res.json().then(function (payload) {
        if (!res.ok) throw new Error((payload && payload.error) || ("the tool returned " + res.status));
        return payload;
      });
    });
  }
  function q(n) { return "?n=" + encodeURIComponent(n); }

  /* ---------- tabs ---------- */

  function show(tab) {
    document.querySelectorAll("[data-tab]").forEach(function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-tab") === tab ? "true" : "false");
    });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + tab; });
  }
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () {
      flash("");
      var tab = b.getAttribute("data-tab");
      if (tab === "book" && editing) resetBook();
      if (tab === "detail" && !current && state && state.rows.length) openDetail(state.rows[0].number);
      show(tab);
    });
  });

  /* ---------- state and board ---------- */

  function load() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("public-banner").hidden = !!s.settings.publicBase;
      drawBoard();
      drawPicker();
      drawSettings();
      drawCodes();
    }).catch(function (e) { flash(e.message, "bad"); });
  }

  function drawBoard() {
    var c = state.counts;
    var counts = byId("counts");
    clear(counts);
    [["Open", c.open], ["On the road", c.onTheRoad], ["Need a look", c.attention],
     ["Delivered", c.delivered], ["Delivered on time", c.deliveredOnTime], ["Cancelled", c.cancelled]].forEach(function (p) {
      var box = el("div", "c" + (p[0] === "Need a look" && p[1] ? " warn" : ""));
      box.appendChild(el("span", "n", p[1]));
      box.appendChild(el("span", "k", p[0]));
      counts.appendChild(box);
    });
    var body = byId("board").tBodies[0];
    clear(body);
    byId("board-empty").hidden = state.rows.length > 0;
    state.rows.forEach(function (r) {
      var tr = el("tr", r.flags.length ? "attn" : (r.cancelled || r.status === "delivered" || r.status === "returned" ? "closed" : ""));
      var td = el("td");
      var link = el("button", "linkish", r.number);
      link.type = "button";
      link.addEventListener("click", function () { openDetail(r.number); show("detail"); });
      td.appendChild(link);
      tr.appendChild(td);
      td = el("td");
      td.appendChild(el("span", "chip s-" + (r.cancelled ? "cancelled" : r.status), r.statusLabel));
      tr.appendChild(td);
      tr.appendChild(el("td", "", r.origin + " → " + r.destination));
      tr.appendChild(el("td", "", r.consignee));
      tr.appendChild(el("td", r.eta.overdue ? "bad" : "", r.eta.deliveredOn ? "Delivered " + r.eta.deliveredOn : (r.eta.date || "—")));
      tr.appendChild(el("td", "", r.lastAt + (r.lastPlace ? " · " + r.lastPlace : "")));
      tr.appendChild(el("td", "flags", r.flags.join(" · ")));
      body.appendChild(tr);
    });
  }

  function drawPicker() {
    var pick = byId("pick");
    clear(pick);
    state.rows.forEach(function (r) {
      var o = el("option", "", r.number + " · " + r.origin + " → " + r.destination + " · " + r.statusLabel);
      o.value = r.number;
      pick.appendChild(o);
    });
    if (current) pick.value = current.consignment.number;
  }
  byId("pick").addEventListener("change", function () { openDetail(byId("pick").value); });

  function drawCodes() {
    var list = byId("code-list");
    if (list.childNodes.length) return;
    ["picked_up", "in_transit", "at_hub", "out_for_delivery", "delivered", "held", "returned"].forEach(function (code) {
      var label = state.statuses.filter(function (s) { return s.code === code; })[0].label;
      list.appendChild(el("li", "", label));
    });
  }

  /* ---------- detail ---------- */

  function openDetail(number) {
    return api("GET", "/api/consignment" + q(number)).then(function (d) {
      current = d;
      drawDetail();
      byId("pick").value = number;
    }).catch(function (e) { flash(e.message, "bad"); });
  }

  function linkRow(label, url, note) {
    var row = el("div", "linkrow");
    row.appendChild(el("span", "k", label));
    var code = el("code", "", url);
    row.appendChild(code);
    var copy = el("button", "btn ghost small", "Copy");
    copy.type = "button";
    copy.addEventListener("click", function () {
      var full = url.indexOf("/") === 0 ? location.origin + url : url;
      if (navigator.clipboard) {
        navigator.clipboard.writeText(full).then(function () { flash("Copied " + label.toLowerCase() + ".", "ok"); },
          function () { flash("Could not copy — select the link and copy it by hand.", "bad"); });
      }
    });
    row.appendChild(copy);
    if (note) row.appendChild(el("span", "hint", note));
    return row;
  }

  function anchor(cls, text, href, newTab) {
    var a = el("a", cls, text);
    a.href = href;
    if (newTab) { a.target = "_blank"; a.rel = "noopener noreferrer"; }
    return a;
  }

  function drawDetail() {
    var d = current, c = d.consignment, box = byId("detail");
    clear(box);
    var head = el("div", "dhead");
    var h = el("h2", "", c.number + " ");
    h.appendChild(el("span", "chip s-" + (c.cancelled ? "cancelled" : c.events[c.events.length - 1].status), d.statusLabel));
    head.appendChild(h);
    head.appendChild(el("p", "route", c.origin + " → " + c.destination + " · " + c.consignee.name + (c.vehicle ? " · " + c.vehicle : "")));
    var eta = d.eta.deliveredOn ? "Delivered on " + d.eta.deliveredOn : (d.eta.date ? "Expected " + d.eta.date : "Expected date not known yet");
    head.appendChild(el("p", "eta" + (d.eta.overdue ? " bad" : ""), eta + (d.eta.basis && d.eta.date ? " — " + d.eta.basis : "")));
    if (c.cancelled) head.appendChild(el("p", "bad", "Cancelled: " + c.cancelReason));
    box.appendChild(head);

    d.warnings.forEach(function (w) { box.appendChild(el("p", "warnline", w)); });

    var links = el("div", "links");
    links.appendChild(linkRow("Customer tracking link", d.trackingUrl, d.linksArePublic ? "" : "preview only until the public address is set"));
    links.appendChild(linkRow("Driver update link", d.updateUrl, "give this only to the driver"));
    var row = el("div", "btnrow");
    row.appendChild(anchor("btn primary", "Send link to customer on WhatsApp", d.customerWa, true));
    row.appendChild(anchor("btn ghost", "Send driver the update link", d.driverWa, true));
    row.appendChild(anchor("btn ghost", "Preview customer page", d.trackingUrl.replace(/^https?:\/\/[^/]+/, ""), true));
    row.appendChild(anchor("btn ghost", "Print consignment note", "/print" + q(c.number), true));
    links.appendChild(row);
    box.appendChild(links);

    if (d.next.length) box.appendChild(updateForm(d));

    box.appendChild(el("h3", "sub", "Timeline"));
    var wrap = el("div", "tablewrap");
    var t = el("table", "breakdown");
    var thead = el("thead"), tr = el("tr");
    ["When", "Status", "Place", "Note", "ETA / km", "From"].forEach(function (x) { tr.appendChild(el("th", "", x)); });
    thead.appendChild(tr);
    t.appendChild(thead);
    var tb = el("tbody");
    c.events.slice().reverse().forEach(function (e) {
      var r = el("tr");
      r.appendChild(el("td", "", new Date(e.at).toLocaleString()));
      r.appendChild(el("td", "", labelOf(e.status)));
      r.appendChild(el("td", "", e.place || ""));
      r.appendChild(el("td", "", e.note || ""));
      r.appendChild(el("td", "", [e.eta, e.remainingKm ? e.remainingKm + " km" : ""].filter(Boolean).join(" · ")));
      r.appendChild(el("td", "", e.source + (e.by ? " · " + e.by : "")));
      tb.appendChild(r);
    });
    t.appendChild(tb);
    wrap.appendChild(t);
    box.appendChild(wrap);

    var admin = el("div", "btnrow");
    if (!c.cancelled) {
      var edit = el("button", "btn ghost", "Edit particulars");
      edit.type = "button";
      edit.addEventListener("click", function () { startEdit(c); });
      admin.appendChild(edit);
    }
    [["public", "New customer link"], ["update", "New driver link"]].forEach(function (p) {
      var b = el("button", "btn ghost", p[1]);
      b.type = "button";
      b.addEventListener("click", function () {
        if (!window.confirm("The old " + (p[0] === "public" ? "customer" : "driver") + " link will stop working. Continue?")) return;
        api("POST", "/api/rotate" + q(c.number) + "&which=" + p[0], {}).then(afterWrite("New link made — send it again."), fail);
      });
      admin.appendChild(b);
    });
    if (!c.cancelled && d.next.length) {
      var cancel = el("button", "btn ghost danger", "Cancel this LR");
      cancel.type = "button";
      cancel.addEventListener("click", function () {
        var reason = window.prompt("Why is " + c.number + " being cancelled? The number stays in the book.");
        if (!reason) return;
        api("POST", "/api/cancel" + q(c.number), { reason: reason }).then(afterWrite("Cancelled."), fail);
      });
      admin.appendChild(cancel);
    }
    box.appendChild(admin);
  }

  function labelOf(code) {
    var s = state.statuses.filter(function (x) { return x.code === code; })[0];
    return s ? s.label : code;
  }

  function field(label, input) {
    var f = el("div", "field");
    var l = el("label", "", label);
    l.htmlFor = input.id;
    f.appendChild(l);
    f.appendChild(input);
    return f;
  }
  function input(id, type) {
    var i = el("input");
    i.id = id;
    i.type = type;
    return i;
  }

  function updateForm(d) {
    var form = el("form", "upd");
    form.appendChild(el("h3", "sub", "Record an update from the office"));
    var sel = el("select");
    sel.id = "u-status";
    d.next.forEach(function (s) { var o = el("option", "", s.label); o.value = s.code; sel.appendChild(o); });
    var place = input("u-place", "text"), note = input("u-note", "text"), eta = input("u-eta", "date"), km = input("u-km", "number");
    place.maxLength = note.maxLength = 200;
    km.min = "0";
    var grid = el("div", "row5");
    grid.appendChild(field("Status", sel));
    grid.appendChild(field("Place", place));
    grid.appendChild(field("Note (customer sees it)", note));
    grid.appendChild(field("Expected delivery", eta));
    grid.appendChild(field("Km left", km));
    form.appendChild(grid);
    var go = el("button", "btn primary", "Save update");
    go.type = "submit";
    form.appendChild(go);
    form.addEventListener("submit", function (ev) {
      ev.preventDefault();
      api("POST", "/api/update" + q(d.consignment.number), {
        status: sel.value, place: place.value, note: note.value, eta: eta.value,
        remainingKm: km.value ? parseInt(km.value, 10) : 0
      }).then(afterWrite("Update saved — the customer's page shows it now."), fail);
    });
    return form;
  }

  function afterWrite(message) {
    return function (d) {
      current = d;
      return load().then(function () { drawDetail(); flash(message, "ok"); });
    };
  }
  function fail(e) { flash(e.message, "bad"); }

  /* ---------- book / edit ---------- */

  function readForm(form, attr) {
    var out = {};
    form.querySelectorAll("[" + attr + "]").forEach(function (i) {
      var path = i.getAttribute(attr).split(".");
      var v = i.value;
      if (i.hasAttribute("data-num")) v = v === "" ? 0 : parseInt(v, 10);
      var target = out;
      for (var k = 0; k < path.length - 1; k++) target = target[path[k]] = target[path[k]] || {};
      target[path[path.length - 1]] = v;
    });
    return out;
  }
  function fillForm(form, attr, data) {
    form.querySelectorAll("[" + attr + "]").forEach(function (i) {
      var v = i.getAttribute(attr).split(".").reduce(function (o, k) { return o == null ? undefined : o[k]; }, data);
      i.value = v === undefined || v === null || (i.hasAttribute("data-num") && v === 0) ? "" : v;
    });
  }

  function resetBook() {
    editing = null;
    byId("book-form").reset();
    byId("f-number").disabled = false;
    byId("book-title").textContent = "Book a consignment";
    byId("book-submit").textContent = "Book and make the links";
  }
  function startEdit(c) {
    editing = c.number;
    fillForm(byId("book-form"), "data-k", c);
    byId("f-number").disabled = true;
    byId("book-title").textContent = "Edit " + c.number;
    byId("book-submit").textContent = "Save changes";
    show("book");
  }
  byId("book-reset").addEventListener("click", resetBook);
  byId("book-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var body = readForm(byId("book-form"), "data-k");
    var call = editing ? api("PUT", "/api/consignment" + q(editing), body) : api("POST", "/api/consignments", body);
    var wasEditing = editing;
    call.then(function (d) {
      current = d;
      resetBook();
      return load().then(function () {
        drawDetail();
        show("detail");
        flash(wasEditing ? "Saved." : "Booked " + d.consignment.number + ". Send the customer their link.", "ok");
      });
    }, fail);
  });

  /* ---------- inbox ---------- */

  byId("apply-replies").addEventListener("click", function () {
    api("POST", "/api/replies", { text: byId("replies").value }).then(function (out) {
      var t = byId("reply-results"), body = t.tBodies[0];
      clear(body);
      var applied = 0, errors = 0;
      out.results.forEach(function (r) {
        if (r.outcome === "applied") applied++;
        if (r.outcome === "error") errors++;
        var tr = el("tr", "r-" + r.outcome);
        tr.appendChild(el("td", "", r.line));
        tr.appendChild(el("td", "", r.outcome));
        tr.appendChild(el("td", "", r.number || ""));
        tr.appendChild(el("td", "", r.message + " — " + r.text));
        body.appendChild(tr);
      });
      t.hidden = out.results.length === 0;
      flash(applied + " applied, " + errors + " with a problem.", errors ? "bad" : "ok");
      return load();
    }, fail);
  });

  /* ---------- settings ---------- */

  function drawSettings() {
    fillForm(byId("settings-form"), "data-s", state.settings);
    var body = byId("series").tBodies[0];
    clear(body);
    state.series.forEach(function (s) {
      var tr = el("tr");
      tr.appendChild(el("td", "", s.series || "(no year)"));
      tr.appendChild(el("td", "num", s.count));
      tr.appendChild(el("td", "", s.last ? s.first + "–" + s.last : "—"));
      tr.appendChild(el("td", s.missing.length ? "bad" : "", s.missing.length ? s.missing.join(", ") : "none"));
      tr.appendChild(el("td", "", s.cancelled.length ? s.cancelled.join(", ") : "none"));
      body.appendChild(tr);
    });
  }
  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "/api/settings", readForm(byId("settings-form"), "data-s")).then(function () {
      return load().then(function () { flash("Settings saved. Tracking pages use them now.", "ok"); });
    }, fail);
  });

  load();
})();
