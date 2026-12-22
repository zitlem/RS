// Phones and tablets: a key bar, the on-screen keyboard, and finger gestures.
// The page's mouse code is in app.js; its act(), driving() and pointer are used here.
"use strict";
const view = { zoom: 1, x: 0, y: 0 }; // zoom is relative to fitting the whole screen
const fingers = new Map();
const sticky = new Set(); // modifier keys waiting for the next key
let direct = false; // false: the screen works as a touchpad. true: touch where you mean
let gesture = null;
let lastTap = 0;

const touching = () => $("view").classList.contains("touch");

function useTouch() {
  if (touching()) return;
  $("view").classList.add("touch");
  document.body.classList.add("touch");
  $("bar").hidden = false;
  layout();
}

// ---- zoom, and following the pointer ----

const fit = () => Math.min($("frame").clientWidth / $("canvas").width, $("frame").clientHeight / $("canvas").height);
const shown = () => fit() * view.zoom; // screen pixels shown per page pixel

function layout() {
  if (!touching()) return;
  const frame = $("frame");
  const scale = shown();
  const keep = (at, content, room) => (content <= room ? (room - content) / 2 : Math.min(0, Math.max(room - content, at)));
  view.x = keep(view.x, $("canvas").width * scale, frame.clientWidth);
  view.y = keep(view.y, $("canvas").height * scale, frame.clientHeight);
  $("canvas").style.transform = `translate(${view.x}px, ${view.y}px) scale(${scale})`;
  $("cursor").hidden = direct || !driving();
  $("cursor").style.transform = `translate(${view.x + pointer.x * scale}px, ${view.y + pointer.y * scale}px)`;
}

// follow moves the picture so the pointer stays away from the edges.
function follow() {
  const frame = $("frame");
  for (const [side, room] of [["x", frame.clientWidth], ["y", frame.clientHeight]]) {
    const at = view[side] + pointer[side] * shown();
    const margin = room * 0.2;
    if (at < margin) view[side] += margin - at;
    else if (at > room - margin) view[side] -= at - (room - margin);
  }
  layout();
}

// zoomAt changes the zoom, keeping what is under the point (px, py) of the frame in place.
function zoomAt(zoom, px, py) {
  const before = shown();
  view.zoom = Math.max(1, Math.min(8, zoom));
  view.x = px - ((px - view.x) / before) * shown();
  view.y = py - ((py - view.y) / before) * shown();
  layout();
}

// ---- fingers ----

const inFrame = (event) => {
  const box = $("frame").getBoundingClientRect();
  return { x: event.clientX - box.left, y: event.clientY - box.top };
};
const middle = () => {
  const [a, b] = [...fingers.values()];
  return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, apart: Math.hypot(a.x - b.x, a.y - b.y) };
};
const onScreen = (p) => ({
  x: Math.max(0, Math.min($("canvas").width - 1, Math.round((p.x - view.x) / shown()))),
  y: Math.max(0, Math.min($("canvas").height - 1, Math.round((p.y - view.y) / shown()))),
});

function press(b) {
  if (driving()) act({ t: "down", b, ...pointer });
}
function lift(b) {
  if (driving()) act({ t: "up", b, ...pointer });
}
function click(b) {
  press(b);
  lift(b);
}

function touchStart(event) {
  if (event.pointerType === "mouse") return;
  useTouch();
  event.preventDefault();
  event.stopPropagation(); // app.js treats the canvas as a mouse
  $("frame").setPointerCapture(event.pointerId);
  const p = inFrame(event);
  fingers.set(event.pointerId, p);
  if (fingers.size === 1) {
    gesture = { kind: "one", start: p, at: Date.now(), moved: false, held: false, again: Date.now() - lastTap < 300 };
    if (direct) pointer = onScreen(p);
    gesture.long = setTimeout(() => {
      if (!gesture || gesture.moved || fingers.size !== 1) return;
      gesture.kind = "done";
      click(2); // a long press is a right click
      navigator.vibrate?.(30);
    }, 550);
  } else if (fingers.size === 2) {
    clearTimeout(gesture.long);
    if (gesture.held) lift(0);
    gesture = { kind: "two", start: middle(), last: middle(), at: gesture.at, mode: "" };
  }
}

