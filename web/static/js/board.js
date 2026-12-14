// Live sprint board: re-fetch the board markup every few seconds while the tab
// is visible, so a result set on another screen shows up without a reload.
(function () {
  "use strict";
  var board = document.getElementById("board");
  if (!board) return;
  var src = board.getAttribute("data-src");
  var last = null;
  var busy = false;

  function refresh() {
    if (busy || document.hidden) return;
    busy = true;
    fetch(src, { headers: { Accept: "text/html" }, credentials: "same-origin" })
      .then(function (res) { return res.ok ? res.text() : null; })
      .then(function (html) {
        if (html !== null && html !== last) {
          if (last !== null) board.innerHTML = html; // server-rendered, escaped by html/template
          last = html;
        }
      })
      .catch(function () {})
      .then(function () { busy = false; });
  }

  refresh();
  setInterval(refresh, 4000);
  document.addEventListener("visibilitychange", refresh);
})();
