// The helper's page. Text from the other computer is only ever added as text, never as HTML.
"use strict";
const $ = (id) => document.getElementById(id);
// endsAt turns seconds_left into a time. A negative number means there is no limit.
const noLimit = Number.MAX_SAFE_INTEGER;
const endsAt = (seconds) => (seconds < 0 ? noLimit : Date.now() + seconds * 1000);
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
        screen: reply.body.screen, control: reply.body.control, ends: endsAt(reply.body.seconds_left) });
      return "";
    }
  }
  return "No answer within five minutes.";
}

// The token lives in sessionStorage: it survives a reload and is gone when the tab closes.
function open(accepted) {
  session = accepted;
  sessionStorage.setItem("rsd", JSON.stringify(session));
  $("join").hidden = true;
  $("shell").hidden = false;
  $("system").textContent = "Connected: " + session.system + ". Commands run in " + session.shell + ".";
  $("tab-screen").hidden = !session.screen;
  $("drive").hidden = $("paste").hidden = !session.control;
  $("canvas").classList.toggle("driving", driving());
  if (typeof buildBar === "function") buildBar(); // touch.js loads after a saved session opens
  tick();
  watchLink();
  home();
  tab(session.screen ? "screen" : "commands");
}

// watchLink notices when their window is closed or the tunnel drops.
function notice(text) {
  $("notice").textContent = text;
  $("notice").hidden = !text;
}

async function watchLink() {
  let missed = 0;
  let asked = false; // a question was on their screen
  while (session) {
    const reply = await call("alive").catch(() => null);
    if (!session) return;
    if (reply && reply.status === 200 && "seconds_left" in reply.body) {
      missed = 0;
      session.ends = endsAt(reply.body.seconds_left);
      $("ended").hidden = true;
      if (asked && !reply.body.asking) notice("");
      asked = reply.body.asking;
    } else if ((reply && reply.status === 403) || session.ends <= Date.now() || ++missed >= 3) {
      return finish();
    } else {
      $("ended").textContent = "Lost contact. Trying again...";
      $("ended").hidden = false;
    }
    await pause(missed ? 2000 : 4000);
  }
}

function finish() {
  letGo();
  queue = [];
  session = null;
  watching++; // stops the screen view
  sessionStorage.removeItem("rsd");
  $("left").textContent = "Ended";
  $("ended").textContent = "Access has ended. To connect again, ask them for a new link and code.";
  $("ended").hidden = false;
  $("shell").classList.add("over");
  $("command").disabled = $("go").disabled = $("more").disabled = $("end").disabled = true;
  notice("");
  $("warning").hidden = true;
}

