const api = document.body.dataset.api || "";
const treeRoot = document.querySelector("#tree");
const code = document.querySelector("#code");
const currentPath = document.querySelector("#current-path");
const commits = document.querySelector("#commits");

function node() {
  return { name: "", dirs: new Map(), files: [] };
}

function ensureDir(root, parts) {
  let current = root;
  for (const part of parts) {
    if (!current.dirs.has(part)) {
      const next = node();
      next.name = part;
      current.dirs.set(part, next);
    }
    current = current.dirs.get(part);
  }
  return current;
}

function buildTree(entries) {
  const root = node();
  for (const entry of entries) {
    const parts = entry.path.split("/").filter(Boolean);
    if (parts.length === 0) continue;
    if (entry.type === "tree") {
      ensureDir(root, parts);
      continue;
    }
    const parent = ensureDir(root, parts.slice(0, -1));
    parent.files.push({ name: parts[parts.length - 1], path: entry.path });
  }
  return root;
}

function renderTree(root) {
  const ul = document.createElement("ul");
  const dirs = [...root.dirs.values()].sort((a, b) => a.name.localeCompare(b.name));
  for (const dir of dirs) {
    const li = document.createElement("li");
    const label = document.createElement("span");
    label.className = "tree-dir";
    label.textContent = dir.name;
    li.append(label, renderTree(dir));
    ul.append(li);
  }
  const files = [...root.files].sort((a, b) => a.name.localeCompare(b.name));
  for (const file of files) {
    const li = document.createElement("li");
    const button = document.createElement("button");
    button.type = "button";
    button.className = "tree-file";
    button.dataset.path = file.path;
    button.textContent = file.name;
    li.append(button);
    ul.append(li);
  }
  return ul;
}

function setMessage(text) {
  code.replaceChildren();
  const p = document.createElement("p");
  p.className = "viewer-message";
  p.textContent = text;
  code.append(p);
}

function showFile(path, content) {
  currentPath.textContent = path;
  code.replaceChildren();
  const lines = content.split("\n");
  if (lines.length && lines[lines.length - 1] === "") lines.pop();
  lines.forEach((line, index) => {
    const row = document.createElement("div");
    row.className = "code-line";
    const number = document.createElement("span");
    number.className = "line-no";
    number.textContent = String(index + 1);
    const text = document.createElement("span");
    text.textContent = line === "" ? " " : line;
    if (path.endsWith(".md") && (line.startsWith("# ") || line.startsWith("## ") || line.startsWith("### "))) {
      text.className = "md-heading";
    }
    row.append(number, text);
    code.append(row);
  });
  if (lines.length === 0) setMessage("This file is empty.");
}

function selectButton(path) {
  document.querySelectorAll(".tree-file").forEach((button) => {
    button.classList.toggle("is-selected", button.dataset.path === path);
  });
}

async function openFile(path) {
  selectButton(path);
  currentPath.textContent = path;
  setMessage("Loading…");
  const response = await fetch(`${api}/blob?path=${encodeURIComponent(path)}`);
  if (!response.ok) {
    setMessage("That file is not available.");
    return;
  }
  const payload = await response.json();
  if (payload.too_large) {
    setMessage("This file is too large to show here.");
    return;
  }
  if (payload.binary) {
    setMessage("Binary file. Nothing is rendered.");
    return;
  }
  showFile(payload.path || path, payload.content || "");
}

async function loadTree() {
  const response = await fetch(`${api}/tree`);
  if (!response.ok) {
    setMessage("This publication is not available.");
    return;
  }
  const payload = await response.json();
  const entries = payload.entries || [];
  treeRoot.replaceChildren(renderTree(buildTree(entries)));
  treeRoot.addEventListener("click", (event) => {
    const button = event.target.closest("button[data-path]");
    if (!button) return;
    openFile(button.dataset.path).catch(() => setMessage("The file could not be loaded."));
  });
  const readme = entries.find((entry) => entry.type === "blob" && entry.path === "README.md");
  const first = entries.find((entry) => entry.type === "blob");
  const initial = readme || first;
  if (initial) {
    openFile(initial.path).catch(() => setMessage("The file could not be loaded."));
  } else {
    setMessage("No visible files.");
  }
}

async function loadCommits() {
  const response = await fetch(`${api}/commits`);
  if (!response.ok) return;
  const payload = await response.json();
  commits.replaceChildren();
  for (const commit of payload.commits || []) {
    const li = document.createElement("li");
    const sha = document.createElement("span");
    sha.className = "commit-sha";
    sha.textContent = commit.sha || "";
    const message = document.createElement("span");
    message.textContent = commit.message || "";
    li.append(sha, message);
    commits.append(li);
  }
}

loadTree().catch(() => setMessage("The repository could not be loaded."));
loadCommits().catch(() => {});
