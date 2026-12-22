// The helper's page. Text from the other computer is only ever added as text, never as HTML.
"use strict";
const $ = (id) => document.getElementById(id);
const pause = (ms) => new Promise((done) => setTimeout(done, ms));
const history = [];
let session = null;
let place = 0;

// call returns {status, body}. Cloudflare's own error pages are not JSON, so body may be empty.
async function call(path, body) {
  const options = { headers: { "X-Support-Token": session ? session.token : "" }, cache: "no-store" };
  if (body) {
    options.method = "POST";
    options.headers["Content-Type"] = "application/json";
    options.body = JSON.stringify(body);
  }
  const response = await fetch(path, options);
  return { status: response.status, body: await response.json().catch(() => ({})) };
}

const problem = (reply) => reply.body.error || "HTTP " + reply.status;

async function connect(code) {
  const asked = await call("connect", { code });
  if (asked.status !== 200) return problem(asked);
  $("note").textContent = "Waiting for them to accept...";
  for (const end = Date.now() + 5 * 60000; Date.now() < end; await pause(2000)) {
    const reply = await call("connect/" + asked.body.request_id).catch(() => null);
    if (!reply || reply.status === 524) continue; // the question is still unanswered
    if (reply.status !== 200) return problem(reply);
    if (reply.body.state === "denied") return "They said no.";
    if (reply.body.state === "accepted") {
      open({ token: reply.body.token, system: reply.body.system, shell: reply.body.shell,
        ends: Date.now() + reply.body.seconds_left * 1000 });
      return "";
    }
  }
  return "No answer within five minutes.";
}

// The token lives in sessionStorage: it survives a reload and is gone when the tab closes.
function open(accepted) {
  session = accepted;
  sessionStorage.setItem("rs", JSON.stringify(session));
  $("join").hidden = true;
  $("shell").hidden = false;
  $("system").textContent = "Connected: " + session.system + ". Commands run in " + session.shell + ".";
  tick();
  $("command").focus();
}

function tick() {
  if (!session) return;
  const left = Math.max(0, Math.round((session.ends - Date.now()) / 1000));
  $("left").textContent = left ? Math.floor(left / 60) + ":" + String(left % 60).padStart(2, "0") + " left" : "Time is up";
  setTimeout(tick, 1000);
}

function show(text, kind) {
  if (!text) return;
  const block = document.createElement("pre");
  block.className = kind || "";
  block.textContent = text.replace(/\n$/, "");
  $("screen").append(block);
  $("screen").scrollTop = $("screen").scrollHeight;
}

async function run(command) {
  history.push(command);
  place = history.length;
  show("> " + command, "command");
  $("command").value = "";
  $("go").disabled = true;
  try {
    const reply = await call("run", { command, timeout: 90 });
    if (reply.status !== 200) {
      show(problem(reply), "error");
    } else {
      show(reply.body.stdout);
      show(reply.body.stderr, "error");
      if (reply.body.timed_out) show("Stopped: it took too long.", "error");
      else if (reply.body.exit_code) show("Exit code " + reply.body.exit_code, "error");
    }
  } catch {
    show("Could not reach the computer. Access may have ended.", "error");
  }
  $("go").disabled = false;
}

$("join").addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = event.target.querySelector("button");
  button.disabled = true;
  $("note").textContent = "";
  $("note").textContent = await connect($("code").value).catch(() => "Could not reach the computer.");
  button.disabled = false;
});

$("send").addEventListener("submit", (event) => {
  event.preventDefault();
  const command = $("command").value;
  if (command.trim() && !$("go").disabled) run(command);
});

$("command").addEventListener("keydown", (event) => {
  const box = event.target;
  if (event.key === "Enter" && !event.shiftKey && !event.isComposing) {
    event.preventDefault();
    $("send").requestSubmit();
  } else if ((event.key === "ArrowUp" || event.key === "ArrowDown") && !box.value.includes("\n")) {
    event.preventDefault();
    place = Math.max(0, Math.min(history.length, place + (event.key === "ArrowUp" ? -1 : 1)));
    box.value = history[place] || "";
  }
});

$("wrap").checked = localStorage.getItem("rs-wrap") === "1";
const wrap = () => $("screen").classList.toggle("wrap", $("wrap").checked);
$("wrap").addEventListener("change", () => { localStorage.setItem("rs-wrap", $("wrap").checked ? "1" : "0"); wrap(); });
wrap();

const saved = JSON.parse(sessionStorage.getItem("rs") || "null");
if (saved && saved.ends > Date.now()) open(saved);
