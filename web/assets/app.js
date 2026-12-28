/* Textile ZLD & CETP effluent compliance log — the local interface.
   Talks only to this binary on the loopback address. Everything is built with
   createElement and textContent, so no value from the register is ever parsed
   as markup and the page's strict policy stays strict. */
(function () {
  "use strict";

  var state = null;
  var rows = [];
  var summary = null;

  function el(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = el("flash");
    box.textContent = message;
    if (level) { box.setAttribute("data-level", level); } else { box.removeAttribute("data-level"); }
    box.hidden = !message;
  }

  function api(method, path, body) {
    var init = { method: method, headers: { "Accept": "application/json" } };
    if (body !== undefined) {
      init.headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    return fetch(path, init).then(function (response) {
      return response.text().then(function (text) {
        var payload = null;
        try { payload = text ? JSON.parse(text) : null; } catch (e) { payload = null; }
        if (!response.ok) {
          var message = payload && payload.error ? payload.error : ("the tool answered " + response.status);
          throw new Error(message);
        }
        return payload;
      });
    });
  }

  function node(tag, className, text) {
    var n = document.createElement(tag);
    if (className) { n.className = className; }
    if (text !== undefined && text !== null) { n.textContent = text; }
    return n;
  }

  function cell(row, className, text) {
    var td = node("td", className, text);
    row.appendChild(td);
    return td;
  }

  function chip(text, tone) {
    return node("span", "chip " + tone, text);
  }

  function clear(parent) { while (parent.firstChild) { parent.removeChild(parent.firstChild); } }

  function value(id) { return el(id).value.trim(); }

  // ---------- tabs ----------

  function showTab(name) {
    var buttons = document.querySelectorAll(".tabs button");
    for (var i = 0; i < buttons.length; i++) {
      buttons[i].setAttribute("aria-pressed", buttons[i].getAttribute("data-tab") === name ? "true" : "false");
    }
    var panels = document.querySelectorAll(".panel");
    for (var j = 0; j < panels.length; j++) {
      panels[j].hidden = panels[j].id !== "panel-" + name;
    }
  }

  // ---------- state ----------

  function loadState() {
    return api("GET", "/api/state").then(function (payload) {
      state = payload;
      renderState();
      return payload;
    });
  }

  function renderState() {
    el("data-file").textContent = state.dataFile;
    el("layout-notice").textContent = state.layoutNotice;
    el("export-columns").textContent = state.exportColumns.join(" · ");
    el("sibling-link").href = state.siblingTool;

    var pointSelect = el("point");
    var limitPoint = el("limit-point");
    var chosen = pointSelect.value;
    clear(pointSelect);
    clear(limitPoint);
    var every = node("option", null, "every monitoring point");
    every.value = "";
    limitPoint.appendChild(every);
    state.points.forEach(function (point) {
      var option = node("option", null, point.label + " (" + point.id + ")");
      option.value = point.id;
      pointSelect.appendChild(option);
      limitPoint.appendChild(option.cloneNode(true));
    });
    if (chosen) { pointSelect.value = chosen; }
    if (!pointSelect.value && state.points.length) { pointSelect.value = state.points[0].id; }

    el("no-points").hidden = state.points.length > 0;
    el("register-body").hidden = state.points.length === 0;

    renderLimits();
    renderConsents();
    renderPoints();
    renderRules();

    var unit = state.unit || {};
    el("unit-name").value = unit.name || "";
    el("unit-cluster").value = unit.cluster || "";
    el("unit-cetp").value = unit.cetp || "";
    el("unit-board").value = unit.board || "";
    el("unit-address").value = unit.address || "";
    el("unit-note").value = unit.note || "";
  }

  function renderRules() {
    var box = el("rules");
    clear(box);
    var list = node("dl");
    state.rules.forEach(function (rule) {
      list.appendChild(node("dt", null, rule.name));
      list.appendChild(node("dd", null, rule.note));
    });
    box.appendChild(list);
  }

  // ---------- the register ----------

  function monthValue() {
    var month = el("month").value;
    if (month) { return month; }
    var today = state ? state.today : "";
    return today ? today.slice(0, 7) : "";
  }

  function loadRegister() {
    var point = el("point").value;
    var month = monthValue();
    if (!point || !month) { return Promise.resolve(); }
    return api("GET", "/api/register?point=" + encodeURIComponent(point) + "&month=" + encodeURIComponent(month))
      .then(function (payload) {
        rows = payload.rows;
        summary = payload.summary;
        renderRegister(payload.unconfirmedLimits || []);
      })
      .catch(function (err) { flash(err.message, "bad"); });
  }

  function countTile(label, number, tone) {
    var box = node("div", "c" + (tone ? " " + tone : ""));
    box.appendChild(node("div", "n", String(number)));
    box.appendChild(node("div", "l", label));
    return box;
  }

  function renderRegister(unconfirmed) {
    var counts = el("counts");
    clear(counts);
    counts.appendChild(countTile("days with NO reading", summary.missing, summary.missing > 0 ? "gap" : "gap clear"));
    counts.appendChild(countTile("days logged", summary.logged, "green"));
    counts.appendChild(countTile("logged late", summary.loggedLate, summary.loggedLate > 0 ? "amber" : null));
    counts.appendChild(countTile("excursions", summary.excursions, summary.excursions > 0 ? "red" : null));
    counts.appendChild(countTile("no verdict yet", summary.unconfirmed, summary.unconfirmed > 0 ? "amber" : null));
    counts.appendChild(countTile("corrections", summary.corrections, null));
    counts.appendChild(countTile("not required", summary.notRequired, null));

    var gapbox = el("gapbox");
    if (summary.missing > 0) {
      gapbox.hidden = false;
      el("gapbox-head").textContent = summary.missing + (summary.missing === 1 ? " day has no reading at all" : " days have no reading at all");
      el("gapdates").textContent = summary.missingDates.join("  ·  ");
    } else {
      gapbox.hidden = true;
    }

    var blocking = el("blocking");
    if (unconfirmed.length > 0) {
      blocking.hidden = false;
      blocking.textContent = unconfirmed.length + " limit(s) are still unconfirmed against the consent document, so no excursion verdict is given against them: " +
        unconfirmed.map(function (l) { return l.id + " (" + l.consentRef + ")"; }).join("; ") + ". Confirm them under Consented limits.";
    } else {
      blocking.hidden = true;
    }

    var body = el("register-table").querySelector("tbody");
    clear(body);
    rows.forEach(function (row) { body.appendChild(registerRow(row)); });
  }

  function readingOf(row, quantity) {
    if (!row.entry) { return ""; }
    for (var i = 0; i < row.entry.readings.length; i++) {
      if (row.entry.readings[i].quantity === quantity) { return row.entry.readings[i].value; }
    }
    return "—";
  }

  function verdictTone(verdict) {
    if (verdict === "missing" || verdict === "excursion") { return "red"; }
    if (verdict === "unconfirmed" || verdict === "no-limit") { return "amber"; }
    if (verdict === "within") { return "green"; }
    return "grey";
  }

  function verdictLabel(verdict) {
    switch (verdict) {
      case "missing": return "MISSING";
      case "excursion": return "EXCURSION";
      case "unconfirmed": return "NO VERDICT — limit unconfirmed";
      case "no-limit": return "no limit recorded";
      case "within": return "within limit";
      default: return "not required";
    }
  }

  function registerRow(row) {
    var tr = document.createElement("tr");
    if (row.status === "missing") { tr.className = "missing"; }
    else if (row.status === "not-required") { tr.className = "notreq"; }
    else if (row.verdict === "excursion") { tr.className = "excursion"; }

    cell(tr, "day", row.date);

    if (row.status === "missing") {
      cell(tr, null, "").appendChild(chip("MISSING", "red"));
      var gap = cell(tr, "gapcell", "NO READING RECORDED FOR THIS DAY");
      gap.colSpan = 3;
      cell(tr, "verdict", "").appendChild(chip("MISSING", "red"));
      cell(tr, null, "—");
      cell(tr, null, "—");
      return tr;
    }

    if (row.status === "not-required") {
      cell(tr, null, "").appendChild(chip("not required", "grey"));
      var why = cell(tr, null, row.why);
      why.colSpan = 3;
      cell(tr, "verdict", "—");
      cell(tr, null, "—");
      cell(tr, null, "—");
      return tr;
    }

    cell(tr, null, "").appendChild(chip("logged", "green"));
    cell(tr, "num", readingOf(row, "ph"));
    cell(tr, "num", readingOf(row, "flow"));
    cell(tr, "num", readingOf(row, "tds"));

    var verdictCell = cell(tr, "verdict", "");
    verdictCell.appendChild(chip(verdictLabel(row.verdict), verdictTone(row.verdict)));
    if (row.flags && row.flags.length) {
      var findings = node("ul", "findings");
      row.flags.forEach(function (flag) {
        var tone = flag.verdict === "excursion" ? "bad" : (flag.verdict === "within" ? "" : "warn");
        findings.appendChild(node("li", tone, flag.rule));
      });
      verdictCell.appendChild(findings);
    }
    if (row.missingParams && row.missingParams.length) {
      verdictCell.appendChild(node("span", "sub2", "not measured this day: " + row.missingParams.join(", ")));
    }

    var logged = cell(tr, null, "");
    if (row.loggedLate) {
      logged.appendChild(chip("logged late", "amber"));
      logged.appendChild(node("span", "sub2", "written " + row.lateDays + " day(s) after the reading date"));
    } else {
      logged.appendChild(node("span", "sub2", "on the day"));
    }

    var entryCell = cell(tr, "mono", "#" + row.entry.seq);
    entryCell.appendChild(node("span", "sub2", row.entry.operator));
    if (row.superseded && row.superseded.length) {
      entryCell.appendChild(node("span", "sub2", "supersedes #" + row.superseded.map(function (e) { return e.seq; }).join(", #")));
    }
    return tr;
  }

  // ---------- logging a reading ----------

  function checkLate() {
    var warn = el("latewarn");
    var date = el("entry-date").value;
    if (!date || !state) { warn.hidden = true; return; }
    if (date < state.today) {
      var days = Math.round((Date.parse(state.today) - Date.parse(date)) / 86400000);
      warn.hidden = false;
      warn.textContent = "This reading date is " + days + " day(s) before today. The entry will be recorded now and marked LOGGED LATE on the register and on every export. That mark cannot be removed.";
    } else {
      warn.hidden = true;
    }
  }

  function submitEntry(event) {
    event.preventDefault();
    var readings = [
      { quantity: "ph", value: value("entry-ph") },
      { quantity: "flow", value: value("entry-flow") },
      { quantity: "tds", value: value("entry-tds") }
    ];
    var body = {
      point: el("point").value,
      readingDate: el("entry-date").value,
      sampleTime: value("entry-time"),
      readings: readings,
      meterNote: value("entry-meter"),
      operator: value("entry-operator"),
      remark: value("entry-remark"),
      supersedes: parseInt(el("entry-supersedes").value, 10) || 0,
      reason: value("entry-reason")
    };
    api("POST", "/api/entry", body).then(function (result) {
      flash(result.note, result.loggedLate ? "warn" : "ok");
      renderEntryResult(result);
      el("entry-ph").value = "";
      el("entry-flow").value = "";
      el("entry-tds").value = "";
      el("entry-meter").value = "";
      el("entry-remark").value = "";
      el("entry-supersedes").value = "";
      el("entry-reason").value = "";
      return loadState().then(loadRegister);
    }).catch(function (err) {
      flash(err.message, "bad");
      renderEntryResult(null);
    });
  }

  function renderEntryResult(result) {
    var box = el("entry-result");
    clear(box);
    if (!result) { return; }
    var tone = result.verdict === "excursion" ? "bad" : (result.verdict === "within" ? "ok" : "");
    var panel = node("div", "verdictbox " + tone);
    panel.appendChild(node("div", "k", "entry " + result.entry.seq + " · recorded " + result.entry.recordedAt));
    panel.appendChild(node("div", "v", verdictLabel(result.verdict)));
    result.flags.forEach(function (flag) { panel.appendChild(node("p", null, flag.rule)); });
    var hash = node("p", null, "chain hash ");
    hash.appendChild(node("code", null, result.entry.hash));
    panel.appendChild(hash);
    box.appendChild(panel);
  }

  // ---------- limits ----------

  function renderLimits() {
    var body = el("limits-table").querySelector("tbody");
    clear(body);
    el("limits-empty").hidden = state.limits.length > 0;
    state.limits.forEach(function (limit) {
      var tr = document.createElement("tr");
      cell(tr, "mono", limit.point || "every point");
      cell(tr, null, limit.quantity === "ph" ? "pH" : (limit.quantity === "flow" ? "Flow (m³)" : "TDS (mg/L)"));
      cell(tr, null, limit.bound === "min" ? "minimum" : "maximum");
      cell(tr, "num", limit.value);
      var ref = cell(tr, null, limit.consentRef);
      if (limit.clause) { ref.appendChild(node("span", "sub2", limit.clause)); }
      cell(tr, "mono", limit.effectiveFrom || "from the start");
      var confirmCell = cell(tr, null, "");
      if (limit.confirmed) {
        confirmCell.appendChild(chip("confirmed", "green"));
        confirmCell.appendChild(node("span", "sub2", "by " + limit.confirmedBy));
      } else {
        confirmCell.appendChild(chip("UNCONFIRMED — no verdict", "amber"));
      }
      var acts = cell(tr, "acts", "");
      if (!limit.confirmed) {
        var confirmButton = node("button", null, "Confirm");
        confirmButton.type = "button";
        confirmButton.addEventListener("click", function () { confirmLimit(limit.id); });
        acts.appendChild(confirmButton);
        var removeButton = node("button", "danger", "Delete");
        removeButton.type = "button";
        removeButton.addEventListener("click", function () { removeLimit(limit.id); });
        acts.appendChild(removeButton);
      }
      body.appendChild(tr);
    });
  }

  function confirmLimit(id) {
    var by = value("confirm-by");
    if (!by) {
      flash("Put your name in the confirmation box first: a confirmation records who read the figure back against the consent document.", "bad");
      showTab("limits");
      el("confirm-by").focus();
      return;
    }
    api("POST", "/api/limit/confirm", { id: id, by: by }).then(function (payload) {
      state = payload;
      renderState();
      flash("Limit " + id + " confirmed against the consent document. Verdicts will now be given against it.", "ok");
      return loadRegister();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function removeLimit(id) {
    api("DELETE", "/api/limit?id=" + encodeURIComponent(id)).then(function (payload) {
      state = payload;
      renderState();
      flash("Limit " + id + " removed.", null);
      return loadRegister();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function submitLimit(event) {
    event.preventDefault();
    var body = {
      id: "",
      point: el("limit-point").value,
      quantity: el("limit-quantity").value,
      bound: el("limit-bound").value,
      value: value("limit-value"),
      consentRef: value("limit-ref"),
      clause: value("limit-clause"),
      effectiveFrom: el("limit-from").value,
      note: value("limit-note")
    };
    api("PUT", "/api/limit", body).then(function (payload) {
      state = payload;
      renderState();
      flash("Limit added, UNCONFIRMED. No verdict will be given against it until somebody confirms the figure against the consent document.", "warn");
      el("limit-value").value = "";
      el("limit-clause").value = "";
      el("limit-note").value = "";
      return loadRegister();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  // ---------- consents ----------

  function renderConsents() {
    var body = el("consents-table").querySelector("tbody");
    clear(body);
    el("consents-empty").hidden = state.consents.length > 0;
    state.consents.forEach(function (consent) {
      var tr = document.createElement("tr");
      cell(tr, "mono", consent.reference);
      cell(tr, null, consent.kindLabel);
      cell(tr, null, consent.authority || "—");
      cell(tr, "mono", consent.validFrom || "—");
      cell(tr, "mono", consent.untilCancelled ? "until cancelled" : (consent.validTo || "not recorded"));
      var stateCell = cell(tr, null, "");
      if (consent.untilCancelled) {
        stateCell.appendChild(chip("until cancelled", "green"));
        stateCell.appendChild(node("span", "sub2", "its limits apply until the Board amends or cancels it"));
      } else if (!consent.hasExpiry) {
        stateCell.appendChild(chip("no expiry recorded", "grey"));
      } else if (consent.datePassed) {
        stateCell.appendChild(chip("printed date passed", "amber"));
        stateCell.appendChild(node("span", "sub2", "not lapsed: since 27 January 2026 a Consent to Operate stays valid until cancelled, so its limits still apply. Confirm with the Board."));
      } else if (consent.lapsed) {
        stateCell.appendChild(chip("LAPSED", "red"));
        stateCell.appendChild(node("span", "sub2", "the limits read off it may no longer be the ones that apply"));
      } else if (consent.printedUnderNewRule) {
        stateCell.appendChild(chip(consent.daysLeft + " day(s) to printed date", consent.daysLeft <= 30 ? "amber" : "green"));
        stateCell.appendChild(node("span", "sub2", "since 27 January 2026 a Consent to Operate stays valid until cancelled and is not renewed; ask your Board whether yours needs anything before that date"));
      } else {
        stateCell.appendChild(chip(consent.daysLeft + " day(s) left", consent.daysLeft <= 30 ? "amber" : "green"));
      }
      var acts = cell(tr, "acts", "");
      var removeButton = node("button", "danger", "Delete");
      removeButton.type = "button";
      removeButton.addEventListener("click", function () {
        api("DELETE", "/api/consent?reference=" + encodeURIComponent(consent.reference)).then(function (payload) {
          state = payload;
          renderState();
        }).catch(function (err) { flash(err.message, "bad"); });
      });
      acts.appendChild(removeButton);
      body.appendChild(tr);
    });
  }

  function submitConsent(event) {
    event.preventDefault();
    var body = {
      reference: value("consent-ref"),
      kind: el("consent-kind").value,
      authority: value("consent-authority"),
      validFrom: el("consent-from").value,
      validTo: el("consent-to").value,
      untilCancelled: el("consent-until-cancelled").checked,
      note: value("consent-note")
    };
    api("PUT", "/api/consent", body).then(function (payload) {
      state = payload;
      renderState();
      flash("Consent record saved.", "ok");
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  // ---------- points and the unit ----------

  function renderPoints() {
    var body = el("points-table").querySelector("tbody");
    clear(body);
    state.points.forEach(function (point) {
      var tr = document.createElement("tr");
      cell(tr, "mono", point.id);
      var label = cell(tr, null, point.label);
      if (point.note) { label.appendChild(node("span", "sub2", point.note)); }
      cell(tr, "mono", point.loggingFrom || "not set");
      cell(tr, "mono", point.loggingTo || "in service");
      cell(tr, null, (point.required && point.required.length) ? point.required.join(", ") : "none set");
      var acts = cell(tr, "acts", "");
      var editButton = node("button", null, "Edit");
      editButton.type = "button";
      editButton.addEventListener("click", function () {
        el("point-id").value = point.id;
        el("point-label").value = point.label;
        el("point-note").value = point.note || "";
        el("point-from").value = point.loggingFrom || "";
        el("point-to").value = point.loggingTo || "";
        var required = point.required || [];
        el("req-ph").checked = required.indexOf("ph") >= 0;
        el("req-flow").checked = required.indexOf("flow") >= 0;
        el("req-tds").checked = required.indexOf("tds") >= 0;
      });
      acts.appendChild(editButton);
      var removeButton = node("button", "danger", "Delete");
      removeButton.type = "button";
      removeButton.addEventListener("click", function () {
        api("DELETE", "/api/point?id=" + encodeURIComponent(point.id)).then(function (payload) {
          state = payload;
          renderState();
          return loadRegister();
        }).catch(function (err) { flash(err.message, "bad"); });
      });
      acts.appendChild(removeButton);
      body.appendChild(tr);
    });
  }

  function submitPoint(event) {
    event.preventDefault();
    var required = [];
    if (el("req-ph").checked) { required.push("ph"); }
    if (el("req-flow").checked) { required.push("flow"); }
    if (el("req-tds").checked) { required.push("tds"); }
    var body = {
      id: value("point-id"),
      label: value("point-label"),
      loggingFrom: el("point-from").value,
      loggingTo: el("point-to").value,
      note: value("point-note"),
      required: required
    };
    api("PUT", "/api/point", body).then(function (payload) {
      state = payload;
      renderState();
      flash("Monitoring point saved.", "ok");
      return loadRegister();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function submitUnit(event) {
    event.preventDefault();
    var body = {
      name: value("unit-name"),
      cluster: value("unit-cluster"),
      cetp: value("unit-cetp"),
      board: value("unit-board"),
      address: value("unit-address"),
      note: value("unit-note")
    };
    api("PUT", "/api/unit", body).then(function (payload) {
      state = payload;
      renderState();
      flash("Unit details saved. They appear in the heading block of every export.", "ok");
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  // ---------- verify and export ----------

  function verify() {
    api("GET", "/api/verify").then(function (result) {
      var box = el("verify-result");
      clear(box);
      var tone = result.ok ? "ok" : "bad";
      var panel = node("div", "verdictbox " + tone);
      panel.appendChild(node("div", "k", result.checked + " entries walked"));
      panel.appendChild(node("div", "v", result.ok ? "The chain holds" : "The chain breaks at entry " + result.breakSeq));
      panel.appendChild(node("p", null, result.summary || result.problem));
      if (result.unverifiable && result.unverifiable.length) {
        panel.appendChild(node("p", null, "Entries " + result.unverifiable.join(", ") +
          " were written under a canonical form this build does not know, so this build cannot verify them. That is not a finding that they are broken."));
      }
      box.appendChild(panel);
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function updateExportLink() {
    var point = el("point").value;
    var from = el("export-from").value;
    var to = el("export-to").value;
    var link = el("export-link");
    if (!point || !from || !to) {
      link.removeAttribute("href");
      return;
    }
    link.href = "/api/register.csv?point=" + encodeURIComponent(point) + "&from=" + encodeURIComponent(from) + "&to=" + encodeURIComponent(to);
  }

  // ---------- wiring ----------

  function start() {
    var buttons = document.querySelectorAll(".tabs button");
    for (var i = 0; i < buttons.length; i++) {
      buttons[i].addEventListener("click", function (event) { showTab(event.currentTarget.getAttribute("data-tab")); });
    }

    el("point").addEventListener("change", function () { loadRegister(); updateExportLink(); });
    el("month").addEventListener("change", loadRegister);
    el("entry-date").addEventListener("change", checkLate);
    el("entry-form").addEventListener("submit", submitEntry);
    el("limit-form").addEventListener("submit", submitLimit);
    el("consent-form").addEventListener("submit", submitConsent);
    el("point-form").addEventListener("submit", submitPoint);
    el("unit-form").addEventListener("submit", submitUnit);
    el("verify-btn").addEventListener("click", verify);
    el("export-from").addEventListener("change", updateExportLink);
    el("export-to").addEventListener("change", updateExportLink);

    loadState().then(function () {
      el("month").value = state.today.slice(0, 7);
      el("entry-date").value = state.today;
      el("export-from").value = state.today.slice(0, 8) + "01";
      el("export-to").value = state.today;
      el("point-from").value = state.today;
      updateExportLink();
      checkLate();
      return loadRegister();
    }).catch(function (err) {
      flash("The register could not be read: " + err.message, "bad");
    });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", start);
  } else {
    start();
  }
})();
