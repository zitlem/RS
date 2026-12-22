// The Files tab, sending text, the monitor picker, more time and ending the session.
"use strict";

// ---- files ----

const files = { dir: "", parent: "", separator: "/" };
const headers = () => ({ "X-Support-Token": session ? session.token : "" });
const sizeName = (n) => (n < 1024 ? n + " B" : n < 1048576 ? (n / 1024).toFixed(0) + " KB" : (n / 1048576).toFixed(1) + " MB");
const fileNote = (text) => ($("file-note").textContent = text);

async function browse(dir) {
  if (!session) return;
  const reply = await call("files?dir=" + encodeURIComponent(dir)).catch(() => null);
  if (!reply || reply.status !== 200) return fileNote(reply ? problem(reply) : "Could not reach the computer.");
  Object.assign(files, reply.body);
  $("dir").value = files.dir;
  $("list").replaceChildren();
  for (const entry of files.entries) {
    const row = document.createElement("button");
    row.type = "button";
    const name = document.createElement("span");
    name.textContent = (entry.dir ? "📁 " : "📄 ") + entry.name;
    const size = document.createElement("span");
    size.textContent = entry.dir ? "" : sizeName(entry.size);
    row.append(name, size);
    const path = files.dir.replace(/[/\\]$/, "") + files.separator + entry.name;
    row.addEventListener("click", () => (entry.dir ? browse(path) : take(path, entry.name)));
    $("list").append(row);
  }
  fileNote(files.more ? "Only the first 2000 are shown." : files.entries.length ? "Click a file to download it." : "This folder is empty.");
}

async function take(path, name) {
  fileNote("Downloading " + name + "...");
  try {
    const response = await fetch("file?path=" + encodeURIComponent(path), { headers: headers(), cache: "no-store" });
    if (!response.ok) return fileNote((await response.json().catch(() => ({}))).error || "HTTP " + response.status);
    const link = document.createElement("a");
    link.href = URL.createObjectURL(await response.blob());
    link.download = name;
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 60000);
    fileNote("Downloaded " + name + ".");
  } catch {
    fileNote("The download stopped.");
  }
}

async function give(chosen) {
  for (const file of chosen) {
    if (!session) return;
    if (file.size > 90 * 1048576) {
      fileNote(file.name + " is over 90 MB, which is too big to send.");
      return;
    }
    fileNote("Sending " + file.name + "...");
    try {
      const query = new URLSearchParams({ name: file.name, dir: files.dir });
      const response = await fetch("file?" + query, { method: "POST", headers: headers(), body: file });
      const body = await response.json().catch(() => ({}));
      if (!response.ok) return fileNote(body.error || "HTTP " + response.status);
      await browse(files.dir);
      fileNote("Sent: " + body.path);
    } catch {
      return fileNote("Sending stopped.");
    }
  }
}

$("up").addEventListener("click", () => browse(files.parent));
$("go-dir").addEventListener("submit", (event) => {
  event.preventDefault();
  browse($("dir").value);
});
$("upload").addEventListener("change", async () => {
  await give([...$("upload").files]);
  $("upload").value = "";
});
$("tab-files").addEventListener("click", () => {
  if (!files.dir) browse("");
});

// ---- sending text ----

$("paste").addEventListener("click", () => {
  $("paste-box").hidden = !$("paste-box").hidden;
  if (!$("paste-box").hidden) $("paste-text").focus();
});
$("paste-box").addEventListener("submit", (event) => {
  event.preventDefault();
  if (!driving()) return;
  // Sent in pieces the other side accepts; a new line or tab is pressed as a key.
  for (const part of $("paste-text").value.replace(/\r\n/g, "\n").split(/([\n\t])/)) {
    const code = part === "\n" ? "Enter" : part === "\t" ? "Tab" : "";
    if (code) {
      act({ t: "key", code, down: true });
      act({ t: "key", code, down: false });
      continue;
    }
    const letters = [...part];
    for (let i = 0; i < letters.length; i += 200) act({ t: "text", s: letters.slice(i, i + 200).join("") });
  }
  $("paste-text").value = "";
  $("paste-box").hidden = true;
});

// ---- monitors, time and ending ----

$("monitor").addEventListener("change", () => {
  letGo();
  view.zoom = 1;
  tab("screen"); // asks for a whole picture of the one chosen
});

$("more").addEventListener("click", async () => {
  const reply = await call("more", {}).catch(() => null);
  if (!reply) return notice("Could not reach the computer.");
  notice(reply.status === 202 ? "Asked them for 30 more minutes." : problem(reply));
});

$("end").addEventListener("click", async () => {
  if (!confirm("End the session? You will need a new link and code to connect again.")) return;
  const reply = await call("end", {}).catch(() => null);
  if (reply && reply.status === 200) finish();
  else notice("Could not end it. Ask them to close their window.");
});
