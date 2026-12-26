"use strict";
(function () {
  // Every string in the data is foreign. It only ever becomes text, never markup.
  var data = JSON.parse(document.getElementById("data").textContent);
  var $ = function (id) { return document.getElementById(id); };
  var symbols = { affected: "\u00d7", unaffected: "\u00b7", absent: "\u2013", unknown: "?" };

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  }

  // Copy buttons. The fallback is for browsers without clipboard access on file://.
  function copy(text) {
    if (navigator.clipboard && window.isSecureContext) {
      return navigator.clipboard.writeText(text).catch(function () { return oldCopy(text); });
    }
    return oldCopy(text);
  }
  function oldCopy(text) {
    var t = el("textarea");
    t.value = text;
    document.body.appendChild(t);
    t.select();
    var ok = document.execCommand("copy");
    t.remove();
    return ok ? Promise.resolve() : Promise.reject(new Error("copy failed"));
  }
  document.querySelectorAll(".copy").forEach(function (b) {
    var label = b.textContent, timer;
    b.addEventListener("click", function () {
      var text = b.dataset.copyFrom ? $(b.dataset.copyFrom).textContent : b.dataset.copy;
      copy(text).then(function () { b.textContent = "Copied"; }, function () { b.textContent = "Copying failed"; })
        .then(function () {
          b.focus();
          clearTimeout(timer);
          timer = setTimeout(function () { b.textContent = label; }, 1600);
        });
    });
  });

  var grid = $("grid");
  if (!grid) return;
  var cells = Array.prototype.slice.call(grid.querySelectorAll("button.cell"));
  var byIndex = {};
  cells.forEach(function (c) { byIndex[c.dataset.i] = c; });
  function usable() { return cells.filter(function (c) { return !c.classList.contains("off"); }); }

  // The map is one tab stop; arrow keys move inside it.
  function enter(cell) {
    cells.forEach(function (c) { c.tabIndex = -1; });
    if (cell) cell.tabIndex = 0;
  }
  enter(cells[0]);
  function vertical(from, dir) {
    var a = from.getBoundingClientRect(), best = null, score = Infinity;
    usable().forEach(function (c) {
      var b = c.getBoundingClientRect(), dy = (b.top - a.top) * dir;
      if (dy < 4) return;
      var s = dy * 1000 + Math.abs(b.left - a.left);
      if (s < score) { score = s; best = c; }
    });
    return best;
  }
  grid.addEventListener("keydown", function (e) {
    var c = e.target.closest("button.cell");
    if (!c || e.altKey || e.ctrlKey || e.metaKey) return;
    var list = usable(), i = list.indexOf(c), to;
    switch (e.key) {
      case "ArrowRight": to = list[i + 1]; break;
      case "ArrowLeft": to = list[i - 1]; break;
      case "ArrowDown": to = vertical(c, 1); break;
      case "ArrowUp": to = vertical(c, -1); break;
      case "Home": to = list[0]; break;
      case "End": to = list[list.length - 1]; break;
      default: return;
    }
    e.preventDefault();
    if (to) { enter(to); to.focus(); }
  });

  // Filters.
  var buttons = document.querySelectorAll("[data-filter]");
  buttons.forEach(function (b) {
    b.addEventListener("click", function () {
      var filter = b.dataset.filter, n = 0;
      buttons.forEach(function (x) { x.setAttribute("aria-pressed", String(x === b)); });
      cells.forEach(function (c) {
        var on = !filter || data[c.dataset.i].verdict === filter;
        c.classList.toggle("off", !on);
        if (on) n++;
      });
      grid.querySelectorAll(".line").forEach(function (l) {
        l.classList.toggle("off", !l.querySelector(".cell:not(.off)"));
      });
      document.querySelectorAll("tr[data-verdict]").forEach(function (r) {
        r.hidden = Boolean(filter) && r.dataset.verdict !== filter;
      });
      $("shown").textContent = filter ? "Showing " + n + " of " + data.length + " releases." : "";
      enter(usable()[0]);
    });
  });

  // Tooltip on hover and keyboard focus.
  var tip = $("tip");
  function show(c) {
    var r = data[c.dataset.i];
    tip.textContent = "";
    tip.appendChild(el("strong", "", r.version));
    tip.appendChild(document.createTextNode(r.label + (r.published ? ", " + r.published : "")));
    tip.hidden = false;
    var b = c.getBoundingClientRect(), t = tip.getBoundingClientRect();
    var top = b.top - t.height - 8;
    tip.style.top = (top < 4 ? b.bottom + 8 : top) + "px";
    tip.style.left = Math.max(4, Math.min(b.left + b.width / 2 - t.width / 2, document.documentElement.clientWidth - t.width - 4)) + "px";
  }
  function hide() { tip.hidden = true; }
  grid.addEventListener("pointerover", function (e) {
    var c = e.target.closest("button.cell");
    if (c && e.pointerType !== "touch") show(c); else hide();
  });
  grid.addEventListener("pointerleave", hide);
  grid.addEventListener("focusin", function (e) {
    if (e.target.matches("button.cell:focus-visible")) show(e.target);
  });
  grid.addEventListener("focusout", hide);
  window.addEventListener("scroll", hide, { passive: true });
  document.addEventListener("keydown", function (e) { if (e.key === "Escape") hide(); });

  // One release.
  var dialog = $("detail"), current = 0;
  function open(i) {
    current = i;
    var r = data[i], body = $("d-body");
    hide();
    $("d-title").textContent = r.version;
    body.textContent = "";
    var big = el("p", "big");
    big.appendChild(el("span", "cell " + r.verdict, symbols[r.verdict])).setAttribute("aria-hidden", "true");
    big.appendChild(document.createTextNode(r.label.charAt(0).toUpperCase() + r.label.slice(1)));
    body.appendChild(big);
    if (r.reason) body.appendChild(el("p", "", r.reason));
    var facts = [];
    if (r.published) facts.push("published " + r.published);
    if (r.runtime) facts.push("decided in " + r.runtime);
    facts = facts.concat(r.marks || []).join(", ");
    if (facts) body.appendChild(el("p", "quiet", facts.charAt(0).toUpperCase() + facts.slice(1)));
    var attempts = r.attempts || [];
    if (!attempts.length) body.appendChild(el("p", "", "This release was not run."));
    attempts.forEach(function (a) {
      var s = body.appendChild(el("section", "attempt"));
      s.appendChild(el("h3", "", a.runtime + ": " + a.label));
      s.appendChild(el("p", "quiet", "Ended at the " + a.stage + " step after " + a.took + ", " + a.end + "."));
      if (a.reason && a.reason !== r.reason) s.appendChild(el("p", "", a.reason));
      if (a.cut) s.appendChild(el("p", "quiet", "Only the end of the output is shown."));
      if (a.output) s.appendChild(el("pre", "", a.output)).tabIndex = 0;
      else s.appendChild(el("p", "quiet", "It printed nothing."));
    });
    $("d-prev").disabled = i === 0;
    $("d-next").disabled = i === data.length - 1;
    if (!dialog.open) dialog.showModal();
    dialog.scrollTop = 0;
    $("d-title").focus();
  }
  function step(d) { if (data[current + d]) open(current + d); }
  grid.addEventListener("click", function (e) {
    var c = e.target.closest("button.cell");
    if (c) open(Number(c.dataset.i));
  });
  $("d-prev").addEventListener("click", function () { step(-1); });
  $("d-next").addEventListener("click", function () { step(1); });
  $("d-close").addEventListener("click", function () { dialog.close(); });
  dialog.addEventListener("click", function (e) { if (e.target === dialog) dialog.close(); });
  dialog.addEventListener("keydown", function (e) {
    if (e.target.tagName === "PRE") return;
    if (e.key === "ArrowLeft") step(-1);
    if (e.key === "ArrowRight") step(1);
  });
  dialog.addEventListener("close", function () {
    var c = byIndex[current];
    if (c && !c.classList.contains("off")) { enter(c); c.focus(); }
    hide();
  });
})();
