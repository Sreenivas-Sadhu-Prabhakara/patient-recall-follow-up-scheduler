/* Patient Recall & Follow-up Scheduler — the local interface.
 *
 * Every rule lives in the Go package behind /api: what is due, what is missed,
 * whether consent allows a channel, what the message says. This file draws the
 * answers and works nothing out for itself.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * name or a reason is whatever the clinic typed, and it goes in as text. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var n = document.createElement(tag);
    if (className) n.className = className;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function byId(id) { return document.getElementById(id); }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function add(parent) { for (var i = 1; i < arguments.length; i++) if (arguments[i]) parent.appendChild(arguments[i]); return parent; }

  function flash(msg, level) {
    var box = byId("flash");
    box.textContent = msg || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !msg;
    if (msg) box.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var opt = { method: method, headers: {} };
    if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    return fetch(path, opt).then(function (res) {
      return res.json().then(function (payload) {
        if (!res.ok) { var e = new Error((payload && payload.error) || ("the tool answered " + res.status)); e.payload = payload; throw e; }
        return payload;
      }, function () { throw new Error("the tool answered " + res.status + " with something that is not JSON"); });
    });
  }

  var state = null, board = null;
  // Links prepared in this page, so a redraw does not lose one before it is used.
  var prepared = {};

  function long(iso) {
    if (!iso) return "";
    var p = iso.split("-"), d = new Date(Date.UTC(+p[0], +p[1] - 1, +p[2]));
    return d.toLocaleDateString("en-GB", { weekday: "short", day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });
  }
  function plural(n, one, many) { return n + " " + (n === 1 ? one : many); }

  /* ---------- tabs ---------- */
  var tabs = document.querySelectorAll("[data-tab]");
  function show(name) {
    tabs.forEach(function (t) { t.setAttribute("aria-pressed", String(t.getAttribute("data-tab") === name)); });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + name; });
    if (name === "add" && !byId("rf-from").value && state) byId("rf-from").value = state.today;
  }
  tabs.forEach(function (t) { t.addEventListener("click", function () { flash(""); show(t.getAttribute("data-tab")); }); });

  /* ---------- load ---------- */
  function reload() {
    return Promise.all([api("GET", "api/state"), api("GET", "api/board")]).then(function (r) {
      state = r[0]; board = r[1];
      if (state.today !== board.today) return reload(); // midnight passed between the two reads
      draw();
    }).catch(fail);
  }
  // A page left open overnight must not keep yesterday: redraw on return.
  document.addEventListener("visibilitychange", function () { if (!document.hidden) reload(); });
  // Nor must a tab that stays on screen all night: reload once when the day turns.
  var shownDay = new Date().toDateString();
  setInterval(function () { var d = new Date().toDateString(); if (d !== shownDay) { shownDay = d; reload(); } }, 60000);

  function draw() {
    byId("todayline").textContent = "Today is " + long(state.today) + " on this computer's clock." +
      (state.settings.clinicName ? "" : " Put the clinic's name under Settings & data before preparing any reminder.");
    byId("dpdp-date").textContent = long(state.dpdpFrom);
    byId("horizon-text").textContent = board.horizon;
    byId("data-file").textContent = state.dataFile;
    drawList("today", board.dueToday, "No recall is due today. " + openSummary());
    drawList("missed", board.missed, "No missed recalls: every open recall is due today or later. " + openSummary());
    drawList("upcoming", board.upcoming, "Nothing due in the next " + plural(board.horizon, "day", "days") + ". " + openSummary());
    drawCounts();
    drawPatients();
    drawRecallForm();
    drawSettings();
  }

  function openSummary() {
    var c = board.counts;
    return plural(c.open, "open recall", "open recalls") + " on the register in all, " + c.later + " due after the coming-up window; " +
      c.attended + " closed as attended, " + c.cancelled + " cancelled. A recall that was never typed in cannot appear here.";
  }

  function drawCounts() {
    [["today", board.dueToday], ["missed", board.missed]].forEach(function (pair) {
      var box = byId(pair[0] + "-counts"); clear(box);
      var rows = pair[1], sent = 0, prep = 0, none = 0, blocked = 0;
      rows.forEach(function (r) {
        if (r.state.sent) sent++; else if (r.state.prepared.length) prep++; else none++;
        if (!r.channels.some(function (c) { return c.allowed; })) blocked++;
      });
      [[rows.length, pair[0] === "today" ? "due today" : "missed", pair[0] === "missed" && rows.length ? "red" : "grey"],
       [none, "no reminder yet", none ? "amber" : "grey"], [prep, "prepared, not ticked sent", prep ? "amber" : "grey"],
       [sent, "ticked as sent", "green"], [blocked, "no channel open", blocked ? "red" : "grey"]].forEach(function (c) {
        add(box, add(el("div", "c " + c[2]), el("div", "n", c[0]), el("div", "l", c[1])));
      });
    });
  }

  /* ---------- a recall row ---------- */
  function statusChip(r) {
    if (r.status === "missed") return el("span", "chip red", "missed · " + plural(r.days, "day", "days") + " overdue");
    if (r.status === "due-today") return el("span", "chip amber", "due today");
    return el("span", "chip green", "in " + plural(r.days, "day", "days"));
  }

  function reminderLine(r) {
    var s = r.state;
    if (s.sent) return el("p", "rem ok", "Reminder about this date: " + (s.sent.channel === "call" ? "called" : "sent by " + state.channels[s.sent.channel]) + " on " + long(s.sent.on) + " (as ticked by the clinic).");
    if (s.prepared.length) return el("p", "rem warn", "Reminder prepared (" + s.prepared.map(function (c) { return state.channels[c]; }).join(", ") + ") but not ticked as sent. Preparing is not sending.");
    return el("p", "rem warn", "No reminder about this date has been sent.");
  }

  function renderRow(r) {
    var li = el("li", "rowcard");
    var head = el("div", "rhead");
    add(head, el("strong", "who", r.patientName), r.contactName ? el("span", "for", "reminder to " + r.contactName) : null, statusChip(r));
    add(li, head);
    add(li, el("p", "meta", r.kindLabel + " · due " + long(r.state.due) + " · set " + long(r.setOn) + " · " + r.recallId + " / " + r.patientId));
    add(li, el("p", "reason", "Reason (clinic only): " + r.reason));
    r.lookalikes.forEach(function (l) {
      add(li, el("p", "look", "Look-alike: " + l.name + " (" + l.id + ") has the " + l.why.replace("same ", "") + ". Check the visit was not recorded under that record, and that one message is not about the other person."));
    });
    add(li, reminderLine(r));
    add(li, el("p", "phone", r.phone ? "Phone: " + r.phone + (r.phoneError ? " — " + r.phoneError : "") : "No phone recorded."));

    var acts = el("div", "acts");
    r.channels.forEach(function (c) {
      if (c.allowed) {
        var b = el("button", "btn ghost small", c.channel === "call" ? "Prepare a call" : "Prepare " + c.label);
        b.type = "button";
        b.addEventListener("click", function () { prepare(r, c.channel); });
        add(acts, b);
      } else {
        add(acts, el("span", "why", c.label + ": " + (r.phoneError && c.why.indexOf("given") >= 0 ? "phone number not usable" : c.why)));
      }
    });
    add(li, acts);

    var out = el("div", "prep");
    r.state.prepared.forEach(function (ch) { add(out, preparedBox(r, ch)); });
    add(li, out);
    add(li, changeForm(r));
    return li;
  }

  function preparedBox(r, ch) {
    var key = r.recallId + "|" + r.state.due + "|" + ch, p = prepared[key];
    var box = el("div", "prepbox");
    if (p) {
      if (p.text) add(box, el("p", "msg", p.text));
      var a = el("a", "btn primary small", ch === "call" ? "Call " + p.phone : "Open " + state.channels[ch] + " with this message");
      a.href = p.link; a.rel = "noopener noreferrer"; if (ch === "whatsapp") a.target = "_blank";
      add(box, a);
      add(box, el("p", "hint", "Opening the link sends nothing. Check the number (+" + p.phone + ") and the words, press send yourself, then tick below."));
    } else {
      add(box, el("p", "hint", state.channels[ch] + " prepared earlier. Prepare it again to reopen the link."));
    }
    if (!r.state.sent || r.state.sent.channel !== ch) {
      var row = el("div", "sentrow");
      var id = "sent-on-" + r.recallId + "-" + ch;
      var lab = el("label", null, "Sent on"); lab.htmlFor = id;
      var inp = el("input"); inp.type = "date"; inp.id = id; inp.max = state.today; inp.value = state.today;
      var b = el("button", "btn ghost small", ch === "call" ? "I called them" : "I sent it");
      b.type = "button";
      b.addEventListener("click", function () {
        event_(r, { type: "sent", channel: ch, on: inp.value }, ch === "call" ? "Call recorded." : "Recorded as sent by " + state.channels[ch] + ".");
      });
      add(box, add(row, lab, inp, b));
    }
    return box;
  }

  function prepare(r, ch) {
    api("POST", "api/recall/event", { recallId: r.recallId, type: "prepared", channel: ch }).then(function (res) {
      prepared[r.recallId + "|" + res.event.forDue + "|" + ch] = { text: res.event.text, link: res.link, phone: res.event.phone };
      flash("Prepared, not sent. Open the link, send it yourself, then tick that you sent it.", "ok");
      return reload();
    }).catch(fail);
  }

  function event_(r, body, done) {
    body.recallId = r.recallId;
    api("POST", "api/recall/event", body).then(function () { flash(done, "ok"); return reload(); }).catch(fail);
  }

  var changeSeq = 0;
  function changeForm(r) {
    var d = el("details", "change");
    add(d, el("summary", null, "Record a visit, a new date or a cancellation"));
    var n = ++changeSeq;
    function field(label, input, id) { input.id = id; var f = el("div", "field"); var l = el("label", null, label); l.htmlFor = id; return add(f, l, add(el("div", "inp"), input)); }
    var type = el("select");
    [["attended", "Patient came in"], ["rescheduled", "Move to a new date"], ["cancelled", "Cancel this recall"]].forEach(function (o) {
      var opt = el("option", null, o[1]); opt.value = o[0]; add(type, opt);
    });
    var on = el("input"); on.type = "date"; on.max = state.today; on.value = state.today;
    var due = el("input"); due.type = "date";
    var note = el("input"); note.type = "text"; note.maxLength = 300;
    var tf = field("What happened", type, "ch-type-" + n);
    var onf = field("On", on, "ch-on-" + n);
    var duef = field("New due date", due, "ch-due-" + n);
    var notef = field("Note (needed to move, cancel or for a visit dated on the day the recall was set)", note, "ch-note-" + n);
    function sync() { duef.hidden = type.value !== "rescheduled"; onf.hidden = type.value === "rescheduled"; }
    type.addEventListener("change", sync); sync();
    var b = el("button", "btn primary small", "Record it"); b.type = "button";
    b.addEventListener("click", function () {
      var body = { type: type.value, note: note.value };
      if (type.value === "rescheduled") body.newDue = due.value; else body.on = on.value;
      event_(r, body, type.value === "attended" ? "Visit recorded; the recall is closed." : type.value === "rescheduled" ? "Moved to " + long(due.value) + ". A reminder about the old date no longer counts." : "Recall cancelled.");
    });
    return add(d, tf, onf, duef, notef, add(el("div", "btnrow"), b));
  }

  function drawList(name, rows, emptyText) {
    var list = byId(name + "-rows"); clear(list);
    rows.forEach(function (r) { add(list, renderRow(r)); });
    var empty = byId(name + "-empty");
    empty.hidden = rows.length > 0;
    empty.textContent = emptyText;
  }

  /* ---------- patients ---------- */
  var pform = byId("patient-form");
  function savePatient(addAnyway) {
    var body = { id: byId("pf-id").value, name: byId("pf-name").value, contactName: byId("pf-contact").value, phone: byId("pf-phone").value, addAnyway: !!addAnyway };
    var box = byId("pf-lookalikes"); clear(box);
    api("POST", "api/patient", body).then(function (p) {
      flash("Saved " + p.name + " (" + p.id + "). Record their consent below before preparing any reminder.", "ok");
      resetPatientForm();
      return reload();
    }).catch(function (e) {
      if (e.payload && e.payload.lookalikes) {
        add(box, el("p", "look", e.message));
        var b = el("button", "btn ghost", "This is a different person: save anyway"); b.type = "button";
        b.addEventListener("click", function () { savePatient(true); });
        add(box, b);
        flash("Not saved yet: check the look-alikes below.", "bad");
        return;
      }
      fail(e);
    });
  }
  pform.addEventListener("submit", function (ev) { ev.preventDefault(); savePatient(false); });
  function resetPatientForm() { pform.reset(); byId("pf-id").value = ""; byId("pf-save").textContent = "Save patient"; clear(byId("pf-lookalikes")); }
  byId("pf-clear").addEventListener("click", resetPatientForm);
  byId("pt-find").addEventListener("input", drawPatients);

  function key(s) { return (s || "").toLowerCase().replace(/[^\p{L}\p{N}]/gu, ""); }

  var consentSeq = 0;
  function consentForm(p) {
    var d = el("details", "change");
    add(d, el("summary", null, "Record consent or a withdrawal"));
    var n = ++consentSeq, f = el("div");
    function field(label, input, id, hint) { input.id = id; var w = el("div", "field"); var l = el("label", null, label); l.htmlFor = id; if (hint) add(l, el("span", "hint", " " + hint)); return add(w, l, add(el("div", "inp"), input)); }
    var act = el("select");
    [["grant", "Consent given"], ["withdraw", "Consent withdrawn"]].forEach(function (o) { var opt = el("option", null, o[1]); opt.value = o[0]; add(act, opt); });
    var fs = el("fieldset", "chans"); add(fs, el("legend", null, "For which channels"));
    var boxes = {};
    ["whatsapp", "sms", "call"].forEach(function (c) {
      var id = "cn-" + n + "-" + c, lab = el("label"), cb = el("input"); cb.type = "checkbox"; cb.id = id; cb.value = c; lab.htmlFor = id;
      boxes[c] = cb; add(fs, add(lab, cb, document.createTextNode(" " + state.channels[c])));
    });
    var on = el("input"); on.type = "date"; on.max = state.today; on.value = state.today;
    var notice = el("input"); notice.type = "date"; notice.max = state.today; notice.value = state.today;
    var by = el("input"); by.type = "text"; by.maxLength = 300; by.placeholder = p.contactName ? p.contactName + ", parent" : "patient";
    var how = el("input"); how.type = "text"; how.maxLength = 300; how.placeholder = "signed slip, consent folder 2027";
    var noticeF = field("Notice given on", notice, "cn-notice-" + n, "the day they were told what the clinic keeps and why");
    var byF = field("Given by", by, "cn-by-" + n, "the patient, or a child's parent or guardian");
    var howF = field("How it was recorded", how, "cn-how-" + n, "and where that record is kept");
    function sync() { var g = act.value === "grant"; noticeF.hidden = byF.hidden = howF.hidden = !g; }
    act.addEventListener("change", sync); sync();
    var b = el("button", "btn primary small", "Record it"); b.type = "button";
    b.addEventListener("click", function () {
      var chans = Object.keys(boxes).filter(function (c) { return boxes[c].checked; });
      api("POST", "api/consent", { patientId: p.id, action: act.value, channels: chans, on: on.value, noticeOn: act.value === "grant" ? notice.value : "", givenBy: by.value, how: how.value })
        .then(function () { flash(act.value === "grant" ? "Consent recorded." : "Withdrawal recorded: nothing more will be prepared on those channels.", "ok"); return reload(); }).catch(fail);
    });
    add(f, field("What happened", act, "cn-act-" + n), fs, field("On", on, "cn-on-" + n), noticeF, byF, howF, add(el("div", "btnrow"), b));
    return add(d, f);
  }

  function eraseForm(p) {
    var d = el("details", "change danger");
    add(d, el("summary", null, "Erase this patient"));
    add(d, el("p", "hint", "Removes " + p.name + ", every recall and every reminder record under them from the data file. It cannot be undone, except from a backup copy of the file. Use it when a patient asks to be erased."));
    var id = "er-" + p.id, inp = el("input"); inp.type = "text"; inp.id = id;
    var lab = el("label", null, "Type the name to confirm"); lab.htmlFor = id;
    var b = el("button", "btn ghost small", "Erase"); b.type = "button";
    b.addEventListener("click", function () {
      api("POST", "api/patient/erase", { id: p.id, confirmName: inp.value }).then(function (res) {
        flash("Erased " + res.erased + " and " + plural(res.recalls, "recall", "recalls") + ".", "ok"); return reload();
      }).catch(fail);
    });
    return add(d, add(el("div", "field"), lab, add(el("div", "inp"), inp)), add(el("div", "btnrow"), b));
  }

  var evLabel = { prepared: "Prepared", sent: "Ticked sent", attended: "Came in", rescheduled: "Moved", cancelled: "Cancelled", reopened: "Reopened" };
  function history(c) {
    var li = el("li", "hist");
    var st = c.status === "attended" ? "attended " + long(c.state.closedOn) : c.status === "cancelled" ? "cancelled" : c.status === "missed" ? "missed" : c.status === "due-today" ? "due today" : "open";
    add(li, el("p", "meta", c.id + " · " + kindPhrase(c.kind) + " · due " + long(c.state.due) + " · " + st));
    add(li, el("p", "reason", "Reason: " + c.reason));
    if (c.events.length) {
      var ol = el("ol", "events");
      c.events.forEach(function (e) {
        var t = evLabel[e.type] + " " + (e.type === "rescheduled" ? "from " + long(e.forDue) + " to " + long(e.newDue) : "on " + long(e.on));
        if (e.channel) t += " · " + state.channels[e.channel];
        if (e.phone) t += " to +" + e.phone;
        if (e.note) t += " · " + e.note;
        t += " · typed in " + new Date(e.recordedAt).toLocaleString("en-GB");
        add(ol, el("li", null, t));
      });
      add(li, ol);
    }
    if (c.status === "attended" || c.status === "cancelled") {
      var n = el("input"); n.type = "text"; n.id = "ro-" + c.id; n.maxLength = 300;
      var lab = el("label", null, "Reopen — why"); lab.htmlFor = n.id;
      var b = el("button", "btn ghost small", "Reopen"); b.type = "button";
      b.addEventListener("click", function () { event_({ recallId: c.id }, { type: "reopened", note: n.value }, "Reopened."); });
      add(li, add(el("div", "sentrow"), lab, n, b));
    }
    return li;
  }
  function kindPhrase(k) { for (var i = 0; i < state.kinds.length; i++) if (state.kinds[i].code === k) return state.kinds[i].phrase; return k; }

  function drawPatients() {
    if (!state) return;
    var list = byId("patient-rows"); clear(list);
    var q = key(byId("pt-find").value);
    var shown = state.patients.filter(function (p) { return !q || key(p.name).indexOf(q) >= 0 || key(p.contactName).indexOf(q) >= 0 || key(p.phone).indexOf(q) >= 0; });
    shown.forEach(function (p) {
      var li = el("li", "rowcard");
      add(li, add(el("div", "rhead"), el("strong", "who", p.name), p.contactName ? el("span", "for", "reminders to " + p.contactName) : null, el("span", "chip", p.id)));
      add(li, el("p", "phone", p.phone ? "Phone: " + p.phone : "No phone recorded."));
      var cons = el("ul", "consent");
      ["whatsapp", "sms", "call"].forEach(function (c) { var s = p.consentNow[c]; add(cons, el("li", s.allowed ? "ok" : "no", (s.allowed ? "Yes — " : "No — ") + s.why)); });
      add(li, cons);
      if (p.withdrawnAll) add(li, el("p", "look", "Every consent this patient gave is withdrawn. Offer to erase their record."));
      if (p.consent.length) {
        var ol = el("ol", "events");
        p.consent.forEach(function (e) {
          add(ol, el("li", null, (e.action === "grant" ? "Consent " : "Withdrawn ") + e.channels.map(function (c) { return state.channels[c]; }).join(", ") + " on " + long(e.on) +
            (e.action === "grant" ? " · notice " + long(e.noticeOn) + " · by " + e.givenBy + " · " + e.how : "") + " · typed in " + new Date(e.recordedAt).toLocaleString("en-GB")));
        });
        add(li, ol);
      }
      var edit = el("button", "btn ghost small", "Edit name or phone"); edit.type = "button";
      edit.addEventListener("click", function () {
        byId("pf-id").value = p.id; byId("pf-name").value = p.name; byId("pf-contact").value = p.contactName || ""; byId("pf-phone").value = p.phone;
        byId("pf-save").textContent = "Save changes to " + p.id; byId("pf-name").focus();
      });
      var rec = el("button", "btn ghost small", "Add a recall"); rec.type = "button";
      rec.addEventListener("click", function () { show("add"); byId("rf-patient").value = p.id; byId("rf-kind").focus(); });
      add(li, add(el("div", "acts"), edit, rec));
      add(li, consentForm(p));
      if (p.recalls.length) {
        var d = el("details", "change"); add(d, el("summary", null, plural(p.recalls.length, "recall", "recalls") + " and their history"));
        var ul = el("ul", "hists"); p.recalls.forEach(function (c) { add(ul, history(c)); });
        add(li, add(d, ul));
      }
      add(li, eraseForm(p));
      add(list, li);
    });
    var empty = byId("patient-empty");
    empty.hidden = shown.length > 0;
    empty.textContent = state.patients.length ? "No patient matches that search." : "No patients yet. Add one above.";
  }

  /* ---------- add a recall ---------- */
  var dueFromHelper = false;
  function drawRecallForm() {
    var sel = byId("rf-patient"), keep = sel.value; clear(sel);
    var none = el("option", null, "— choose a patient —"); none.value = ""; add(sel, none);
    state.patients.forEach(function (p) { var o = el("option", null, p.name + (p.contactName ? " (via " + p.contactName + ")" : "") + " · " + p.id); o.value = p.id; add(sel, o); });
    sel.value = keep;
    var kind = byId("rf-kind"), k = kind.value; clear(kind);
    state.kinds.forEach(function (x) { var o = el("option", null, x.phrase); o.value = x.code; add(kind, o); });
    if (k) kind.value = k;
    byId("rf-imm-note").hidden = kind.value !== "immunization";
  }
  byId("rf-kind").addEventListener("change", function () { byId("rf-imm-note").hidden = this.value !== "immunization"; });
  // A worked-out date belongs to the interval it came from: change the interval and it goes.
  ["rf-n", "rf-unit", "rf-from"].forEach(function (id) {
    byId(id).addEventListener("input", function () { if (dueFromHelper) { byId("rf-due").value = ""; byId("rf-work-out").textContent = "Interval changed: work the date out again."; dueFromHelper = false; } });
  });
  byId("rf-due").addEventListener("input", function () { dueFromHelper = false; byId("rf-work-out").textContent = ""; });
  byId("rf-work").addEventListener("click", function () {
    var from = byId("rf-from").value, n = byId("rf-n").value, unit = byId("rf-unit").value;
    api("GET", "api/recall-date?from=" + encodeURIComponent(from) + "&n=" + encodeURIComponent(n) + "&unit=" + encodeURIComponent(unit)).then(function (r) {
      byId("rf-due").value = r.date; dueFromHelper = true;
      byId("rf-work-out").textContent = n + " " + unit + " after " + long(from) + " is " + r.long + (unit === "months" ? ". A month from the 31st lands on the last day of a shorter month." : ".");
    }).catch(fail);
  });
  byId("recall-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "api/recall", { patientId: byId("rf-patient").value, kind: byId("rf-kind").value, reason: byId("rf-reason").value, dueOn: byId("rf-due").value }).then(function (res) {
      var msg = "Recall " + res.recall.id + " set for " + long(res.recall.dueOn) + ".";
      if (res.status === "missed") msg += " That day has already passed, so it is on the Missed recalls list now.";
      if (res.status === "due-today") msg += " It is due today, so it is on the Due today list.";
      flash(msg, "ok");
      byId("rf-reason").value = ""; byId("rf-due").value = ""; byId("rf-n").value = ""; byId("rf-work-out").textContent = ""; dueFromHelper = false;
      return reload();
    }).catch(fail);
  });

  /* ---------- settings ---------- */
  function drawSettings() {
    var s = state.settings;
    if (document.activeElement && document.activeElement.form === byId("settings-form")) return;
    byId("sf-name").value = s.clinicName; byId("sf-phone").value = s.clinicPhone; byId("sf-market").value = s.market; byId("sf-days").value = s.upcomingDays;
  }
  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var days = parseInt(byId("sf-days").value, 10);
    if (!/^\d+$/.test(byId("sf-days").value.trim())) { fail(new Error("The coming-up window must be a whole number of days, not \"" + byId("sf-days").value + "\".")); return; }
    api("PUT", "api/settings", { clinicName: byId("sf-name").value, clinicPhone: byId("sf-phone").value, market: byId("sf-market").value, upcomingDays: days })
      .then(function () { flash("Settings saved.", "ok"); return reload(); }).catch(fail);
  });

  byId("missed-print").addEventListener("click", function () { window.print(); });

  reload();
})();