function tick() {
  if (!session) return;
  const left = Math.max(0, Math.round((session.ends - Date.now()) / 1000));
  $("more").hidden = session.ends === noLimit;
  $("left").textContent = session.ends === noLimit ? "No time limit" : left ? Math.floor(left / 60) + ":" + String(left % 60).padStart(2, "0") + " left" : "Time is up";
  const warn = session.ends !== noLimit && left > 0 && left <= 600;
  const text = warn ? "Less than " + (left <= 300 ? 5 : 10) + " minutes left. Press +30 min to ask for more." : "";
  if ($("warning").textContent !== text) $("warning").textContent = text; // read out once, not every second
  $("warning").hidden = !warn;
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

// remember keeps the folder a command ended in, so the next one starts there.
function remember(folder) {
  if (!session || !folder) return;
  session.folder = folder;
  sessionStorage.setItem("rsd", JSON.stringify(session));
  $("folder").textContent = folder;
}

// home asks where commands start, to show it before the first one.
async function home() {
  if (session.folder) return remember(session.folder);
  const reply = await call("run", { command: "", folder: "" }).catch(() => null);
  if (reply && reply.status === 200 && session && !session.folder) remember(reply.body.folder);
}

async function run(command) {
  history.push(command);
  place = history.length;
  show((session.folder || "") + "> " + command, "command");
  $("command").value = "";
  $("go").disabled = true;
  try {
    const reply = await call("run", { command, timeout: 90, folder: session.folder || "" });
    if (reply.status === 200) remember(reply.body.folder);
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
  $("go").disabled = !session;
}

// Screen view. It only asks while the tab is showing.
let watching = 0;
let offset = { x: 0, y: 0 }; // where the picture being shown is on their screen

// monitors fills the picker once it is known how many there are.
function monitors(count) {
  const picker = $("monitor");
  if (picker.length === count + 1) return;
  picker.replaceChildren(new Option("All monitors", "0"));
  for (let i = 1; i <= count; i++) picker.add(new Option("Monitor " + i, String(i)));
  picker.hidden = count < 2;
}

function tab(name) {
  letGo();
  for (const [section, button] of [["view", "screen"], ["commands", "commands"], ["files", "files"]]) {
    $(section).hidden = name !== button;
    $("tab-" + button).setAttribute("aria-pressed", name === button);
  }
  $("wrap-label").hidden = name !== "commands";
  watching++;
  if (name === "screen" && session) watch(watching);
  else if (name === "commands") $("command").focus();
}

// draw paints one reply: width, height, tile count, then x, y, length and JPEG for each tile.
async function draw(data) {
  const bytes = new DataView(data);
  const canvas = $("canvas");
  const [width, height, count] = [0, 2, 4].map((at) => bytes.getUint16(at));
  const tiles = [];
  for (let at = 6, i = 0; i < count; i++) {
    const [x, y, length] = [bytes.getUint16(at), bytes.getUint16(at + 2), bytes.getUint32(at + 4)];
    tiles.push(createImageBitmap(new Blob([new Uint8Array(data, at + 8, length)], { type: "image/jpeg" })).then((picture) => [picture, x, y]));
    at += 8 + length;
  }
  const ready = await Promise.all(tiles);
  if (canvas.width !== width || canvas.height !== height) [canvas.width, canvas.height] = [width, height];
  for (const [picture, x, y] of ready) canvas.getContext("2d").drawImage(picture, x, y);
  if (touching()) layout();
  return count;
}

async function watch(mine) {
  let full = "&full=1";
  let since = Date.now();
  let updates = 0;
  let size = 0;
  while (session && mine === watching && session.ends > Date.now()) {
    if (document.hidden) {
      await pause(500);
      continue;
    }
    try {
      const response = await fetch("screen?monitor=" + $("monitor").value + full, { headers: { "X-Support-Token": session.token }, cache: "no-store" });
      if (!response.ok) {
        const reason = (await response.json().catch(() => ({}))).error || "HTTP " + response.status;
        $("status").textContent = "No picture: " + reason + ".";
        if (response.status === 403 || response.status === 404) return;
        await pause(1500);
        continue;
      }
      offset = { x: Number(response.headers.get("X-Left")) || 0, y: Number(response.headers.get("X-Top")) || 0 };
      monitors(Number(response.headers.get("X-Monitors")) || 1);
      const data = await response.arrayBuffer();
      if (mine !== watching) return;
      if (await draw(data)) updates++;
      full = "";
      size += data.byteLength;
    } catch {
      $("status").textContent = "No picture: could not reach the computer.";
      full = "&full=1";
      await pause(1500);
      continue;
    }
    const seconds = (Date.now() - since) / 1000;
    if (seconds >= 2) {
      $("status").textContent = (updates / seconds).toFixed(1) + " updates a second, " + Math.round(size / 1024 / seconds) + " KB/s.";
      since = Date.now();
      updates = size = 0;
    }
  }
}

// Mouse and keyboard. One request is on its way at a time, so events stay in order.
let queue = [];
let sending = false;
const down = { keys: new Set(), buttons: new Set() };
const mac = /Mac|iPhone|iPad/.test(navigator.platform);
let pointer = { x: 0, y: 0 };

const driving = () => Boolean(session && session.control && $("control").checked);

function act(one) {
  if ("x" in one) one = { ...one, x: one.x + offset.x, y: one.y + offset.y }; // from this picture to their screen
  const last = queue[queue.length - 1];
  if (one.t === "move" && last && last.t === "move") queue[queue.length - 1] = one; // only the newest position matters
  else queue.push(one);
  deliver();
}

async function deliver() {
  if (sending) return;
  sending = true;
  while (queue.length) {
    try {
      const reply = await call("input", { events: queue.splice(0, 100) });
      if (reply.status !== 200) $("status").textContent = "Not done: " + problem(reply) + ".";
    } catch {
      $("status").textContent = "Not done: could not reach the computer.";
      queue = [];
    }
  }
  sending = false;
}

// letGo releases everything held, for when the page stops seeing the keys come up.
function letGo() {
  for (const code of down.keys) act({ t: "key", code, down: false });
  for (const b of down.buttons) act({ t: "up", b, ...pointer });
  down.keys.clear();
  down.buttons.clear();
}

function at(event) {
  const canvas = $("canvas");
  const box = canvas.getBoundingClientRect();
  const scale = (value, shown, real) => Math.max(0, Math.min(real - 1, Math.round((value * real) / shown)));
  return { x: scale(event.clientX - box.left, box.width, canvas.width), y: scale(event.clientY - box.top, box.height, canvas.height) };
}

$("canvas").addEventListener("pointerdown", (event) => {
  if (!driving() || event.button > 2) return;
  event.preventDefault();
  $("canvas").focus({ preventScroll: true });
  $("canvas").setPointerCapture(event.pointerId);
  pointer = at(event);
  down.buttons.add(event.button);
  act({ t: "down", b: event.button, ...pointer });
});

$("canvas").addEventListener("pointerup", (event) => {
  if (!down.buttons.delete(event.button)) return;
  pointer = at(event);
  act({ t: "up", b: event.button, ...pointer });
});

$("canvas").addEventListener("pointermove", (event) => {
  if (!driving()) return;
  pointer = at(event);
  act({ t: "move", ...pointer });
});

$("canvas").addEventListener("pointercancel", letGo);
$("canvas").addEventListener("contextmenu", (event) => driving() && event.preventDefault());

$("canvas").addEventListener("wheel", (event) => {
  if (!driving()) return;
  event.preventDefault();
  const unit = event.deltaMode === 1 ? 40 : event.deltaMode === 2 ? 400 : 1.2; // lines, pages or pixels
  const turn = (delta) => Math.max(-1200, Math.min(1200, Math.round(delta * unit)));
  act({ t: "wheel", dx: turn(event.deltaX), dy: -turn(event.deltaY), ...at(event) });
}, { passive: false });

// Between a Mac and another system, Command and Ctrl swap, so copy and paste feel the same.
const theirsIsMac = () => Boolean(session && session.system.startsWith("darwin"));
function keyName(event) {
  if (mac && !theirsIsMac()) return event.code.replace(/^Meta/, "Control");
  if (!mac && theirsIsMac()) return event.code.replace(/^Control/, "Meta");
  return event.code;
}

$("canvas").addEventListener("keydown", (event) => {
  if (!driving()) return;
  event.preventDefault();
  const altGr = event.getModifierState("AltGraph");
  const shortcut = !altGr && (event.ctrlKey || event.metaKey || (event.altKey && !mac));
  if ([...event.key].length === 1 && !shortcut) {
    act({ t: "text", s: event.key });
    return;
  }
  const code = keyName(event);
  if (!code || event.key === "Dead" || (altGr && /^(Control|Alt)/.test(code))) return;
  down.keys.add(code);
  act({ t: "key", code, down: true });
});

$("canvas").addEventListener("keyup", (event) => {
  const code = keyName(event);
  if (!down.keys.delete(code)) return;
  event.preventDefault();
  act({ t: "key", code, down: false });
  // Macs do not report other keys coming up while Command is held.
  if (mac && event.code.startsWith("Meta")) letGo();
});

$("canvas").addEventListener("blur", letGo);
window.addEventListener("blur", letGo);
$("control").addEventListener("change", () => {
  if (!$("control").checked) letGo();
  $("canvas").classList.toggle("driving", driving());
});

$("tab-files").addEventListener("click", () => tab("files"));
$("tab-screen").addEventListener("click", () => tab("screen"));
$("tab-commands").addEventListener("click", () => tab("commands"));
$("actual").addEventListener("change", () => $("frame").classList.toggle("actual", $("actual").checked));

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

$("wrap").checked = localStorage.getItem("rsd-wrap") === "1";
const wrap = () => $("screen").classList.toggle("wrap", $("wrap").checked);
$("wrap").addEventListener("change", () => { localStorage.setItem("rsd-wrap", $("wrap").checked ? "1" : "0"); wrap(); });
wrap();

// "rsd gui" passes its session after the # in the address, which is never sent to a server.
async function takeOver(token) {
  const reply = await fetch("alive", { headers: { "X-Support-Token": token }, cache: "no-store" });
  const body = await reply.json().catch(() => ({}));
  if (!reply.ok) {
    $("note").textContent = "That session is over. Enter the code to ask again.";
    return;
  }
  open({ token, system: body.system, shell: body.shell, screen: body.screen, control: body.control,
    ends: endsAt(body.seconds_left) });
}

const passed = new URLSearchParams(location.hash.slice(1)).get("token");
const saved = JSON.parse(sessionStorage.getItem("rsd") || "null");
if (passed) {
  window.history.replaceState(null, "", location.pathname); // keep the token out of the address
  takeOver(passed);
} else if (saved && saved.ends > Date.now()) {
  open(saved);
}
