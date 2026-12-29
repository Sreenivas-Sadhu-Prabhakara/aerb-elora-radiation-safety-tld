/* AERB e-LORA radiation safety & TLD register — the local interface.
 *
 * Every rule lives in the Go package behind /api: the tiers, the limits, the
 * gaps, the five-year sums. This file only reads the answers and draws them.
 * Everything is built with createElement and textContent, never innerHTML,
 * so a typed name goes onto the page as text, not markup. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function val(id) { return byId(id).value.trim(); }
  function pad(n) { return (n < 10 ? "0" : "") + n; }
  // "Today" is read at the moment it is needed, never kept from page load.
  function localToday() { var d = new Date(); return d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()); }
  function option(value, label) { var o = el("option", null, label); o.value = String(value); return o; }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body, raw) {
    var opt = { method: method, headers: {} };
    if (raw !== undefined) { opt.body = raw; opt.headers["Content-Type"] = "application/octet-stream"; }
    else if (body !== undefined) { opt.body = JSON.stringify(body); opt.headers["Content-Type"] = "application/json"; }
    return fetch(path, opt).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (p) {
        if (!res.ok) { var e = new Error(p.error || ("the tool answered " + res.status)); e.payload = p; e.status = res.status; throw e; }
        return p;
      });
    });
  }

  function pair(dl, term, value) {
    var d = el("div");
    d.appendChild(el("dt", null, term));
    d.appendChild(el("dd", null, value === "" || value === null || value === undefined ? "—" : value));
    dl.appendChild(d);
  }
  function button(label, fn) {
    var b = el("button", null, label);
    b.type = "button";
    b.addEventListener("click", fn);
    return b;
  }

  var tone = { overdue: "red", d30: "red", d60: "amber", d90: "amber", nodate: "amber", info: "grey", ok: "green" };
  var levelLabel = { overdue: "Overdue / now", d30: "Within 30 days", d60: "Within 60 days", d90: "Within 90 days", nodate: "No date recorded", info: "Note", ok: "More than 90 days" };
  var areaLabel = { licence: "e-LORA licence", qa: "QA test", vault: "Vault", badge: "TLD badge", dose: "Dose" };

  /* ---------- state and tabs ---------- */

  var state = null;
  var current = "board";
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function show(name) {
    current = name;
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    refresh();
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });
  Array.prototype.forEach.call(document.querySelectorAll("[data-print]"), function (b) {
    b.addEventListener("click", function () { window.print(); });
  });

  function refresh() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("vault-dir").textContent = s.vaultDir;
      byId("draft-banner").hidden = !s.draft;
      byId("act-text").textContent = s.settings.actAndRules;
      byId("badge-months").textContent = String(s.settings.badgeMonths);
      drawBoard(); drawMachines(); drawQA(); drawWorkers(); drawTLD(); drawVault(); drawSettings();
      if (current === "doses") loadDoses();
    }).catch(fail);
  }

  function machineName(id) {
    for (var i = 0; i < state.machines.length; i++) if (state.machines[i].id === id) return state.machines[i].name;
    return "unit #" + id;
  }
  function workerById(id) {
    for (var i = 0; i < state.workers.length; i++) if (state.workers[i].id === id) return state.workers[i];
    return null;
  }
  function workerLabel(w) { return w ? w.name + (w.badgeNo ? " (badge " + w.badgeNo + ")" : "") : "unknown worker"; }

  /* ---------- due board ---------- */

  function drawBoard() {
    var b = state.board;
    byId("board-asof").textContent = "As of " + b.asOf + (state.settings.facility ? " · " + state.settings.facility : "") +
      (b.draft ? " · dose verdicts are DRAFT until the limits are confirmed" : "");
    var counts = byId("board-counts");
    clear(counts);
    [["overdue", "red"], ["d30", "red"], ["d60", "amber"], ["d90", "amber"], ["nodate", "amber"], ["ok", "green"]].forEach(function (p) {
      var c = el("div", "c " + p[1]);
      c.appendChild(el("div", "n", b.counts[p[0]] || 0));
      c.appendChild(el("div", "l", levelLabel[p[0]]));
      counts.appendChild(c);
    });
    var host = byId("board-items");
    clear(host);
    if (b.empty) {
      host.appendChild(el("p", "empty", "Nothing is on the register yet, so nothing can be judged. This is not an all-clear: add your X-ray units under X-ray units and your workers under Workers."));
      return;
    }
    b.items.forEach(function (it) {
      var r = el("div", "rec " + tone[it.level]);
      var h = el("div", "head");
      h.appendChild(el("span", "chip " + tone[it.level], levelLabel[it.level]));
      h.appendChild(el("span", "id", areaLabel[it.area] || it.area));
      h.appendChild(el("span", "name", it.subject));
      r.appendChild(h);
      var what = it.what;
      if (it.due) what += " " + it.due + (it.daysLeft < 0 ? " (" + (-it.daysLeft) + " day(s) ago)" : " (" + it.daysLeft + " day(s) left)");
      r.appendChild(el("p", "what", what));
      host.appendChild(r);
    });
  }

  /* ---------- X-ray units ---------- */

  function fillTypes() {
    var sel = byId("m-type");
    if (sel.options.length) return;
    sel.appendChild(option("", "— choose —"));
    Object.keys(state.equipmentTypes).forEach(function (k) { sel.appendChild(option(k, state.equipmentTypes[k])); });
  }

  function drawMachines() {
    fillTypes();
    var host = byId("machine-list");
    clear(host);
    if (!state.machines.length) host.appendChild(el("p", "empty", "No X-ray units yet. Add each unit below, with the licence dates printed on its e-LORA licence."));
    state.machines.forEach(function (m) {
      var r = el("div", "rec" + (m.retired ? " gone" : ""));
      var h = el("div", "head");
      h.appendChild(el("span", "name", m.name));
      h.appendChild(el("span", "id", "#" + m.id + (m.retired ? " · decommissioned " + m.retiredOn : "")));
      r.appendChild(h);
      var dl = el("dl");
      pair(dl, "Make / model", [m.make, m.model].filter(Boolean).join(" "));
      pair(dl, "e-LORA no.", m.licenceNo);
      pair(dl, "Licence issued", m.licenceIssued);
      pair(dl, "Licence expires", m.licenceExpires || "not recorded");
      pair(dl, "Last QA", m.qa.lastQa ? m.qa.lastQa + " (" + m.qa.lastResult + ")" : "none on record");
      pair(dl, "Next QA", m.qa.dueNow ? "now" : m.qa.due);
      r.appendChild(dl);
      r.appendChild(el("p", "what", m.qa.why));
      var acts = el("div", "acts");
      acts.appendChild(button("Edit", function () { loadMachine(m); }));
      acts.appendChild(button("Record QA or repair", function () { show("qa"); byId("q-machine").value = String(m.id); }));
      r.appendChild(acts);
      host.appendChild(r);
    });
  }

  function loadMachine(m) {
    byId("m-id").value = String(m.id);
    byId("m-room").value = m.room; byId("m-type").value = m.type; byId("m-make").value = m.make;
    byId("m-model").value = m.model; byId("m-serial").value = m.serial; byId("m-lic").value = m.licenceNo;
    byId("m-issued").value = m.licenceIssued; byId("m-expires").value = m.licenceExpires;
    byId("m-qa").value = String(m.qaMonths); byId("m-retired").checked = m.retired; byId("m-note").value = m.note;
    byId("machine-form-title").textContent = "Edit unit #" + m.id;
    byId("m-room").focus();
  }
  function resetMachine() {
    byId("machine-form").reset();
    byId("m-id").value = "0";
    byId("machine-form-title").textContent = "Add a unit";
  }
  byId("m-reset").addEventListener("click", resetMachine);
  byId("machine-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = {
      id: Number(val("m-id")), room: val("m-room"), type: val("m-type"), make: val("m-make"), model: val("m-model"),
      serial: val("m-serial"), licenceNo: val("m-lic"), licenceIssued: val("m-issued"), licenceExpires: val("m-expires"),
      qaMonths: Number(val("m-qa") || "0"), retired: byId("m-retired").checked, retiredOn: "", note: val("m-note")
    };
    if (!Number.isInteger(body.qaMonths)) { flash("The QA interval must be a whole number of months.", "bad"); return; }
    api("PUT", "api/machine", body).then(function (m) {
      resetMachine();
      flash("Saved unit #" + m.id + ".", "ok");
      refresh();
    }).catch(fail);
  });

  /* ---------- QA and repairs ---------- */

  function fillMachineSelect(sel, withFacility) {
    var keep = sel.value;
    clear(sel);
    sel.appendChild(option(withFacility ? "0" : "", withFacility ? "The whole facility" : "— choose a unit —"));
    state.machines.forEach(function (m) { sel.appendChild(option(m.id, m.name + (m.retired ? " (decommissioned)" : ""))); });
    sel.value = keep;
    if (sel.selectedIndex < 0) sel.selectedIndex = 0;
  }

  function qaKindChanged() {
    var isQA = byId("q-kind").value === "qa";
    byId("q-result-field").hidden = !isQA;
    if (!isQA) byId("q-result").value = "";
  }
  byId("q-kind").addEventListener("change", qaKindChanged);

  function drawQA() {
    fillMachineSelect(byId("q-machine"), false);
    if (!byId("q-date").value) byId("q-date").value = localToday();
    var host = byId("qa-list");
    clear(host);
    if (!state.machineLog.length) host.appendChild(el("p", "empty", "No QA test or repair recorded yet. A unit with none on record shows on the due board as needing QA now."));
    state.machineLog.slice().reverse().forEach(function (e) {
      var gone = e.supersededBy !== 0;
      var r = el("div", "rec" + (gone ? " gone" : e.kind === "void" ? " amber" : e.result === "fail" ? " red" : ""));
      var h = el("div", "head");
      var label = e.kind === "qa" ? "QA test " + (e.result === "pass" ? "passed" : "failed") : e.kind === "repair" ? "Repair" : "Void";
      h.appendChild(el("span", "name", label));
      h.appendChild(el("span", "id", "#" + e.id + " · " + machineName(e.machineId)));
      r.appendChild(h);
      if (gone) r.appendChild(el("p", "struck", "Replaced by entry #" + e.supersededBy + ": not counted."));
      if (e.supersedes) r.appendChild(el("p", "struck", (e.kind === "void" ? "Cancels" : "Corrects") + " entry #" + e.supersedes + ". Reason: " + e.reason));
      var dl = el("dl");
      if (e.kind !== "void") {
        pair(dl, "Date it happened", e.date);
        pair(dl, "Agency", e.agency);
        pair(dl, "Report ref.", e.reportRef);
      }
      pair(dl, "Recorded at", e.recordedAt.replace("T", " ").replace("Z", " UTC"));
      if (e.note) pair(dl, "Note", e.note);
      r.appendChild(dl);
      if (!gone && e.kind !== "void") {
        var acts = el("div", "acts");
        acts.appendChild(button("Correct this entry", function () { correctQA(e); }));
        r.appendChild(acts);
      }
      host.appendChild(r);
    });
  }

  function correctQA(e) {
    byId("q-supersedes").value = String(e.id);
    byId("q-machine").value = String(e.machineId); byId("q-machine").disabled = true;
    var kind = byId("q-kind");
    if (!kind.querySelector("option[value=void]")) kind.appendChild(option("void", "Cancel the entry (void)"));
    kind.value = e.kind;
    byId("q-date").value = e.date; byId("q-result").value = e.result || "";
    byId("q-agency").value = e.agency; byId("q-ref").value = e.reportRef; byId("q-note").value = e.note;
    byId("q-reason-field").hidden = false; byId("q-reason").value = "";
    byId("q-correcting").hidden = false;
    byId("q-correcting").textContent = "Correcting entry #" + e.id + ". The original stays in the log, marked as replaced.";
    byId("q-submit").textContent = "Record the correction";
    qaKindChanged();
    byId("q-reason").focus();
  }
  function resetQA() {
    var keep = byId("q-machine").value;
    byId("qa-form").reset();
    byId("q-supersedes").value = "0";
    byId("q-machine").disabled = false; byId("q-machine").value = keep;
    var v = byId("q-kind").querySelector("option[value=void]");
    if (v) v.remove();
    byId("q-reason-field").hidden = true; byId("q-correcting").hidden = true;
    byId("q-submit").textContent = "Record it";
    byId("q-date").value = localToday();
    qaKindChanged();
  }
  byId("q-reset").addEventListener("click", resetQA);
  byId("qa-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = {
      machineId: Number(byId("q-machine").value || "0"), kind: val("q-kind"), date: val("q-date"), result: val("q-result"),
      agency: val("q-agency"), reportRef: val("q-ref"), note: val("q-note"),
      supersedes: Number(val("q-supersedes")), reason: val("q-reason")
    };
    if (body.kind === "void") { body.date = ""; body.result = ""; }
    api("POST", "api/machine/event", body).then(function (saved) {
      resetQA();
      flash("Recorded entry #" + saved.id + ".", "ok");
      refresh();
    }).catch(fail);
  });

  /* ---------- workers ---------- */

  function drawWorkers() {
    var host = byId("worker-list");
    clear(host);
    if (!state.workers.length) host.appendChild(el("p", "empty", "No workers yet. Add everyone who wears a TLD badge, from the first month they were monitored here."));
    var twins = {};
    state.lookAlikes.forEach(function (p) { twins[p[0]] = p[1]; twins[p[1]] = p[0]; });
    state.workers.forEach(function (w) {
      var r = el("div", "rec" + (w.endMonth ? " gone" : ""));
      var h = el("div", "head");
      h.appendChild(el("span", "name", w.name));
      h.appendChild(el("span", "id", "#" + w.id + " · " + (w.category === "trainee" ? "apprentice / trainee 16–18" : "radiation worker")));
      r.appendChild(h);
      if (twins[w.id]) r.appendChild(el("p", "struck", "Look-alike name: " + workerLabel(workerById(twins[w.id])) + " was confirmed as a different person. Check doses are on the right row."));
      var dl = el("dl");
      pair(dl, "Badge", w.badgeNo);
      pair(dl, "Role", w.role);
      pair(dl, "Monitored", w.startMonth + " to " + (w.endMonth || "now"));
      if (w.pregnancyDeclared) pair(dl, "Pregnancy declared", w.pregnancyDeclared + (w.pregnancyEnded ? ", ended " + w.pregnancyEnded : ""));
      r.appendChild(dl);
      var acts = el("div", "acts");
      acts.appendChild(button("Edit", function () { loadWorker(w); }));
      acts.appendChild(button("Record a badge or dose", function () { show("tld"); byId("t-worker").value = String(w.id); }));
      r.appendChild(acts);
      host.appendChild(r);
    });
  }

  function loadWorker(w) {
    byId("w-id").value = String(w.id);
    byId("w-name").value = w.name; byId("w-badge").value = w.badgeNo; byId("w-cat").value = w.category;
    byId("w-role").value = w.role; byId("w-start").value = w.startMonth; byId("w-end").value = w.endMonth;
    byId("w-preg").value = w.pregnancyDeclared; byId("w-pregend").value = w.pregnancyEnded; byId("w-note").value = w.note;
    byId("w-distinct-field").hidden = true; byId("w-distinct").checked = false;
    byId("worker-form-title").textContent = "Edit worker #" + w.id;
    byId("w-name").focus();
  }
  function resetWorker() {
    byId("worker-form").reset();
    byId("w-id").value = "0";
    byId("w-distinct-field").hidden = true;
    byId("worker-form-title").textContent = "Add a worker";
  }
  byId("w-reset").addEventListener("click", resetWorker);
  // A different name is a different question: the "different people" tick does not carry over.
  byId("w-name").addEventListener("input", function () { byId("w-distinct").checked = false; byId("w-distinct-field").hidden = true; });
  byId("worker-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = { worker: {
      id: Number(val("w-id")), name: val("w-name"), badgeNo: val("w-badge"), category: val("w-cat"), role: val("w-role"),
      startMonth: val("w-start"), endMonth: val("w-end"), pregnancyDeclared: val("w-preg"), pregnancyEnded: val("w-pregend"), note: val("w-note")
    }, distinct: byId("w-distinct").checked };
    api("PUT", "api/worker", body).then(function (out) {
      resetWorker();
      flash("Saved worker #" + out.worker.id + "." + (out.notes.length ? " " + out.notes.join(" ") : ""), "ok");
      refresh();
    }).catch(function (err) {
      if (err.payload && err.payload.lookAlike) byId("w-distinct-field").hidden = false;
      fail(err);
    });
  });

  /* ---------- TLD log ---------- */

  function monthAdd(ym, n) {
    var y = Number(ym.slice(0, 4)), m = Number(ym.slice(5, 7)) - 1 + n;
    y += Math.floor(m / 12); m = ((m % 12) + 12) % 12;
    return y + "-" + pad(m + 1);
  }
  function periodLabel(start, months) { return months <= 1 ? start : start + " to " + monthAdd(start, months - 1); }

  function fillPeriods() {
    var sel = byId("t-period"), keep = sel.value, months = state.settings.badgeMonths;
    clear(sel);
    sel.appendChild(option("", "— choose a period —"));
    var earliest = state.currentPeriod;
    state.workers.forEach(function (w) { if (w.startMonth && w.startMonth < earliest) earliest = w.startMonth; });
    var p = monthAdd(state.currentPeriod, months);
    for (var i = 0; i < 121 && p >= monthAdd(earliest, -(months - 1)); i++) {
      var tag = p === state.currentPeriod ? " (current)" : p > state.currentPeriod ? " (next)" : "";
      sel.appendChild(option(p, periodLabel(p, months) + tag));
      p = monthAdd(p, -months);
    }
    sel.value = keep;
    if (sel.selectedIndex < 0) sel.selectedIndex = 0;
  }

  function fillWorkerSelects() {
    [["t-worker", "— choose a worker —"], ["t-filter", "Everyone"]].forEach(function (p) {
      var sel = byId(p[0]), keep = sel.value;
      clear(sel);
      sel.appendChild(option(p[0] === "t-filter" ? "all" : "", p[1]));
      state.workers.forEach(function (w) { sel.appendChild(option(w.id, workerLabel(w))); });
      sel.value = keep;
      if (sel.selectedIndex < 0) sel.selectedIndex = 0;
    });
  }

  var dateLabels = { issued: "Date the badge was handed out", returned: "Date it was sent back", dose: "Date on the dose report", void: "Date" };

  function tldKindChanged() {
    var kind = byId("t-kind").value;
    byId("t-result-field").hidden = kind !== "dose";
    byId("t-date-label").textContent = dateLabels[kind] || "Date";
    if (kind !== "dose") byId("t-result").value = "";
    tldResultChanged();
  }
  function tldResultChanged() {
    var on = byId("t-kind").value === "dose" && byId("t-result").value === "reported";
    byId("t-doses").hidden = !on;
    // Figures typed for one result never carry over to another.
    if (!on) ["t-wb", "t-skin", "t-lens", "t-ext"].forEach(function (id) { byId(id).value = ""; });
  }
  byId("t-kind").addEventListener("change", tldKindChanged);
  byId("t-result").addEventListener("change", tldResultChanged);
  byId("t-filter").addEventListener("change", function () { drawTLDList(); });

  function drawTLD() {
    fillWorkerSelects();
    fillPeriods();
    if (!byId("t-date").value) byId("t-date").value = localToday();
    tldKindChanged();
    drawTLDList();
  }

  var resultLabel = { reported: "dose reported", bdl: "below detection limit (counted as 0)", lost: "badge lost / not read: dose unknown" };

  function drawTLDList() {
    var host = byId("tld-list"), filter = byId("t-filter").value;
    clear(host);
    var rows = state.badges.filter(function (b) { return filter === "all" || String(b.workerId) === filter; });
    if (!rows.length) host.appendChild(el("p", "empty", "Nothing recorded yet. A worker with no dose on record for an ended period shows on the due board, and their totals read as incomplete."));
    rows.slice().reverse().forEach(function (b) {
      var gone = b.supersededBy !== 0;
      var cls = gone ? " gone" : b.kind === "void" ? " amber" : b.result === "lost" ? " amber" : "";
      var r = el("div", "rec" + cls);
      var h = el("div", "head");
      var title = b.kind === "issued" ? "Badge issued" : b.kind === "returned" ? "Badge sent back" : b.kind === "dose" ? "Dose: " + resultLabel[b.result] : "Void";
      h.appendChild(el("span", "name", title));
      h.appendChild(el("span", "id", "#" + b.id + " · " + workerLabel(workerById(b.workerId)) + " · " + b.period));
      r.appendChild(h);
      if (gone) r.appendChild(el("p", "struck", "Replaced by entry #" + b.supersededBy + ": not counted."));
      if (b.supersedes) r.appendChild(el("p", "struck", (b.kind === "void" ? "Cancels" : "Corrects") + " entry #" + b.supersedes + ". Reason: " + b.reason));
      var dl = el("dl");
      if (b.kind === "dose" && b.result === "reported") {
        pair(dl, "Whole body", b.wholeBody + " mSv");
        pair(dl, "Skin", b.skin === null ? "not reported" : b.skin + " mSv");
        pair(dl, "Eye lens", b.lens === null ? "not reported" : b.lens + " mSv");
        pair(dl, "Hands / feet", b.extremity === null ? "not reported" : b.extremity + " mSv");
      }
      if (b.kind !== "void") pair(dl, dateLabels[b.kind], b.date);
      pair(dl, "Recorded at", b.recordedAt.replace("T", " ").replace("Z", " UTC"));
      pair(dl, "Category when recorded", b.category);
      if (b.reportRef) pair(dl, "Reference", b.reportRef);
      if (b.note) pair(dl, "Note", b.note);
      r.appendChild(dl);
      if (!gone && b.kind !== "void") {
        var acts = el("div", "acts");
        acts.appendChild(button("Correct this entry", function () { correctTLD(b); }));
        r.appendChild(acts);
      }
      host.appendChild(r);
    });
  }

  function correctTLD(b) {
    resetTLD();
    byId("t-supersedes").value = String(b.id);
    var kind = byId("t-kind");
    kind.appendChild(option("void", "Cancel the entry (void)"));
    kind.value = b.kind;
    Array.prototype.forEach.call(kind.options, function (o) { o.disabled = o.value !== b.kind && o.value !== "void"; });
    byId("t-worker").value = String(b.workerId); byId("t-worker").disabled = true;
    tldKindChanged();
    if (!byId("t-period").querySelector('option[value="' + b.periodStart + '"]')) byId("t-period").appendChild(option(b.periodStart, periodLabel(b.periodStart, b.periodMonths)));
    byId("t-period").value = b.periodStart;
    byId("t-date").value = b.date;
    byId("t-result").value = b.result || "";
    tldResultChanged();
    if (b.result === "reported") {
      byId("t-wb").value = b.wholeBody;
      byId("t-skin").value = b.skin || ""; byId("t-lens").value = b.lens || ""; byId("t-ext").value = b.extremity || "";
    }
    byId("t-ref").value = b.reportRef; byId("t-note").value = b.note;
    byId("t-reason-field").hidden = false;
    byId("t-correcting").hidden = false;
    byId("t-correcting").textContent = "Correcting entry #" + b.id + " (" + workerLabel(workerById(b.workerId)) + ", " + b.period + "). The original stays in the log, marked as replaced.";
    byId("t-submit").textContent = "Record the correction";
    byId("t-reason").focus();
  }

  function resetTLD() {
    var keepWorker = byId("t-worker").disabled ? "" : byId("t-worker").value;
    byId("tld-form").reset();
    byId("t-supersedes").value = "0";
    var v = byId("t-kind").querySelector("option[value=void]");
    if (v) v.remove();
    Array.prototype.forEach.call(byId("t-kind").options, function (o) { o.disabled = false; });
    byId("t-worker").disabled = false; byId("t-worker").value = keepWorker;
    byId("t-reason-field").hidden = true; byId("t-correcting").hidden = true;
    byId("t-submit").textContent = "Record it";
    byId("t-date").value = localToday();
    tldKindChanged();
  }
  byId("t-reset").addEventListener("click", resetTLD);

  byId("tld-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var kind = val("t-kind"), result = val("t-result");
    var opt = function (id) { var v = val(id); return v === "" ? null : v; };
    var body = {
      kind: kind, workerId: Number(byId("t-worker").value || "0"), periodStart: val("t-period"), date: kind === "void" ? "" : val("t-date"),
      result: kind === "dose" ? result : "", wholeBody: "0", lens: null, skin: null, extremity: null,
      reportRef: val("t-ref"), note: val("t-note"), supersedes: Number(val("t-supersedes")), reason: val("t-reason")
    };
    if (kind === "dose" && result === "reported") {
      if (val("t-wb") === "") { flash("Type the whole-body dose in mSv. If the report shows 0, type 0; if it says below detection limit, choose that instead.", "bad"); return; }
      body.wholeBody = val("t-wb"); body.lens = opt("t-lens"); body.skin = opt("t-skin"); body.extremity = opt("t-ext");
    }
    api("POST", "api/badge", body).then(function (saved) {
      resetTLD();
      flash("Recorded entry #" + saved.id + " for " + workerLabel(workerById(saved.workerId)) + ", " + periodLabel(saved.periodStart, saved.periodMonths) +
        (saved.kind === "dose" && saved.result === "reported" ? ": " + saved.wholeBody + " mSv whole body." : "."), "ok");
      refresh();
    }).catch(fail);
  });

  /* ---------- doses against limits ---------- */

  function fillYears() {
    var sel = byId("d-year");
    if (sel.options.length) return;
    var y = Number(state.today.slice(0, 4));
    for (var i = 0; i < 10; i++) sel.appendChild(option(y - i, String(y - i)));
    sel.addEventListener("change", loadDoses);
  }

  var statusWord = { over: "OVER", within: "Not exceeded", incomplete: "Cannot tell" };

  function loadDoses() {
    fillYears();
    byId("dose-source").textContent = "Limits used, from your Settings: " + state.sources.doseLimits + ". The December 2025 guide this is read from is for X-ray equipment used in research, education, inspection and analysis: the limits are AERB's general limits, cited as such, not a medical X-ray guide.";
    api("GET", "api/doses?year=" + encodeURIComponent(byId("d-year").value)).then(function (d) {
      var host = byId("dose-list");
      clear(host);
      if (!d.summaries.length) { host.appendChild(el("p", "empty", "No worker was monitored here in " + d.year + ", so there is nothing to judge. This is not an all-clear.")); return; }
      d.summaries.forEach(function (s) {
        var t = s.worst === "over" ? "red" : s.worst === "incomplete" ? "amber" : "green";
        var r = el("div", "rec " + t);
        var h = el("div", "head");
        h.appendChild(el("span", "chip " + t, statusWord[s.worst]));
        h.appendChild(el("span", "name", s.name + (s.badgeNo ? " (badge " + s.badgeNo + ")" : "")));
        h.appendChild(el("span", "id", d.year + " · judged as " + (s.category === "trainee" ? "apprentice / trainee 16–18" : "radiation worker")));
        if (s.draft) h.appendChild(el("span", "draft-stamp", "DRAFT"));
        r.appendChild(h);
        if (s.categoryNote) r.appendChild(el("p", "struck", s.categoryNote));
        var periods = s.periods.map(function (p) { return p.period + ": " + (p.result === "lost" ? "lost" : p.wholeBody + (p.result === "bdl" ? " (BDL)" : "")); });
        r.appendChild(el("p", "periods", periods.length ? "Whole body by period (mSv) — " + periods.join(" · ") : "No dose records in this year."));
        var ul = el("ul", "checks");
        s.checks.concat(s.pregnancy ? [s.pregnancy] : []).forEach(function (c) {
          var li = el("li", c.status);
          li.appendChild(el("span", "cname", c.name));
          li.appendChild(el("span", "verdict", statusWord[c.status] + " — " + c.text));
          ul.appendChild(li);
        });
        r.appendChild(ul);
        host.appendChild(r);
      });
    }).catch(fail);
  }

  /* ---------- vault ---------- */

  function drawVault() {
    var kinds = byId("v-kind");
    if (!kinds.options.length) {
      kinds.appendChild(option("", "— choose —"));
      Object.keys(state.vaultKinds).forEach(function (k) { kinds.appendChild(option(k, state.vaultKinds[k])); });
    }
    fillMachineSelect(byId("v-machine"), true);
    var host = byId("vault-list");
    clear(host);
    if (!state.vault.length) host.appendChild(el("p", "empty", "Nothing filed yet."));
    state.vault.slice().reverse().forEach(function (v) {
      var bad = v.integrity !== "ok";
      var r = el("div", "rec" + (bad ? " red" : v.retired ? " gone" : ""));
      var h = el("div", "head");
      if (bad) h.appendChild(el("span", "chip red", "FILE " + v.integrity.toUpperCase()));
      h.appendChild(el("span", "name", v.kindLabel + ": " + v.title));
      h.appendChild(el("span", "id", "#" + v.id + " · " + (v.machineId ? machineName(v.machineId) : "whole facility")));
      r.appendChild(h);
      if (v.retired) r.appendChild(el("p", "struck", "Retired " + v.retiredAt.slice(0, 10) + ": " + v.retiredWhy));
      var dl = el("dl");
      pair(dl, "Reference", v.refNo);
      pair(dl, "Issued", v.issuedOn);
      pair(dl, "Expires", v.expiresOn || "no expiry recorded");
      pair(dl, "Size", Math.max(1, Math.round(v.size / 1024)) + " KB, " + v.ext.slice(1).toUpperCase());
      pair(dl, "SHA-256", v.sha256.slice(0, 16) + "…");
      r.appendChild(dl);
      var acts = el("div", "acts");
      if (!bad) {
        var a = el("a", null, "Download");
        a.href = "api/vault/file?id=" + v.id;
        acts.appendChild(a);
      }
      if (!v.retired) acts.appendChild(button("Retire", function () {
        var why = window.prompt("Why is this document retired? e.g. replaced by the renewed certificate");
        if (!why) return;
        api("POST", "api/vault/retire", { id: v.id, why: why }).then(function () { flash("Retired document #" + v.id + ". The file is kept.", "ok"); refresh(); }).catch(fail);
      }));
      r.appendChild(acts);
      host.appendChild(r);
    });
  }

  byId("vault-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var file = byId("v-file").files[0];
    if (!file) { flash("Choose the file to file.", "bad"); return; }
    if (file.size > 20 * 1024 * 1024) { flash("That file is over 20 MB.", "bad"); return; }
    var q = new URLSearchParams({ kind: val("v-kind"), title: val("v-title"), machineId: byId("v-machine").value || "0",
      refNo: val("v-ref"), issuedOn: val("v-issued"), expiresOn: val("v-expires"), note: val("v-note"), filename: file.name });
    api("POST", "api/vault?" + q.toString(), undefined, file).then(function (doc) {
      byId("vault-form").reset();
      flash("Filed document #" + doc.id + " (SHA-256 " + doc.sha256.slice(0, 12) + "…).", "ok");
      refresh();
    }).catch(fail);
  });

  /* ---------- settings ---------- */

  var limitFields = [
    ["workerYear", "Worker: whole body, any one year"], ["workerFiveYear", "Worker: whole body, any five consecutive years"],
    ["workerLens", "Worker: lens of the eye, a year"], ["workerSkin", "Worker: skin, a year"], ["workerExtremity", "Worker: hands and feet, a year"],
    ["traineeYear", "Trainee 16–18: whole body, a year"], ["traineeLens", "Trainee 16–18: lens of the eye, a year"],
    ["traineeSkin", "Trainee 16–18: skin, a year"], ["traineeExtremity", "Trainee 16–18: hands and feet, a year"],
    ["pregnancy", "Declared pregnancy: rest of the pregnancy"]
  ];

  function drawLimits(limits) {
    var host = byId("limits");
    clear(host);
    limitFields.forEach(function (f) {
      var d = el("div", "field");
      var lab = el("label", null, f[1]);
      lab.htmlFor = "lim-" + f[0];
      var differs = limits[f[0]] !== state.defaults.limits[f[0]];
      lab.appendChild(el("span", "src", differs ? "changed from AERB's " + state.defaults.limits[f[0]] + " — your own figure" : "AERB's figure"));
      d.appendChild(lab);
      var inp = el("input");
      inp.type = "text"; inp.inputMode = "decimal"; inp.id = "lim-" + f[0]; inp.value = limits[f[0]];
      d.appendChild(inp);
      host.appendChild(d);
    });
  }

  function drawSettings() {
    var s = state.settings;
    if (document.activeElement && byId("settings-form").contains(document.activeElement)) return;
    byId("s-facility").value = s.facility; byId("s-rso").value = s.rso; byId("s-act").value = s.actAndRules;
    byId("s-badge").value = String(s.badgeMonths); byId("s-qa").value = String(s.qaMonths);
    byId("limits-source").textContent = "Source: " + state.sources.doseLimits + ". QA interval source: " + state.sources.qa + ".";
    drawLimits(s.limits);
    byId("confirm-state").textContent = s.limitsConfirmedOn
      ? "Confirmed on " + s.limitsConfirmedOn + " by " + s.limitsConfirmedBy + ". Changing any limit clears this."
      : "Not confirmed. Until someone checks these figures against the current AERB documents and confirms them here, every dose verdict is stamped DRAFT.";
    var host = byId("change-list");
    clear(host);
    if (!state.changes.length) host.appendChild(el("p", null, "No changes yet."));
    state.changes.slice().reverse().forEach(function (c) {
      var p = el("p");
      p.appendChild(el("time", null, c.at.replace("T", " ").replace("Z", " UTC")));
      p.appendChild(document.createTextNode(c.what));
      host.appendChild(p);
    });
  }

  byId("s-defaults").addEventListener("click", function () {
    drawLimits(state.defaults.limits);
    byId("s-qa").value = String(state.defaults.qaMonths);
    flash("AERB's figures are back in the form. Nothing is saved until you press Save settings.", "ok");
  });

  byId("settings-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var limits = {};
    limitFields.forEach(function (f) { limits[f[0]] = val("lim-" + f[0]); });
    var body = {
      facility: val("s-facility"), rso: val("s-rso"), actAndRules: val("s-act"), limits: limits,
      limitsConfirmedOn: "", limitsConfirmedBy: "", badgeMonths: Number(byId("s-badge").value), qaMonths: Number(val("s-qa"))
    };
    api("PUT", "api/settings", body).then(function () {
      document.activeElement.blur();
      flash("Settings saved. Every change is in the change log below.", "ok");
      refresh();
    }).catch(fail);
  });

  byId("confirm-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("POST", "api/settings/confirm", { by: val("c-by") }).then(function () {
      byId("confirm-form").reset();
      flash("Limits confirmed. The DRAFT stamp is off until a limit changes.", "ok");
      refresh();
    }).catch(fail);
  });

  refresh();
})();
