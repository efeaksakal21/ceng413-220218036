// Fake live console: scrolls illustrative status lines. Not real system data.
(function () {
  "use strict";
  var feed = document.getElementById("console-feed");
  if (!feed) return;
  var lines;
  try { lines = JSON.parse(feed.getAttribute("data-lines") || "[]"); } catch (e) { lines = []; }
  if (!lines.length) return;

  var MAX = 11;
  var reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  var i = 0;

  function pad(n) { return n < 10 ? "0" + n : "" + n; }
  function stamp() {
    var d = new Date();
    return pad(d.getHours()) + ":" + pad(d.getMinutes()) + ":" + pad(d.getSeconds());
  }
  function tone(text) {
    if (text.indexOf("[ok]") === 0 || text.indexOf("[ci]") === 0) return "t-ok";
    if (text.indexOf("[warn]") === 0) return "t-warn";
    return "t-info";
  }
  function push() {
    var text = lines[i % lines.length];
    i++;
    var li = document.createElement("li");
    var ts = document.createElement("span");
    ts.className = "ts";
    ts.textContent = stamp() + "  ";
    var body = document.createElement("span");
    body.className = tone(text);
    body.textContent = text;
    li.appendChild(ts);
    li.appendChild(body);
    feed.appendChild(li);
    while (feed.children.length > MAX) feed.removeChild(feed.firstChild);
  }

  for (var k = 0; k < 6; k++) push();
  if (reduced) return;
  (function loop() {
    setTimeout(function () { push(); loop(); }, 900 + Math.random() * 1400);
  })();
})();
