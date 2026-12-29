(function () {
  "use strict";

  // --- Theme Switching (Mango Midnight Dusk / Sunlit Parchment) ---
  var root = document.documentElement;
  var themeToggle = document.getElementById("themeToggle");
  var themeLabel = document.getElementById("themeLabel");

  function setTheme(name, persist) {
    var next = name === "light" ? "light" : "dark";
    root.setAttribute("data-theme", next);
    var meta = document.getElementById("theme-color-meta");
    if (meta) {
      meta.setAttribute("content", next === "light" ? "#f5f2ea" : "#19161d");
    }
    if (themeLabel) {
      themeLabel.textContent = next === "light" ? "Sunlit Parchment" : "Midnight Dusk";
    }
    if (persist) {
      try {
        localStorage.setItem("mango-docs-theme", next);
      } catch (_) {}
    }
  }

  var saved = null;
  try {
    saved = localStorage.getItem("mango-docs-theme");
  } catch (_) {}
  if (saved === "light" || saved === "dark") {
    setTheme(saved, false);
  } else {
    setTheme("dark", false);
  }

  if (themeToggle) {
    themeToggle.addEventListener("click", function () {
      var cur = root.getAttribute("data-theme");
      setTheme(cur === "light" ? "dark" : "light", true);
    });
  }

  document.querySelectorAll("[data-pick-theme]").forEach(function (card) {
    card.addEventListener("click", function () {
      setTheme(card.getAttribute("data-pick-theme"), true);
    });
  });

  // Press 't' outside inputs to toggle theme live (like Mango Welcome Screen)
  document.addEventListener("keydown", function (e) {
    var tag = (e.target && e.target.tagName) || "";
    if (tag === "INPUT" || tag === "TEXTAREA" || e.ctrlKey || e.metaKey || e.altKey) {
      return;
    }
    if (e.key === "t") {
      var cur = root.getAttribute("data-theme");
      setTheme(cur === "light" ? "dark" : "light", true);
    }
  });

  // --- Copy Install Command ---
  var copyBtn = document.getElementById("copyInstall");
  var installCmd = document.getElementById("installCmd");
  if (copyBtn && installCmd) {
    copyBtn.addEventListener("click", function () {
      var text = installCmd.textContent.trim();
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(function () {
          copyBtn.textContent = "Copied ✓";
          setTimeout(function () { copyBtn.textContent = "Copy"; }, 1600);
        });
      }
    });
  }

  // --- Hero Media Switcher ---
  var heroImg = document.getElementById("heroPreview");
  var mediaTabs = document.querySelectorAll(".media-tab");
  mediaTabs.forEach(function (btn) {
    btn.addEventListener("click", function () {
      var src = btn.getAttribute("data-src");
      var alt = btn.getAttribute("data-alt");
      if (heroImg && src) {
        heroImg.src = src;
        if (alt) heroImg.alt = alt;
      }
      mediaTabs.forEach(function (b) { b.classList.toggle("is-active", b === btn); });
    });
  });

  // --- 3-Tab Workspace Showcase ---
  var wsBtns = document.querySelectorAll("[data-ws]");
  var wsPanels = document.querySelectorAll("[data-ws-panel]");
  wsBtns.forEach(function (btn) {
    btn.addEventListener("click", function () {
      var id = btn.getAttribute("data-ws");
      wsBtns.forEach(function (b) {
        var active = b === btn;
        b.classList.toggle("is-active", active);
        b.setAttribute("aria-selected", active ? "true" : "false");
      });
      wsPanels.forEach(function (p) {
        p.classList.toggle("is-active", p.getAttribute("data-ws-panel") === id);
      });
    });
  });

  // --- Interactive Ctrl+K Which-Key Explorer ---
  var shortcuts = [
    {
      group: "Files & Search",
      items: [
        ["Ctrl+K Space", "Fuzzy Command Palette (all commands)"],
        ["Ctrl+K p", "Quick Open file (supports :line)"],
        ["Ctrl+K /", "Project Search & Replace (Alt+R regex, Alt+W word, Tab glob, Ctrl+H replace)"],
        ["Ctrl+K f / h", "Find / Find & Replace in file (Alt+R regex, Alt+W whole-word)"],
        ["Ctrl+K g", "Go to Line"],
        ["Ctrl+K j", "Jump / Select word (2-letter labels)"],
        ["Ctrl+K b", "Focus file tree"],
        ["Ctrl+K Tab", "Filterable Open Tabs switcher (fuzzy + 1–9)"],
        ["Ctrl+K P", "Switch Project (MRU picker)"]
      ]
    },
    {
      group: "Code & +LSP Tools (Ctrl+K l)",
      items: [
        ["Ctrl+K d / r", "Go to Definition / Find References"],
        ["Ctrl+K o / l o", "Go to Symbol (file outline / workspace)"],
        ["Ctrl+K i", "Hover info (Enter focus, e expand types, v select)"],
        ["Ctrl+K n / a", "Rename Symbol / Code Actions"],
        ["Ctrl+K c / =", "Toggle line comment / Format Document"],
        ["Ctrl+K e", "File Errors popup (n/p, Enter cursor, v select)"],
        ["Ctrl+K l i / ?", "Toggle LSP Inlay Hints / LSP Status Popover"],
        ["Ctrl+K l r / c", "Restart LSPs / Configure & Install LSP"],
        ["Ctrl+K l f / l", "Select Formatter / Select Linter (Ctrl+A scope)"],
        ["Ctrl+K l e / s / S", "Project Diagnostics / Signature Help / Smart Select"]
      ]
    },
    {
      group: "View, Splits (Ctrl+K v) & Workspaces",
      items: [
        ["Alt+1 / 2 / 3", "Switch Editor / Git / Agents tab"],
        ["Ctrl+K v v / -", "Split vertical / horizontal"],
        ["Ctrl+K ←/→/↑/↓", "Switch split pane directionally"],
        ["Ctrl+K v x / b", "Close split pane / Show-Hide file tree"],
        ["Ctrl+K v m / h / g", "Markdown Preview / Git Hunk Diff / Inline Git Blame"],
        ["Ctrl+K v z / k", "Toggle Soft Word Wrap (Alt+Z) / Toggle Meow Modal Mode"],
        ["Ctrl+K v w", "Cycle ARKAW keep-awake (auto/on/off)"],
        ["Ctrl+K t / ?", "Select theme / Scrollable cheatsheet"]
      ]
    },
    {
      group: "Git Tab (Alt+2)",
      items: [
        ["Tab", "Expand / collapse inline diff"],
        ["s / u", "Stage / Unstage file, hunk, or lines"],
        ["S / U", "Stage / Unstage all changes"],
        ["v", "Visual multi-line diff selection"],
        ["x", "Discard change (confirm modal)"],
        ["c / C", "Commit / Amend commit"],
        ["z", "Git Stash modal (push / pop / apply / drop)"],
        ["b / P / F", "Branch switcher / Push / Pull"]
      ]
    },
    {
      group: "Mentor Mode (Ctrl+K m) & AI Chat",
      items: [
        ["Alt+M / Ctrl+K m m", "Toggle Mentor Mark popup / Marks list"],
        ["Alt+C / Ctrl+K m a", "Ask Mentor chat (auto-attaches file & LSP context)"],
        ["Alt+G / Ctrl+K A", "Ephemeral AI Chat popup (Esc pin while streaming, t → Agents)"],
        ["Alt+Shift+G / Ctrl+K S", "Agent Sessions & AI Chat picker (live Tab 3 PTY in Editor)"],
        ["Alt+J / Alt+K", "Scroll pinned Mentor / AI Chat popup without leaving editor"],
        ["Ctrl+K m n / p", "Next / Previous Mentor mark"],
        ["Ctrl+K m d / l", "Toggle mark done / Open Marks list"],
        ["Ctrl+K m c / x / R", "Clear done chats / Clear all chats / Reset done marks"],
        ["Ctrl+K m b / s", "Select AI backend / Switch Mentor guide"],
        ["v / y / Y / z (in popup)", "Browse & select output / Copy reply / Copy code block / Expand"]
      ]
    },
    {
      group: "Agents Tab (Alt+3)",
      items: [
        ["Ctrl+K Tab", "Sessions switcher popup (1–9)"],
        ["Ctrl+K n", "New Agent / Terminal session"],
        ["Ctrl+K b / B", "Focus sidebar / Show-Hide sidebar"],
        ["Ctrl+K x / R", "Stop session / Rename session"],
        ["Ctrl+K [ / ]", "Previous / Next session"],
        ["Ctrl+K Ctrl+K", "Send literal Ctrl+K to running terminal"]
      ]
    },
    {
      group: "Direct Shortcuts",
      items: [
        ["Ctrl+S / Q", "Save file / Quit (guards active agents)"],
        ["Ctrl+Z / Y", "Undo / Redo (or Ctrl+Shift+Z)"],
        ["Ctrl+C / X / V", "Copy / Cut (or line) / Paste"],
        ["Ctrl+D / Ctrl+U", "Add next occurrence / Undo last cursor (Multicursor)"],
        ["Ctrl+Alt+↑ / ↓", "Add cursor above / below"],
        ["Alt+Click", "Toggle cursor at click position"],
        ["Alt+Shift+↓", "Duplicate line or selection"],
        ["Ctrl+]", "Jump to matching bracket"],
        ["Alt+Z", "Toggle soft word wrap"],
        ["Alt+Shift+→", "Start Smart Select & expand"],
        ["Ctrl+Space", "LSP Completion & Snippets"],
        ["Ctrl+P", "Parameter hints / Signature help (or Ctrl+K l s)"],
        ["Alt+← / →", "Jump back / forward in history"],
        ["Tab / Shift+Tab", "Indent / Dedent selection"]
      ]
    }
  ];

  var wkGrid = document.getElementById("wkGrid");
  var wkFilter = document.getElementById("wkFilter");
  var wkCount = document.getElementById("wkCount");

  function renderShortcuts(query) {
    if (!wkGrid) return;
    var q = (query || "").trim().toLowerCase();
    wkGrid.innerHTML = "";
    var shown = 0;

    shortcuts.forEach(function (sec) {
      var matches = sec.items.filter(function (pair) {
        if (!q) return true;
        return (
          sec.group.toLowerCase().indexOf(q) !== -1 ||
          pair[0].toLowerCase().indexOf(q) !== -1 ||
          pair[1].toLowerCase().indexOf(q) !== -1
        );
      });
      if (!matches.length) return;

      var col = document.createElement("div");
      col.className = "wk-group";
      var h4 = document.createElement("h4");
      h4.textContent = sec.group;
      col.appendChild(h4);

      var ul = document.createElement("ul");
      ul.className = "wk-list";
      matches.forEach(function (pair) {
        shown++;
        var li = document.createElement("li");
        li.className = "wk-item";
        var k = document.createElement("span");
        k.className = "wk-key";
        k.textContent = pair[0];
        var d = document.createElement("span");
        d.className = "wk-desc";
        d.textContent = pair[1];
        li.appendChild(k);
        li.appendChild(d);
        ul.appendChild(li);
      });
      col.appendChild(ul);
      wkGrid.appendChild(col);
    });

    if (wkCount) {
      wkCount.textContent = shown + " shortcut" + (shown === 1 ? "" : "s");
    }
  }

  renderShortcuts("");
  if (wkFilter) {
    wkFilter.addEventListener("input", function () {
      renderShortcuts(wkFilter.value);
    });
  }
})();
