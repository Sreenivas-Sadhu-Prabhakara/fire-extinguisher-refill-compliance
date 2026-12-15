/* Fire Extinguisher Refill & Compliance Tracker — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them; it works nothing out for itself, so there is no second copy
 * of the interval matching, the basis order or the due arithmetic to drift out
 * of step with the one that is tested.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a client name, a location or a technician's note is whatever the contractor
 * typed, and it goes into the page as text and never as markup.
 *
 * Every <option> this file builds gets an explicit value. An option with no
 * value submits its own label text, which is how a placeholder reading
 * "— pick one —" ends up in a data file as if it were a choice. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = typeof body === "string" ? body : JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function option(value, label) {
    var node = document.createElement("option");
    node.value = value;          // always explicit, never inferred from the label
    node.textContent = label;
    return node;
  }

  function fillSelect(select, items, placeholder) {
    var was = select.value;
    clear(select);
    if (placeholder) select.appendChild(option("", placeholder));
    items.forEach(function (item) { select.appendChild(option(item.value, item.label)); });
    if (was) select.value = was;
    if (!select.value && !placeholder && items.length) select.value = items[0].value;
  }

  function value(id) { return (byId(id).value || "").trim(); }

  function setValue(id, text) { byId(id).value = text === undefined || text === null ? "" : String(text); }

  /* ---------- state ---------- */

  var state = null;     // the last /api/state payload
  var openUnit = "";    // the tag open under Extinguishers

  function asOf() { return byId("asof").value || ""; }

  function siteByCode(code) {
    if (!state) return null;
    for (var i = 0; i < state.sites.length; i++) {
      if (state.sites[i].code === code) return state.sites[i];
    }
    return null;
  }

  function unitByTag(tag) {
    if (!state) return null;
    for (var i = 0; i < state.units.length; i++) {
      if (state.units[i].tag === tag) return state.units[i];
    }
    return null;
  }

  function typeLabel(code) {
    if (!state) return code;
    for (var i = 0; i < state.types.length; i++) {
      if (state.types[i].code === code) return state.types[i].label;
    }
    return code;
  }

  function kindLabel(code) {
    if (!state) return code;
    for (var i = 0; i < state.kinds.length; i++) {
      if (state.kinds[i].code === code) return state.kinds[i].label;
    }
    return code;
  }

  function capacityText(capacity) {
    if (!capacity || !capacity.milli) return "";
    var whole = Math.floor(capacity.milli / 1000);
    var frac = capacity.milli % 1000;
    if (!frac) return whole + " " + capacity.unit;
    var text = String(1000 + frac).slice(1).replace(/0+$/, "");
    return whole + "." + text + " " + capacity.unit;
  }

  function unitLine(unit) {
    var parts = [capacityText(unit.capacity), typeLabel(unit.type)].filter(Boolean);
    return parts.join(" ");
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      var panel = byId("panel-" + button.getAttribute("data-tab"));
      if (panel) panel.hidden = !on;
    });
    flash("");
    if (name === "board") drawBoard();
    if (name === "sites") drawRollups();
    if (name === "reminders") drawReminders();
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- the board ---------- */

  function chip(verdict) {
    var node = el("span", "chip " + (verdict.colour || "grey"), verdict.label || verdict.state);
    return node;
  }

  function countTile(n, label, tone) {
    var box = el("div", "c " + tone);
    box.appendChild(el("div", "n", n));
    box.appendChild(el("div", "l", label));
    return box;
  }

  function drawCounts(into, counts) {
    clear(into);
    into.appendChild(countTile(counts.discharged, "discharged", "red"));
    into.appendChild(countTile(counts.overdue, "overdue", "red"));
    into.appendChild(countTile(counts.unconfigured, "no due date", "blue"));
    into.appendChild(countTile(counts.dueSoon, "due soon", "amber"));
    into.appendChild(countTile(counts.inOrder, "in order", "green"));
    into.appendChild(countTile(counts.withdrawn, "withdrawn", "grey"));
    into.appendChild(countTile(counts.units, "units", "grey"));
  }

  function drawBoard() {
    api("GET", "/api/board" + query({ asOf: asOf() })).then(function (payload) {
      drawCounts(byId("board-counts"), payload.counts);

      var note = byId("unconfigured-note");
      if (payload.counts.unconfigured > 0) {
        clear(note);
        note.appendChild(el("strong", null,
          payload.counts.unconfigured + (payload.counts.unconfigured === 1 ? " unit has" : " units have") +
          " no due date this tool can work out."));
        note.appendChild(document.createTextNode(
          " They are counted on their own above and are not in the \"in order\" figure. " +
          "No refill interval: " + payload.counts.refillUnset + ". " +
          "No pressure-test interval: " + payload.counts.hydroUnset + ". " +
          "Until the interval table covers them, this tool is not telling you they are safe — it is telling you it cannot say."));
        note.hidden = false;
      } else {
        note.hidden = true;
      }

      var body = byId("board-table").querySelector("tbody");
      clear(body);
      payload.rows.forEach(function (row) {
        var tr = el("tr");
        if (row.worst.state === "overdue" || row.worst.state === "discharged") tr.className = "gone";
        if (row.worst.state === "noIntervalSet" || row.worst.state === "noBasisDate" || row.worst.state === "ambiguousInterval") tr.className = "unset";

        var statusCell = el("td");
        statusCell.appendChild(chip(row.worst));
        if (row.unverified) statusCell.appendChild(el("span", "sub2", "rests on an unconfirmed figure"));
        tr.appendChild(statusCell);

        var tagCell = el("td", "mono", row.unit.tag);
        if (row.unit.location) tagCell.appendChild(el("span", "sub2", row.unit.location));
        tr.appendChild(tagCell);

        var siteCell = el("td", null, row.site.name || row.unit.siteCode);
        siteCell.appendChild(el("span", "sub2", (row.site.client || "") + (row.site.regime ? " · " + row.site.regime : "")));
        tr.appendChild(siteCell);

        tr.appendChild(el("td", null, unitLine(row.unit)));

        [row.refill, row.hydro].forEach(function (verdict) {
          var cell = el("td");
          cell.appendChild(chip(verdict));
          if (verdict.dueOn) cell.appendChild(el("span", "sub2", "due " + verdict.dueOn));
          tr.appendChild(cell);
        });

        var acts = el("td", "acts");
        var open = el("button", null, "Open");
        open.addEventListener("click", function () {
          openUnit = row.unit.tag;
          byId("unit-pick").value = row.unit.tag;
          show("units");
          drawUnit();
        });
        acts.appendChild(open);
        tr.appendChild(acts);

        body.appendChild(tr);
      });
      byId("board-empty").hidden = payload.rows.length > 0;
    }).catch(fail);
  }

  /* ---------- site roll-ups ---------- */

  function drawRollups() {
    api("GET", "/api/sites" + query({ asOf: asOf() })).then(function (payload) {
      var into = byId("site-rollups");
      clear(into);
      if (!payload.sites.length) {
        into.appendChild(el("p", "empty", "No client sites yet. Add one below, then put its extinguishers on under Extinguishers."));
        return;
      }
      var grid = el("div", "rollups");
      payload.sites.forEach(function (rollup) {
        var counts = rollup.counts;
        var tone = "good";
        if (counts.overdue + counts.discharged > 0) tone = "bad";
        else if (counts.unconfigured > 0) tone = "unset";
        var card = el("div", "rollup " + tone);

        card.appendChild(el("h4", null, rollup.site.name || rollup.site.code));
        card.appendChild(el("p", "client", [rollup.site.client, rollup.site.code, rollup.site.regime].filter(Boolean).join(" · ")));
        card.appendChild(el("p", "head2", rollup.headline));

        var chips = el("div", "chips");
        if (counts.discharged) chips.appendChild(el("span", "chip red", counts.discharged + " discharged"));
        if (counts.overdue) chips.appendChild(el("span", "chip red", counts.overdue + " overdue"));
        if (counts.unconfigured) chips.appendChild(el("span", "chip blue", counts.unconfigured + " no due date"));
        if (counts.dueSoon) chips.appendChild(el("span", "chip amber", counts.dueSoon + " due soon"));
        if (counts.inOrder) chips.appendChild(el("span", "chip green", counts.inOrder + " in order"));
        if (counts.withdrawn) chips.appendChild(el("span", "chip grey", counts.withdrawn + " withdrawn"));
        card.appendChild(chips);

        if (rollup.draft) {
          card.appendChild(el("p", "draft", "Draft — not for issue"));
          var why = el("ul", "why");
          rollup.draftReasons.forEach(function (reason) { why.appendChild(el("li", null, reason)); });
          card.appendChild(why);
        }

        var row = el("div", "btnrow");
        var report = el("a", "btn", "Site report (CSV)");
        report.href = "/api/site-report.csv" + query({ site: rollup.site.code, asOf: asOf() });
        row.appendChild(report);

        var remind = el("button", "btn ghost", "Prepare a reminder");
        remind.addEventListener("click", function () {
          byId("rem-site").value = rollup.site.code;
          show("reminders");
        });
        row.appendChild(remind);

        var edit = el("button", "btn ghost", "Edit");
        edit.addEventListener("click", function () { loadSiteForm(rollup.site); });
        row.appendChild(edit);
        card.appendChild(row);

        grid.appendChild(card);
      });
      into.appendChild(grid);
    }).catch(fail);
  }

  function loadSiteForm(site) {
    setValue("site-code", site.code);
    setValue("site-name", site.name);
    setValue("site-client", site.client);
    setValue("site-address", site.address);
    setValue("site-contact", site.contact);
    setValue("site-contact-name", site.contactName);
    setValue("site-notes", site.notes);
    byId("site-regime").value = site.regime;
    flash("Editing " + site.code + ". Saving replaces it.", "ok");
    byId("site-code").focus();
  }

  byId("site-save").addEventListener("click", function () {
    api("PUT", "/api/site", {
      code: value("site-code"), name: value("site-name"), client: value("site-client"),
      address: value("site-address"), contact: value("site-contact"),
      contactName: value("site-contact-name"), regime: byId("site-regime").value,
      notes: value("site-notes"), contractNote: ""
    }).then(function (saved) {
      flash("Saved site " + saved.code + ".", "ok");
      return refresh();
    }).then(drawRollups).catch(fail);
  });

  byId("site-clear").addEventListener("click", function () {
    ["site-code", "site-name", "site-client", "site-address", "site-contact", "site-contact-name", "site-notes"]
      .forEach(function (id) { setValue(id, ""); });
    flash("");
  });

  /* ---------- one unit ---------- */

  function track(verdict) {
    var box = el("div", "track " + (verdict.colour || "grey"));
    box.appendChild(el("div", "k", kindLabel(verdict.kind)));
    box.appendChild(el("div", "v", verdict.label || verdict.state));
    if (verdict.rule) box.appendChild(el("p", "rule", verdict.rule));
    if (verdict.problem) box.appendChild(el("p", "problem", verdict.problem));
    if (verdict.candidates && verdict.candidates.length) {
      var list = el("ul");
      verdict.candidates.forEach(function (line) { list.appendChild(el("li", null, line)); });
      box.appendChild(list);
    }
    if (verdict.unverified && verdict.intervalId) {
      box.appendChild(el("span", "unverified", "unverified figure"));
    }
    return box;
  }

  function drawUnit() {
    var into = byId("unit-detail");
    clear(into);
    var tag = byId("unit-pick").value;
    openUnit = tag;
    if (!tag) return;

    api("GET", "/api/unit" + query({ tag: tag, asOf: asOf() })).then(function (payload) {
      var row = payload.row;
      var sheet = el("div", "sheet");
      sheet.appendChild(el("h3", null, row.unit.tag + " — " + unitLine(row.unit)));
      sheet.appendChild(el("p", "where2", [
        row.site.name || row.unit.siteCode,
        row.unit.location,
        row.unit.serial ? "serial " + row.unit.serial : "",
        row.unit.maker
      ].filter(Boolean).join(" · ")));

      var tracks = el("div", "tracks");
      tracks.appendChild(track(row.refill));
      tracks.appendChild(track(row.hydro));
      sheet.appendChild(tracks);

      var tagbox = el("div", "tagbox");
      var img = document.createElement("img");
      img.src = "/api/qr" + query({ tag: row.unit.tag });
      img.alt = "QR tag for " + row.unit.tag;
      tagbox.appendChild(img);
      var about = el("div", "about");
      about.appendChild(document.createTextNode("The printed tag carries "));
      about.appendChild(el("code", null, payload.qrPayload));
      about.appendChild(document.createTextNode(
        " — the asset tag itself, not a web address. This tool runs on your machine and calls nothing, " +
        "so there is nothing for a link to point at. Scan it with any phone, paste what it read into the box at the top of this page, and the unit opens. "));
      var png = el("a", null, "Download as PNG for printing");
      png.href = "/api/qr" + query({ tag: row.unit.tag, format: "png", scale: "10" });
      about.appendChild(png);
      tagbox.appendChild(about);
      sheet.appendChild(tagbox);

      sheet.appendChild(el("h3", null, "Service history"));
      var intro = el("p", "where2",
        "Append-only. " + payload.history.length + (payload.history.length === 1 ? " entry" : " entries") +
        ", corrections and superseded entries included.");
      sheet.appendChild(intro);

      if (!payload.history.length) {
        sheet.appendChild(el("p", "empty", "Nothing recorded against this unit yet."));
      } else {
        var list = el("ul", "history");
        payload.history.forEach(function (entry) {
          var li = el("li", entry.supersededBy ? "superseded" : null);
          var what = el("span", "what", kindLabel(entry.kind) + (entry.servicedOn ? " — " + entry.servicedOn : ""));
          li.appendChild(what);
          if (entry.supersededBy) li.appendChild(el("span", "mark", "superseded by " + entry.supersededBy));
          if (entry.supersedes) li.appendChild(el("span", "mark", "corrects " + entry.supersedes));
          var meta = [];
          meta.push("entry " + entry.id);
          if (entry.recordedAt) meta.push("written down " + entry.recordedAt.slice(0, 19).replace("T", " "));
          if (entry.technician) meta.push(entry.technician);
          if (entry.reference) meta.push("ref " + entry.reference);
          li.appendChild(el("span", "meta", meta.join(" · ")));
          if (entry.notes) li.appendChild(el("span", "meta", entry.notes));
          var gapNote = recordingNote(entry);
          if (gapNote) li.appendChild(el("span", "meta", gapNote));
          list.appendChild(li);
        });
        sheet.appendChild(list);
      }

      var acts = el("div", "btnrow");
      var record = el("button", "btn primary", "Record a service on this unit");
      record.addEventListener("click", function () {
        byId("svc-tag").value = row.unit.tag;
        show("service");
        drawSupersedes();
      });
      acts.appendChild(record);
      var history = el("a", "btn ghost", "This unit's history (CSV)");
      history.href = "/api/history.csv" + query({ tag: row.unit.tag });
      acts.appendChild(history);
      var edit = el("button", "btn ghost", "Edit the asset record");
      edit.addEventListener("click", function () { loadUnitForm(row.unit); });
      acts.appendChild(edit);
      if (!payload.history.length) {
        var remove = el("button", "btn ghost", "Delete (no history yet)");
        remove.addEventListener("click", function () {
          api("DELETE", "/api/unit" + query({ tag: row.unit.tag })).then(function () {
            flash("Removed " + row.unit.tag + ".", "ok");
            openUnit = "";
            return refresh();
          }).then(function () { clear(byId("unit-detail")); }).catch(fail);
        });
        acts.appendChild(remove);
      }
      sheet.appendChild(acts);

      into.appendChild(sheet);
    }).catch(fail);
  }

  // recordingNote mirrors one sentence the Go side also writes, for the entries
  // drawn in the list. It is a presentational note about a gap the API already
  // reports in full in the CSV export.
  function recordingNote(entry) {
    if (!entry.servicedOn || !entry.recordedAt) return "";
    var asserted = Date.parse(entry.servicedOn + "T00:00:00Z");
    var recorded = Date.parse(entry.recordedAt.slice(0, 10) + "T00:00:00Z");
    if (isNaN(asserted) || isNaN(recorded)) return "";
    var days = Math.round((recorded - asserted) / 86400000);
    if (days <= 0) return "";
    return "entered " + days + (days === 1 ? " day" : " days") + " after the asserted service date";
  }

  byId("unit-pick").addEventListener("change", drawUnit);

  function loadUnitForm(unit) {
    setValue("unit-tag", unit.tag);
    byId("unit-site").value = unit.siteCode;
    byId("unit-type").value = unit.type;
    setValue("unit-cap", capacityText(unit.capacity).replace(/ (kg|L)$/, ""));
    if (unit.capacity && unit.capacity.unit) byId("unit-cap-unit").value = unit.capacity.unit;
    setValue("unit-serial", unit.serial);
    setValue("unit-maker", unit.maker);
    setValue("unit-location", unit.location);
    setValue("unit-manufactured", unit.manufactured);
    setValue("unit-commissioned", unit.commissioned);
    setValue("unit-notes", unit.notes);
    drawTypeNote();
    flash("Editing " + unit.tag + ". Saving replaces the asset record; the service history is untouched.", "ok");
    byId("unit-tag").focus();
  }

  // capacityMilli parses the typed rating the same way the Go side does — as
  // text, scaled to thousandths as integers — so no capacity ever becomes a
  // binary float on its way into the register.
  function capacityMilli(text) {
    text = (text || "").trim();
    if (!text) return 0;
    var match = /^([0-9]{1,4})(?:\.([0-9]{1,3}))?$/.exec(text);
    if (!match) throw new Error("\"" + text + "\" is not a capacity: use a number such as 4.5, to three decimal places at most");
    var frac = match[2] ? (match[2] + "000").slice(0, 3) : "0";
    return parseInt(match[1], 10) * 1000 + parseInt(frac, 10);
  }

  byId("unit-save").addEventListener("click", function () {
    var milli;
    try { milli = capacityMilli(value("unit-cap")); } catch (err) { return fail(err); }
    api("PUT", "/api/unit", {
      tag: value("unit-tag"), siteCode: byId("unit-site").value, type: byId("unit-type").value,
      capacity: { milli: milli, unit: milli ? byId("unit-cap-unit").value : "" },
      serial: value("unit-serial"), maker: value("unit-maker"), location: value("unit-location"),
      manufactured: value("unit-manufactured"), commissioned: value("unit-commissioned"),
      notes: value("unit-notes")
    }).then(function (saved) {
      flash("Saved " + saved.tag + ".", "ok");
      openUnit = saved.tag;
      return refresh();
    }).then(function () {
      byId("unit-pick").value = openUnit;
      drawUnit();
    }).catch(fail);
  });

  byId("unit-clear").addEventListener("click", function () {
    ["unit-tag", "unit-cap", "unit-serial", "unit-maker", "unit-location", "unit-manufactured", "unit-commissioned", "unit-notes"]
      .forEach(function (id) { setValue(id, ""); });
    flash("");
  });

  function drawTypeNote() {
    var code = byId("unit-type").value;
    var note = "";
    if (state) {
      state.types.forEach(function (info) { if (info.code === code) note = info.note; });
    }
    byId("type-note").textContent = note;
  }

  byId("unit-type").addEventListener("change", drawTypeNote);

  /* ---------- record a service ---------- */

  function drawSupersedes() {
    var tag = byId("svc-tag").value;
    var select = byId("svc-supersedes");
    clear(select);
    select.appendChild(option("", "No — this is a new entry"));
    if (!tag) return;
    api("GET", "/api/unit" + query({ tag: tag, asOf: asOf() })).then(function (payload) {
      payload.history.forEach(function (entry) {
        if (entry.supersededBy || entry.kind === "void") return;
        select.appendChild(option(entry.id,
          entry.id + " · " + kindLabel(entry.kind) + (entry.servicedOn ? " on " + entry.servicedOn : "")));
      });
    }).catch(fail);
  }

  byId("svc-tag").addEventListener("change", drawSupersedes);

  byId("svc-kind").addEventListener("change", function () {
    var code = byId("svc-kind").value;
    var note = "";
    if (state) state.kinds.forEach(function (info) { if (info.code === code) note = info.note; });
    byId("svc-kind-note").textContent = note;
    byId("svc-date").disabled = code === "void";
    if (code === "void") setValue("svc-date", "");
  });

  byId("svc-save").addEventListener("click", function () {
    var kind = byId("svc-kind").value;
    api("POST", "/api/service", {
      tag: byId("svc-tag").value, kind: kind,
      servicedOn: kind === "void" ? "" : value("svc-date"),
      technician: value("svc-tech"), reference: value("svc-ref"),
      notes: value("svc-notes"), supersedes: byId("svc-supersedes").value
    }).then(function (saved) {
      var into = byId("svc-result");
      clear(into);
      var box = el("div", "evidence");
      box.appendChild(el("p", null,
        "Appended as entry " + saved.id + ". It cannot be edited or deleted from here. " +
        "If it is wrong, record a new entry correcting it — this one will stay in the history, marked superseded."));
      var meta = el("p", null, "You asserted the work was done on " + (saved.servicedOn || "(no date — this is a void)") +
        ". This entry was written down at " + saved.recordedAt.slice(0, 19).replace("T", " ") + " by this machine's clock.");
      box.appendChild(meta);
      var gapNote = recordingNote(saved);
      if (gapNote) box.appendChild(el("p", null, "Note on the record: " + gapNote + "."));
      into.appendChild(box);
      flash("Appended " + saved.id + ".", "ok");
      setValue("svc-notes", "");
      return refresh();
    }).then(function () {
      drawSupersedes();
      if (openUnit) { byId("unit-pick").value = openUnit; drawUnit(); }
    }).catch(fail);
  });

  /* ---------- the interval table ---------- */

  function drawIntervals() {
    var body = byId("interval-table").querySelector("tbody");
    clear(body);
    if (!state) return;
    state.intervals.forEach(function (line) {
      var tr = el("tr");
      if (!line.confirmed) tr.className = "unset";
      tr.appendChild(el("td", "mono", line.regime));
      tr.appendChild(el("td", null, typeLabel(line.type)));
      tr.appendChild(el("td", null, line.kind === "hydro" ? "Pressure test" : "Refill"));
      tr.appendChild(el("td", null, bandLabel(line)));
      tr.appendChild(el("td", "num mono", line.months));

      var source = el("td", null, line.standard + " (" + line.edition + ")");
      if (line.clause) source.appendChild(el("span", "sub2", line.clause));
      if (line.notedBy) source.appendChild(el("span", "sub2", "read by " + line.notedBy + (line.notedOn ? " on " + line.notedOn : "")));
      tr.appendChild(source);

      var confirmCell = el("td");
      if (line.confirmed) {
        confirmCell.appendChild(el("span", "chip green", "confirmed"));
        confirmCell.appendChild(el("span", "sub2", "by " + line.confirmedBy + " on " + line.confirmedOn));
      } else {
        confirmCell.appendChild(el("span", "chip red", "unverified"));
        var who = document.createElement("input");
        who.type = "text";
        who.placeholder = "who checked it";
        who.className = "confirm-name";
        confirmCell.appendChild(who);
        var go = el("button", null, "Confirm");
        go.addEventListener("click", function () {
          api("POST", "/api/interval/confirm", { id: line.id, by: (who.value || "").trim() })
            .then(function () { flash("Confirmed.", "ok"); return refresh(); })
            .then(drawIntervals).catch(fail);
        });
        confirmCell.appendChild(go);
      }
      tr.appendChild(confirmCell);

      var acts = el("td", "acts");
      var remove = el("button", "danger", "Delete");
      remove.addEventListener("click", function () {
        api("DELETE", "/api/interval" + query({ id: line.id })).then(function () {
          flash("Deleted. Every unit that relied on that line now reads \"no interval set\".", "ok");
          return refresh();
        }).then(drawIntervals).catch(fail);
      });
      acts.appendChild(remove);
      tr.appendChild(acts);
      body.appendChild(tr);
    });
    byId("interval-empty").hidden = state.intervals.length > 0;
  }

  function bandLabel(line) {
    var from = capacityText(line.capacityFrom);
    var to = capacityText(line.capacityTo);
    if (!from && !to) return "any capacity";
    if (!from) return "up to and including " + to;
    if (!to) return from + " and above";
    return from + " to " + to;
  }

  byId("iv-save").addEventListener("click", function () {
    var from, to;
    try {
      from = capacityMilli(value("iv-from"));
      to = capacityMilli(value("iv-to"));
    } catch (err) { return fail(err); }
    var unit = byId("iv-unit").value;
    api("PUT", "/api/interval", {
      regime: byId("iv-regime").value, type: byId("iv-type").value, kind: byId("iv-kind").value,
      capacityFrom: { milli: from, unit: from ? unit : "" },
      capacityTo: { milli: to, unit: to ? unit : "" },
      months: parseInt(value("iv-months"), 10) || 0,
      standard: value("iv-standard"), edition: value("iv-edition"), clause: value("iv-clause"),
      notedBy: value("iv-noted-by"), notedOn: "", notes: "",
      confirmed: false, confirmedBy: "", confirmedOn: "", id: ""
    }).then(function () {
      flash("Saved, unverified. Confirm it against the standard before any report leaves draft.", "ok");
      return refresh();
    }).then(drawIntervals).catch(fail);
  });

  function drawShape() {
    var body = byId("shape-table").querySelector("tbody");
    clear(body);
    if (!state) return;
    state.intervalShape.forEach(function (field) {
      var tr = el("tr");
      tr.appendChild(el("td", "mono", field.column));
      tr.appendChild(el("td", null, field.required ? "required" : "optional"));
      tr.appendChild(el("td", null, field.example));
      tr.appendChild(el("td", null, field.meaning));
      body.appendChild(tr);
    });
  }

  /* ---------- reminders ---------- */

  byId("rem-prepare").addEventListener("click", function () {
    api("POST", "/api/reminder", { site: byId("rem-site").value, asOf: asOf(), by: value("rem-by") })
      .then(function (saved) {
        flash("Prepared " + saved.id + ". Nothing has been sent — tap a link below from your own phone.", "ok");
        return refresh();
      }).then(drawReminders).catch(fail);
  });

  function drawReminders() {
    var into = byId("rem-list");
    clear(into);
    api("GET", "/api/reminders").then(function (payload) {
      if (!payload.reminders.length) {
        into.appendChild(el("p", "empty", "Nothing prepared yet."));
        return;
      }
      payload.reminders.forEach(function (reminder) {
        var site = siteByCode(reminder.siteCode);
        var box = el("div", "reminder" + (reminder.sentConfirmedAt ? " sent" : ""));
        box.appendChild(el("p", "status", reminder.sentConfirmedAt
          ? "marked sent by " + reminder.sentBy + (reminder.sentVia ? " via " + reminder.sentVia : "") + " at " + reminder.sentConfirmedAt.slice(0, 19).replace("T", " ")
          : "prepared, not sent"));
        box.appendChild(el("h4", null, (site ? site.name : reminder.siteCode) + " — " + reminder.id +
          " · as at " + reminder.asOf + " · to " + (reminder.toName || reminder.to)));
        box.appendChild(el("pre", null, reminder.text));

        var links = el("div", "btnrow");
        var wa = el("a", "btn primary", "Open in WhatsApp");
        wa.href = reminder.whatsAppLink;
        wa.rel = "noreferrer noopener";
        links.appendChild(wa);
        var sms = el("a", "btn", "Open in Messages");
        sms.href = reminder.smsLink;
        sms.rel = "noreferrer noopener";
        links.appendChild(sms);
        box.appendChild(links);

        if (!reminder.sentConfirmedAt) {
          var confirm = el("div", "confirm");
          var byField = el("div", "field");
          var byLabel = el("label", null, "I sent it — my name");
          var byWrap = el("div", "inp");
          var byInput = document.createElement("input");
          byInput.type = "text";
          byWrap.appendChild(byInput);
          byField.appendChild(byLabel);
          byField.appendChild(byWrap);
          confirm.appendChild(byField);

          var viaField = el("div", "field");
          viaField.appendChild(el("label", null, "How"));
          var viaSelect = document.createElement("select");
          [["whatsapp", "WhatsApp"], ["sms", "SMS"], ["call", "Phone call"], ["email", "Email"], ["person", "In person"]]
            .forEach(function (pair) { viaSelect.appendChild(option(pair[0], pair[1])); });
          viaField.appendChild(viaSelect);
          confirm.appendChild(viaField);

          var mark = el("button", "btn", "Mark sent");
          mark.addEventListener("click", function () {
            api("POST", "/api/reminder/sent", {
              id: reminder.id, by: (byInput.value || "").trim(), via: viaSelect.value, note: ""
            }).then(function () {
              flash("Recorded as sent. That is your statement about something that happened outside this tool, and it cannot be undone.", "ok");
              return refresh();
            }).then(drawReminders).catch(fail);
          });
          confirm.appendChild(mark);
          box.appendChild(confirm);
        }
        into.appendChild(box);
      });
    }).catch(fail);
  }

  /* ---------- settings, import ---------- */

  byId("set-save").addEventListener("click", function () {
    api("PUT", "/api/settings", {
      company: value("set-company"),
      leadDays: parseInt(value("set-lead"), 10) || 0,
      notes: value("set-notes")
    }).then(function () {
      flash("Saved.", "ok");
      return refresh();
    }).then(drawBoard).catch(fail);
  });

  byId("import-go").addEventListener("click", function () {
    var picker = byId("import-file");
    if (!picker.files || !picker.files.length) {
      flash("Pick a CSV file first.", "bad");
      return;
    }
    picker.files[0].text().then(function (text) {
      return api("POST", "/api/units.csv", text);
    }).then(function (report) {
      var into = byId("import-report");
      clear(into);
      var box = el("div", "evidence");
      box.appendChild(el("p", null, "Imported " + report.imported +
        (report.imported === 1 ? " extinguisher" : " extinguishers") + " into the register."));
      into.appendChild(box);
      if (report.warnings.length) {
        var list = el("ul", "warn-list");
        report.warnings.forEach(function (warning) { list.appendChild(el("li", null, warning)); });
        into.appendChild(list);
      }
      flash("Imported " + report.imported + ".", "ok");
      return refresh();
    }).then(drawBoard).catch(fail);
  });

  /* ---------- wiring ---------- */

  function refresh() {
    return api("GET", "/api/state" + query({ asOf: asOf() })).then(function (payload) {
      state = payload;

      byId("data-file").textContent = payload.dataFile;
      byId("data-file-full").textContent = "This register is stored at: " + payload.dataFile;
      byId("lead-text").textContent = String(payload.settings.leadDays);

      var regimes = payload.regimes.map(function (r) { return { value: r.code, label: r.label }; });
      fillSelect(byId("site-regime"), regimes);
      fillSelect(byId("iv-regime"), regimes);

      var types = payload.types.map(function (t) { return { value: t.code, label: t.label }; });
      fillSelect(byId("unit-type"), types);
      fillSelect(byId("iv-type"), types);

      fillSelect(byId("svc-kind"), payload.kinds.map(function (k) { return { value: k.code, label: k.label }; }));

      var sites = payload.sites.map(function (s) {
        return { value: s.code, label: (s.name || s.code) + " · " + s.code + " · " + s.regime };
      });
      fillSelect(byId("unit-site"), sites, sites.length ? null : "— add a client site first —");
      fillSelect(byId("rem-site"), sites, sites.length ? null : "— add a client site first —");

      var units = payload.units.map(function (u) {
        return { value: u.tag, label: u.tag + " · " + u.siteCode + " · " + unitLine(u) };
      });
      fillSelect(byId("unit-pick"), units, "— pick an extinguisher —");
      fillSelect(byId("svc-tag"), units, units.length ? null : "— add an extinguisher first —");
      if (openUnit) byId("unit-pick").value = openUnit;

      setValue("set-company", payload.settings.company);
      setValue("set-lead", payload.settings.leadDays);
      setValue("set-notes", payload.settings.notes);
      byId("set-lead").max = String(payload.defaults.maxLeadDays);
      byId("iv-months").max = String(payload.defaults.maxIntervalMonths);

      var disclosure = byId("layout-disclosure");
      clear(disclosure);
      disclosure.appendChild(el("p", null, payload.layout.disclosure));
      disclosure.appendChild(el("p", null, "Every sheet below carries that sentence and the layout's name, " +
        payload.layout.name + ", in the file itself, so a sheet you have emailed on still says what it is."));

      drawIntervals();
      drawShape();
      drawTypeNote();
      byId("svc-kind").dispatchEvent(new Event("change"));
      return payload;
    });
  }

  byId("asof").addEventListener("change", function () {
    refresh().then(function () {
      drawBoard();
      drawRollups();
      if (openUnit) drawUnit();
    }).catch(fail);
  });

  byId("scan-go").addEventListener("click", function () {
    var payload = value("scan");
    if (!payload) { flash("Paste what the scanner read.", "bad"); return; }
    api("GET", "/api/lookup" + query({ payload: payload })).then(function (found) {
      openUnit = found.tag;
      byId("unit-pick").value = found.tag;
      show("units");
      drawUnit();
      flash("Opened " + found.tag + ".", "ok");
    }).catch(fail);
  });

  byId("scan").addEventListener("keydown", function (event) {
    if (event.key === "Enter") byId("scan-go").click();
  });

  refresh().then(function () {
    byId("asof").value = state.today;
    drawBoard();
  }).catch(fail);
})();
