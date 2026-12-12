// AI chat client. Talks only to this server's /api/chat; the gateway key never reaches the browser.
(function () {
  "use strict";
  var root = document.getElementById("chat");
  if (!root) return;
  var log = document.getElementById("chat-log");
  var form = document.getElementById("chat-form");
  var input = document.getElementById("chat-input");
  var button = form.querySelector("button");
  var history = [];
  var L = {
    you: root.dataset.you, bot: root.dataset.bot,
    thinking: root.dataset.thinking, error: root.dataset.error
  };

  function add(kind, who, text) {
    var li = document.createElement("li");
    li.className = "from-" + kind;
    var label = document.createElement("span");
    label.className = "who";
    label.textContent = who;
    var body = document.createElement("span");
    body.textContent = text; // never innerHTML: model output is untrusted
    li.appendChild(label);
    li.appendChild(body);
    log.appendChild(li);
    log.scrollTop = log.scrollHeight;
    return body;
  }

  input.addEventListener("keydown", function (e) {
    if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); form.requestSubmit(); }
  });

  form.addEventListener("submit", function (e) {
    e.preventDefault();
    var q = input.value.trim();
    if (!q || button.disabled) return;
    input.value = "";
    add("user", L.you, q);
    history.push({ role: "user", content: q });
    var pending = add("bot", L.bot, L.thinking);
    button.disabled = true;

    fetch("/api/chat", {
      method: "POST",
      headers: { "Content-Type": "application/json", "Accept": "application/json" },
      body: JSON.stringify({ messages: history.slice(-12) })
    }).then(function (r) {
      if (r.status === 401) { window.location.href = "/chat"; return null; }
      return r.json().then(function (data) { return { ok: r.ok, data: data }; });
    }).then(function (res) {
      if (!res) return;
      if (res.ok && res.data.reply) {
        pending.textContent = res.data.reply;
        history.push({ role: "assistant", content: res.data.reply });
      } else {
        history.pop();
        pending.parentNode.className = "from-error";
        pending.textContent = (res.data && res.data.error) || L.error;
      }
    }).catch(function () {
      history.pop();
      pending.parentNode.className = "from-error";
      pending.textContent = L.error;
    }).finally(function () {
      button.disabled = false;
      input.focus();
    });
  });
})();
