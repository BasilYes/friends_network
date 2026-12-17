// friendsnet provider console script. Same-origin only, served from
// /assets/admin.js: clipboard copy, anchor expansion, topbar scroll-spy,
// and the in-place lighthouse claim poll.

(function () {
  "use strict";

  // Theme control: cycle system -> light -> dark. The cookie stores an
  // explicit choice; system removes it so CSS follows the OS preference.
  var nextTheme = { system: "light", light: "dark", dark: "system" };

  function currentTheme() {
    var theme = document.documentElement.getAttribute("data-theme");
    return theme === "light" || theme === "dark" ? theme : "system";
  }

  function renderThemeButton(btn, state) {
    btn.setAttribute("data-theme-state", state);
    var next = nextTheme[state] || "light";
    var label = "Theme: " + state + "; switch to " + next;
    btn.setAttribute("aria-label", label);
    btn.setAttribute("title", label);
    ["system", "light", "dark"].forEach(function (name) {
      var icon = btn.querySelector(".theme-icon-" + name);
      if (icon) { icon.hidden = name !== state; }
    });
  }

  function setTheme(state) {
    var root = document.documentElement;
    if (state === "system") {
      root.removeAttribute("data-theme");
      document.cookie = "friendsnet_theme=; Path=/; SameSite=Lax; Max-Age=0";
    } else {
      root.setAttribute("data-theme", state);
      document.cookie = "friendsnet_theme=" + state + "; Path=/; SameSite=Lax; Max-Age=31536000";
    }
    var btn = document.getElementById("theme-toggle");
    if (btn) { renderThemeButton(btn, state); }
  }

  function wireThemeToggle() {
    var btn = document.getElementById("theme-toggle");
    if (!btn) { return; }
    renderThemeButton(btn, currentTheme());
    btn.addEventListener("click", function () {
      var current = currentTheme();
      setTheme(nextTheme[current] || "light");
    });
  }

  // Clipboard copy for data-copy="<selector>" targets; a failed copy
  // leaves the text selected for a manual copy.
  function wireCopyButtons() {
    document.querySelectorAll("button[data-copy]").forEach(function (btn) {
      btn.addEventListener("click", function () {
        var target = document.querySelector(btn.getAttribute("data-copy"));
        if (!target) { return; }
        target.focus();
        target.select && target.select();
        function done() {
          btn.textContent = "Copied";
          setTimeout(function () { btn.textContent = "Copy link"; }, 2500);
        }
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(target.value).then(done, function () {});
        } else {
          try { done(); } catch (e) {}
        }
      });
    });
  }

  // Expand the <details> row a deep link points at; the browser has
  // already scrolled to the anchor and scroll-margin clears the topbar.
  function expandAnchorTarget() {
    if (location.hash.length < 2) { return; }
    var el = document.getElementById(location.hash.slice(1));
    if (!el) { return; }
    if (el.tagName === "DETAILS" && !el.open) { el.open = true; }
    el.scrollIntoView();
  }

  // Scroll-spy: the index marks the last section whose top passed the
  // topbar band.
  function wireScrollSpy() {
    var links = Array.prototype.slice.call(document.querySelectorAll(".nav a[data-target]"));
    if (links.length === 0) { return; }
    var byTarget = {};
    links.forEach(function (a) { byTarget[a.getAttribute("data-target")] = a; });
    var sections = Array.prototype.slice.call(document.querySelectorAll("main section[id]"))
      .filter(function (s) { return !!byTarget[s.id]; });
    if (sections.length === 0) { return; }
    var current = null;
    function setActive(id) {
      if (current === id) { return; }
      current = id;
      links.forEach(function (a) {
        if (a.getAttribute("data-target") === id) {
          a.setAttribute("aria-current", "true");
        } else {
          a.removeAttribute("aria-current");
        }
      });
    }
    function update() {
      var active = sections[0];
      for (var i = 0; i < sections.length; i++) {
        if (sections[i].getBoundingClientRect().top <= 96) { active = sections[i]; }
      }
      setActive(active.id);
    }
    window.addEventListener("scroll", update, { passive: true });
    update();
  }

  // Claim progress: poll the same-origin status endpoint; done swaps to
  // the claimed lighthouse's expanded row, a rejection keeps the preserved
  // form below usable.
  function wireClaimPanels() {
    document.querySelectorAll("[data-claim-job]").forEach(function (panel) {
      var job = panel.getAttribute("data-claim-job");
      if (!job) { return; }
      var timer = null;
      function stop() {
        if (timer) { clearTimeout(timer); timer = null; }
      }
      function fail(errText) {
        stop();
        panel.classList.add("claim-failed");
        panel.setAttribute("role", "alert");
        panel.textContent = "";
        var err = document.createElement("p");
        err.className = "flash flash-err";
        err.textContent = errText;
        panel.appendChild(err);
        var note = document.createElement("p");
        note.className = "muted";
        note.textContent = "The claim link is single-use: if the lighthouse already recorded the code, ask its operator for a fresh link. Your submission is kept in the form below.";
        panel.appendChild(note);
      }
      function poll() {
        fetch("/claims/" + encodeURIComponent(job) + "/status", { headers: { Accept: "application/json" } })
          .then(function (res) {
            if (!res.ok) { panel.remove(); stop(); return null; }
            return res.json();
          })
          .then(function (st) {
            if (!st) { return; }
            if (st.state === "done" && st.lighthouse_id) {
              stop();
              var anchor = "lighthouse-" + st.lighthouse_id;
              location.assign("/?message=" + encodeURIComponent("lighthouse claimed") +
                "&at=" + encodeURIComponent(anchor) + "#" + anchor);
            } else if (st.state === "failed") {
              fail(st.error || "the claim was rejected");
            } else {
              timer = setTimeout(poll, 2000);
            }
          })
          .catch(function () { timer = setTimeout(poll, 2000); });
      }
      timer = setTimeout(poll, 1000);
    });
  }

  function boot() {
    wireThemeToggle();
    wireCopyButtons();
    expandAnchorTarget();
    wireScrollSpy();
    wireClaimPanels();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }
})();