function touchMove(event) {
  if (event.pointerType === "mouse" || !fingers.has(event.pointerId)) return;
  event.stopPropagation();
  const before = fingers.get(event.pointerId);
  const p = inFrame(event);
  fingers.set(event.pointerId, p);
  if (gesture.kind === "one") {
    if (!gesture.moved && Math.hypot(p.x - gesture.start.x, p.y - gesture.start.y) < 8) return;
    if (!gesture.moved) {
      gesture.moved = true;
      clearTimeout(gesture.long);
      // Direct: a drag holds the button. Touchpad: only a tap followed by a drag does.
      if (direct || gesture.again) {
        gesture.held = true;
        press(0);
      }
    }
    if (direct) {
      pointer = onScreen(p);
    } else {
      const speed = 1.4 / shown();
      pointer = {
        x: Math.max(0, Math.min($("canvas").width - 1, Math.round(pointer.x + (p.x - before.x) * speed))),
        y: Math.max(0, Math.min($("canvas").height - 1, Math.round(pointer.y + (p.y - before.y) * speed))),
      };
      follow();
    }
    if (driving()) act({ t: "move", ...pointer });
  } else if (gesture.kind === "two" && fingers.size === 2) {
    const now = middle();
    if (!gesture.mode) {
      const spread = Math.abs(now.apart - gesture.start.apart);
      const travel = Math.hypot(now.x - gesture.start.x, now.y - gesture.start.y);
      if (Math.max(spread, travel) < 14) return;
      gesture.mode = spread > travel ? "zoom" : "scroll";
    }
    if (gesture.mode === "zoom") {
      view.x += now.x - gesture.last.x;
      view.y += now.y - gesture.last.y;
      zoomAt((view.zoom * now.apart) / gesture.last.apart, now.x, now.y);
    } else if (driving()) {
      const turn = (d) => Math.max(-1200, Math.min(1200, Math.round(d * 4)));
      const dx = turn(gesture.last.x - now.x);
      const dy = turn(now.y - gesture.last.y);
      if (dx || dy) act({ t: "wheel", dx, dy, ...pointer });
    }
    gesture.last = now;
  }
}

function touchEnd(event) {
  if (event.pointerType === "mouse" || !fingers.delete(event.pointerId)) return;
  event.stopPropagation();
  const cancelled = event.type === "pointercancel";
  if (gesture.kind === "one") {
    clearTimeout(gesture.long);
    if (gesture.held) lift(0);
    else if (!cancelled && !gesture.moved) {
      click(0);
      lastTap = Date.now();
    }
    gesture.kind = "done";
  } else if (gesture.kind === "two") {
    if (!cancelled && !gesture.mode && Date.now() - gesture.at < 400) click(2); // two-finger tap
    gesture.kind = "done";
  }
  layout();
}

for (const [type, handler] of [["pointerdown", touchStart], ["pointermove", touchMove], ["pointerup", touchEnd], ["pointercancel", touchEnd]]) {
  $("frame").addEventListener(type, handler, { capture: true });
}
$("frame").addEventListener("contextmenu", (event) => touching() && event.preventDefault());

// ---- keys ----

let modifiers = {};
const common = [
  ["Esc", "Escape"], ["Tab", "Tab"], ["Enter", "Enter"], ["⌫", "Backspace"], ["Del", "Delete"],
  ["←", "ArrowLeft"], ["↑", "ArrowUp"], ["↓", "ArrowDown"], ["→", "ArrowRight"],
];
const paging = [["Home", "Home"], ["End", "End"], ["PgUp", "PageUp"], ["PgDn", "PageDown"]];
// Keys and shortcuts for a Mac, and for everything else.
const layouts = {
  mac: {
    modifiers: { Cmd: "MetaLeft", Option: "AltLeft", Shift: "ShiftLeft", Ctrl: "ControlLeft" },
    keys: [...common, ...["C", "V", "X", "Z", "A", "S", "W", "Q"].map((c) => ["Cmd+" + c, "Key" + c, "MetaLeft"]),
      ["Cmd+Tab", "Tab", "MetaLeft"], ["Spotlight", "Space", "MetaLeft"], ...paging],
  },
  other: {
    modifiers: { Ctrl: "ControlLeft", Alt: "AltLeft", Shift: "ShiftLeft", Win: "MetaLeft" },
    keys: [...common, ...["C", "V", "X", "Z", "A", "S"].map((c) => ["Ctrl+" + c, "Key" + c, "ControlLeft"]),
      ["Alt+Tab", "Tab", "AltLeft"], ["Win+R", "KeyR", "MetaLeft"], ...paging,
      ["Ins", "Insert"], ["PrtScr", "PrintScreen"], ["Menu", "ContextMenu"]],
  },
};
const functionKeys = Array.from({ length: 12 }, (_, i) => ["F" + (i + 1), "F" + (i + 1)]);
const punctuation = {
  " ": "Space", ";": "Semicolon", "=": "Equal", ",": "Comma", "-": "Minus", ".": "Period",
  "/": "Slash", "`": "Backquote", "[": "BracketLeft", "\\": "Backslash", "]": "BracketRight", "'": "Quote",
};

