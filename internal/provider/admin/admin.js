// friendsnet provider console script. No external origins; loaded from
// /assets/admin.js under a same-origin-only content security policy.

(function () {
  "use strict";

  // Clipboard copy for elements with data-copy="<selector>". Falls back to
  // leaving the text selected so the reader can copy manually.
  function wireCopyButtons() {
    var buttons = document.querySelectorAll("button[data-copy]");
    buttons.forEach(function (btn) {
      btn.addEventListener("click", function () {
        var target = document.querySelector(btn.getAttribute("data-copy"));
        if (!target) {
          return;
        }
        target.focus();
        target.select && target.select();
        function done() {
          btn.textContent = "Copied";
          setTimeout(function () { btn.textContent = "Copy link"; }, 2500);
        }
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(target.value).then(done, function () {
            // Selection fallback stays in place.
          });
        } else {
          try {
            done();
          } catch (e) {
            // Older browsers: the selection above is the fallback.
          }
        }
      });
    });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", wireCopyButtons);
  } else {
    wireCopyButtons();
  }
})();
