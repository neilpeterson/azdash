(() => {
  const root = document.documentElement;
  const $ = (s, el = document) => el.querySelector(s);

  // Themes: t cycles them, as in the app.
  const themes = root.dataset.themes.split(" ");
  const label = $("#theme-name");
  const show = () => { label.textContent = root.dataset.theme; };
  const nextTheme = () => {
    root.dataset.theme = themes[(themes.indexOf(root.dataset.theme) + 1) % themes.length];
    try { localStorage.theme = root.dataset.theme; } catch {}
    show();
  };
  show();
  $("#theme").addEventListener("click", nextTheme);

  // Copy buttons copy the code in their own box.
  for (const b of document.querySelectorAll(".copy")) {
    b.addEventListener("click", async () => {
      const code = [...b.parentElement.querySelectorAll("pre")].find((p) => p.offsetParent);
      try {
        await navigator.clipboard.writeText(code.textContent.replace(/\n$/, ""));
        b.textContent = "copied";
      } catch {
        b.textContent = "can't copy here";
      }
      setTimeout(() => { b.textContent = "copy"; }, 1500);
    });
  }

  // Install tabs.
  const tabs = [...document.querySelectorAll("[role=tab]")];
  const pick = (t) => {
    for (const x of tabs) {
      const on = x === t;
      x.setAttribute("aria-selected", on);
      x.tabIndex = on ? 0 : -1;
      document.getElementById(x.getAttribute("aria-controls")).hidden = !on;
    }
  };
  tabs.forEach((t, i) => {
    t.addEventListener("click", () => pick(t));
    t.addEventListener("keydown", (e) => {
      const d = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
      if (!d) return;
      const n = tabs[(i + d + tabs.length) % tabs.length];
      pick(n);
      n.focus();
    });
  });

  // The sidebar is a menu on narrow screens.
  const menu = $("#menu");
  if (menu) {
    const wide = matchMedia("(min-width: 60rem)");
    const fit = () => { menu.open = wide.matches; };
    wide.addEventListener("change", fit);
    fit();
  }

  // Search: every word must appear; titles count most, then headings.
  const dlg = $("#search"), input = $("input", dlg), list = $("#results"), note = $("#search-note");
  const hint = note.textContent;
  let index, sel = 0;
  const open = async () => {
    if (!dlg.open) dlg.showModal();
    input.select();
    if (index) return;
    try {
      const r = await fetch(dlg.dataset.index);
      if (!r.ok) throw new Error(r.status);
      index = await r.json();
      search();
    } catch {
      note.textContent = "The search index didn't load. Close this and try again.";
    }
  };
  const find = (q) => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    const hits = [];
    for (const d of index) {
      let score = 0;
      for (const w of words) {
        const s = (d.title.toLowerCase().includes(w) ? (d.head ? 4 : 12) : 0) +
          (d.head.toLowerCase().includes(w) ? 10 : 0) + (d.text.toLowerCase().includes(w) ? 1 : 0);
        if (!s) { score = 0; break; }
        score += s;
      }
      if (score) hits.push({ d, score });
    }
    return { words, hits: hits.sort((a, b) => b.score - a.score).slice(0, 12).map((h) => h.d) };
  };
  const snippet = (p, d, words) => {
    const at = words.map((w) => d.text.toLowerCase().indexOf(w)).filter((i) => i >= 0);
    const from = at.length ? Math.max(0, Math.min(...at) - 40) : 0;
    const s = (from ? "…" : "") + d.text.slice(from, from + 130) + "…";
    const esc = words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
    s.split(new RegExp("(" + esc.join("|") + ")", "i" + "g")).forEach((t, i) => {
      if (i % 2) p.append(Object.assign(document.createElement("mark"), { textContent: t }));
      else p.append(t);
    });
  };
  const mark = (n) => {
    const a = [...list.querySelectorAll("a")];
    if (!a.length) return;
    sel = (n + a.length) % a.length;
    a.forEach((x, i) => x.classList.toggle("on", i === sel));
    a[sel].scrollIntoView({ block: "nearest" });
  };
  const search = () => {
    list.replaceChildren();
    const q = input.value.trim();
    if (!index || !q) { note.textContent = hint; return; }
    const { words, hits } = find(q);
    note.textContent = hits.length ? hint : `Nothing matches "${q}".`;
    for (const d of hits) {
      const li = document.createElement("li"), a = document.createElement("a");
      const t = document.createElement("b"), p = document.createElement("span");
      a.href = d.url;
      t.textContent = d.title + (d.head ? " › " + d.head : "");
      snippet(p, d, words);
      a.append(t, p);
      a.addEventListener("click", () => dlg.close());
      li.append(a);
      list.append(li);
    }
    mark(0);
  };
  input.addEventListener("input", search);
  dlg.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      mark(sel + (e.key === "ArrowDown" ? 1 : -1));
    } else if (e.key === "Enter") {
      const a = list.querySelector("a.on");
      if (a && e.target === input) { e.preventDefault(); a.click(); }
    }
  });
  dlg.addEventListener("click", (e) => { if (e.target === dlg) dlg.close(); });
  $("#search-open").addEventListener("click", open);

  // Keys, as in the app: / searches, t is the next theme, [ ] step the pages.
  document.addEventListener("keydown", (e) => {
    if (e.ctrlKey || e.metaKey || e.altKey || dlg.open) return;
    if (e.target.closest("input, textarea, select, [contenteditable]")) return;
    if (e.key === "/") { e.preventDefault(); open(); }
    else if (e.key === "t") nextTheme();
    else if (e.key === "[") $("a[rel=prev]")?.click();
    else if (e.key === "]") $("a[rel=next]")?.click();
  });
})();