function tap(code, holding = []) {
  if (!driving()) return;
  const held = [...new Set([...[...sticky].map((name) => modifiers[name]), ...holding])];
  for (const m of held) act({ t: "key", code: m, down: true });
  act({ t: "key", code, down: true });
  act({ t: "key", code, down: false });
  for (const m of held.reverse()) act({ t: "key", code: m, down: false });
  unstick();
}

function unstick() {
  sticky.clear();
  for (const button of $("mods").children) button.setAttribute("aria-pressed", "false");
}

// type sends characters from the on-screen keyboard. With a modifier waiting, the first is a shortcut.
function type(text) {
  if (!driving() || !text) return;
  if (sticky.size) {
    const c = text[0];
    const code = /[a-z]/i.test(c) ? "Key" + c.toUpperCase() : /[0-9]/.test(c) ? "Digit" + c : punctuation[c];
    if (code) {
      tap(code);
      text = text.slice(1);
    } else unstick();
  }
  if (text) act({ t: "text", s: text });
}

function button(parent, label, action) {
  const b = document.createElement("button");
  b.type = "button";
  b.textContent = label;
  b.addEventListener("click", () => action(b));
  parent.append(b);
  return b;
}

// buildBar fills the key rows for the system that was reached.
function buildBar() {
  const layout = theirsIsMac() ? layouts.mac : layouts.other;
  modifiers = layout.modifiers;
  sticky.clear();
  $("mods").replaceChildren();
  $("keys").replaceChildren();
  for (const name of Object.keys(modifiers)) {
    button($("mods"), name, (b) => {
      if (!sticky.delete(name)) sticky.add(name);
      b.setAttribute("aria-pressed", sticky.has(name));
    }).setAttribute("aria-pressed", "false");
  }
  for (const [label, code, holding] of layout.keys) button($("keys"), label, () => tap(code, holding ? [holding] : []));
}
button($("tools"), "⌨ Keyboard", () => (document.activeElement === $("typing") ? $("typing").blur() : openKeyboard()));
button($("tools"), "Touchpad", (b) => {
  direct = !direct;
  b.textContent = direct ? "Direct touch" : "Touchpad";
  layout();
});
button($("tools"), "Fit", () => {
  view.zoom = 1;
  layout();
});
button($("tools"), "Fn", (b) => {
  $("fnkeys").hidden = !$("fnkeys").hidden;
  b.setAttribute("aria-pressed", !$("fnkeys").hidden);
  layout();
});
buildBar();
for (const [label, code] of functionKeys) button($("fnkeys"), label, () => tap(code));
// Pressing a button must not close the on-screen keyboard.
$("bar").addEventListener("pointerdown", (event) => event.preventDefault());

// ---- the on-screen keyboard ----

// Phone keyboards rewrite whole words and often do not say which key was pressed, so
// what changed in a hidden box is what gets sent. The padding leaves Backspace something to delete.
const padding = "        ";
let before = padding;

function resetTyping() {
  $("typing").value = before = padding;
  $("typing").setSelectionRange(padding.length, padding.length);
}

function openKeyboard() {
  resetTyping();
  $("typing").focus({ preventScroll: true });
}

$("typing").addEventListener("input", (event) => {
  const now = $("typing").value;
  let same = 0;
  while (same < before.length && same < now.length && before[same] === now[same]) same++;
  for (let i = same; i < before.length; i++) tap("Backspace");
  now.slice(same).split("\n").forEach((line, i) => {
    if (i) tap("Enter");
    type(line);
  });
  before = now;
  if (!event.isComposing && (now.length < 3 || now.length > 200 || now.includes("\n"))) resetTyping();
});
$("typing").addEventListener("compositionend", () => setTimeout(resetTyping));

// ---- fitting the page to the phone, keyboard open or not ----

function resize() {
  if (window.visualViewport) document.documentElement.style.setProperty("--height", visualViewport.height + "px");
  if (!touching()) return;
  layout();
  follow();
}
window.visualViewport?.addEventListener("resize", resize);
window.addEventListener("resize", resize);
new ResizeObserver(resize).observe($("frame"));
$("control").addEventListener("change", layout);
if (matchMedia("(pointer: coarse)").matches) useTouch();
resize();
