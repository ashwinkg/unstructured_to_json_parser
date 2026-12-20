import {
  EditorView,
  keymap,
  lineNumbers,
  highlightActiveLineGutter,
  highlightSpecialChars,
  drawSelection,
  dropCursor,
  highlightActiveLine,
  EditorState,
  Compartment,
  defaultHighlightStyle,
  syntaxHighlighting,
  indentOnInput,
  bracketMatching,
  foldGutter,
  foldKeymap,
  defaultKeymap,
  history,
  historyKeymap,
  indentWithTab,
  searchKeymap,
  highlightSelectionMatches,
  linter,
  lintGutter,
  setDiagnostics,
  json,
  jsonParseLinter,
  oneDark,
} from "/static/js/vendor/codemirror.bundle.js";

const STORAGE_INPUT_KEY = "jsonforge_last_input";
const STORAGE_THEME_KEY = "jsonforge_theme";

const themeCompartmentInput = new Compartment();
const themeCompartmentOutput = new Compartment();

let inputView = null;
let outputView = null;

function getCookie(name) {
  const parts = document.cookie.split(";").map((c) => c.trim());
  for (const part of parts) {
    if (part.startsWith(name + "=")) {
      return decodeURIComponent(part.slice(name.length + 1));
    }
  }
  return "";
}

async function apiPost(url, payload) {
  const res = await fetch(url, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-CSRF-Token": getCookie("jf_csrf"),
    },
    body: JSON.stringify(payload),
  });
  return res.json();
}

function editorTheme(isDark) {
  return isDark ? oneDark : syntaxHighlighting(defaultHighlightStyle, { fallback: true });
}

function applyEditorThemes(isDark) {
  if (inputView) {
    inputView.dispatch({ effects: themeCompartmentInput.reconfigure(editorTheme(isDark)) });
  }
  if (outputView) {
    outputView.dispatch({ effects: themeCompartmentOutput.reconfigure(editorTheme(isDark)) });
  }
}

function setServerDiagnostic(view, line, col, message) {
  if (!view || !line || line < 1) {
    if (view) view.dispatch(setDiagnostics(view.state, []));
    return;
  }
  const doc = view.state.doc;
  const clampedLine = Math.min(line, doc.lines);
  const lineInfo = doc.line(clampedLine);
  const from = Math.min(lineInfo.from + Math.max(0, (col || 1) - 1), doc.length);
  const to = Math.min(from + 1, doc.length);
  view.dispatch(
    setDiagnostics(view.state, [
      {
        from,
        to,
        severity: "error",
        message: message || "Invalid JSON",
      },
    ])
  );
  view.dispatch({
    selection: { anchor: from },
    scrollIntoView: true,
  });
}

window.jsonforgeShell = function () {
  return {
    dark: false,
    initTheme() {
      const saved = localStorage.getItem(STORAGE_THEME_KEY);
      if (saved === "dark" || (!saved && window.matchMedia("(prefers-color-scheme: dark)").matches)) {
        this.dark = true;
      }
      document.documentElement.classList.toggle("dark", this.dark);
    },
    toggleTheme() {
      this.dark = !this.dark;
      document.documentElement.classList.toggle("dark", this.dark);
      localStorage.setItem(STORAGE_THEME_KEY, this.dark ? "dark" : "light");
      applyEditorThemes(this.dark);
    },
  };
};

window.toolkitApp = function () {
  let debounceTimer = null;

  return {
    indent: "2",
    autoFormat: false,
    dragging: false,
    copied: false,
    urlInput: "",
    outputViewMode: "code",
    treeSearch: "",
    shareOpen: false,
    shareTitle: "",
    shareTags: "",
    shareDescription: "",
    shareExpiry: "24h",
    shareURL: "",
    shareError: "",
    shareCopied: false,
    inputSize: 0,
    outputSize: 0,
    status: {
      valid: true,
      message: "",
      hint: "",
      line: 0,
      column: 0,
      fixes: [],
    },

    init() {
      const isDark = document.documentElement.classList.contains("dark");
      const savedInput = localStorage.getItem(STORAGE_INPUT_KEY) || "";
      this.inputSize = new TextEncoder().encode(savedInput).length;

      const baseExtensions = [
        lineNumbers(),
        highlightActiveLineGutter(),
        highlightSpecialChars(),
        history(),
        foldGutter(),
        drawSelection(),
        dropCursor(),
        indentOnInput(),
        bracketMatching(),
        highlightActiveLine(),
        highlightSelectionMatches(),
        keymap.of([...defaultKeymap, ...historyKeymap, ...foldKeymap, ...searchKeymap, indentWithTab]),
        json(),
        EditorView.lineWrapping,
      ];

      const inputEl = document.getElementById("input-editor");
      const outputEl = document.getElementById("output-editor");

      if (inputEl && !inputView) {
        inputView = new EditorView({
          state: EditorState.create({
            doc: savedInput,
            extensions: [
              ...baseExtensions,
              lintGutter(),
              linter(jsonParseLinter(), { delay: 300 }),
              themeCompartmentInput.of(editorTheme(isDark)),
              EditorView.updateListener.of((update) => {
                if (update.docChanged) {
                  const val = update.state.doc.toString();
                  this.inputSize = new TextEncoder().encode(val).length;
                  try {
                    localStorage.setItem(STORAGE_INPUT_KEY, val);
                  } catch (_) {
                    // Ignore quota errors on huge inputs
                  }
                  if (this.autoFormat && val.trim().length > 0) {
                    clearTimeout(debounceTimer);
                    debounceTimer = setTimeout(() => this.formatJSON(), 400);
                  }
                }
              }),
            ],
          }),
          parent: inputEl,
        });
        inputEl.addEventListener("click", () => {
          if (inputView && !inputView.hasFocus) {
            inputView.focus();
          }
        });
      }

      if (outputEl && !outputView) {
        outputView = new EditorView({
          state: EditorState.create({
            doc: "",
            extensions: [
              ...baseExtensions,
              EditorState.readOnly.of(true),
              themeCompartmentOutput.of(editorTheme(isDark)),
            ],
          }),
          parent: outputEl,
        });
      }

      // Keyboard shortcuts: Ctrl/Cmd+Shift+F (Format), Ctrl/Cmd+Shift+M (Minify),
      // Ctrl/Cmd+Enter (Validate), Ctrl/Cmd+Shift+C (Copy Output)
      window.addEventListener("keydown", (e) => {
        const mod = e.ctrlKey || e.metaKey;
        if (!mod) return;
        if (e.shiftKey && e.key.toLowerCase() === "f") {
          e.preventDefault();
          this.formatJSON();
        } else if (e.shiftKey && e.key.toLowerCase() === "m") {
          e.preventDefault();
          this.minifyJSON();
        } else if (e.key === "Enter") {
          e.preventDefault();
          this.validateJSON();
        } else if (e.shiftKey && e.key.toLowerCase() === "c") {
          e.preventDefault();
          this.copyOutput();
        }
      });

      // Auto-load ?url=... query parameter if present
      const params = new URLSearchParams(window.location.search);
      const urlParam = params.get("url");
      if (urlParam) {
        this.urlInput = urlParam;
        this.loadFromURL();
      }
    },

    async loadFromURL() {
      const target = (this.urlInput || "").trim();
      if (!target) return;
      try {
        const res = await fetch(`/api/toolkit/fetch-url?url=${encodeURIComponent(target)}`);
        const data = await res.json();
        if (!data.valid) {
          this.applyResult(data);
          return;
        }
        this.setInput(data.output || "");
        this.formatJSON();
      } catch (_) {
        this.applyResult({
          valid: false,
          message: "Failed to load URL.",
          hint: "Verify the URL is publicly accessible and returns JSON.",
        });
      }
    },

    setOutputView(mode) {
      this.outputViewMode = mode;
      if (mode === "tree") this.renderTree();
      if (mode === "graph") this.renderGraph();
      if (mode === "print") this.renderPrint();
    },

    getActiveJSONText() {
      const out = outputView ? outputView.state.doc.toString().trim() : "";
      if (out) return out;
      return this.getInput().trim();
    },

    renderPrint() {
      const el = document.getElementById("json-print-container");
      if (!el) return;
      el.textContent = this.getActiveJSONText() || "// No JSON to print";
    },

    toggleTreeAll(open) {
      const container = document.getElementById("json-tree-container");
      if (!container) return;
      container.querySelectorAll("details").forEach((d) => {
        d.open = open;
      });
    },

    renderTree() {
      const container = document.getElementById("json-tree-container");
      if (!container) return;
      container.textContent = "";
      const raw = this.getActiveJSONText();
      if (!raw) {
        container.textContent = "Format or enter valid JSON to explore the tree view.";
        return;
      }
      let parsed;
      try {
        parsed = JSON.parse(raw);
      } catch (e) {
        container.textContent = "Invalid JSON: " + e.message;
        return;
      }

      const query = (this.treeSearch || "").trim().toLowerCase();
      const previewBox = document.getElementById("tree-img-preview");
      const previewImg = document.getElementById("tree-img-preview-el");
      const isImgURL = (s) =>
        typeof s === "string" &&
        /^https?:\/\/.+\.(png|jpe?g|gif|webp|svg)(\?.*)?$/i.test(s);

      const copyText = (txt) => {
        if (navigator.clipboard) navigator.clipboard.writeText(txt).catch(() => {});
      };

      const buildNode = (key, val, path) => {
        const isObj = val !== null && typeof val === "object";
        const keyStr = key === null ? "root" : String(key);

        if (!isObj) {
          const valStr = JSON.stringify(val);
          if (query && !keyStr.toLowerCase().includes(query) && !valStr.toLowerCase().includes(query)) {
            return null;
          }
          const row = document.createElement("div");
          row.className = "flex items-center gap-1.5 py-0.5 pl-4 hover:bg-slate-100 dark:hover:bg-slate-800/70 rounded group";

          const kSpan = document.createElement("span");
          kSpan.className = "text-indigo-700 dark:text-indigo-300 font-semibold";
          kSpan.textContent = key === null ? "" : `${keyStr}:`;

          const vSpan = document.createElement("span");
          vSpan.className =
            typeof val === "string"
              ? "text-emerald-700 dark:text-emerald-300 break-all"
              : typeof val === "number"
              ? "text-amber-700 dark:text-amber-300"
              : "text-purple-700 dark:text-purple-300";
          vSpan.textContent = valStr;

          if (isImgURL(val) && previewBox && previewImg) {
            vSpan.classList.add("underline", "decoration-dotted", "cursor-pointer");
            vSpan.addEventListener("mouseenter", (ev) => {
              previewImg.src = val;
              previewBox.style.left = Math.min(window.innerWidth - 220, ev.clientX + 12) + "px";
              previewBox.style.top = Math.min(window.innerHeight - 220, ev.clientY + 12) + "px";
              previewBox.classList.remove("hidden");
            });
            vSpan.addEventListener("mouseleave", () => {
              previewBox.classList.add("hidden");
            });
          }

          const actions = document.createElement("span");
          actions.className = "ml-auto opacity-0 group-hover:opacity-100 flex gap-1 text-[10px]";
          const cpPath = document.createElement("button");
          cpPath.type = "button";
          cpPath.className = "px-1.5 py-0.5 rounded bg-slate-200 dark:bg-slate-700 cursor-pointer";
          cpPath.textContent = "Copy Path";
          cpPath.onclick = () => copyText(path || "/");
          const cpVal = document.createElement("button");
          cpVal.type = "button";
          cpVal.className = "px-1.5 py-0.5 rounded bg-slate-200 dark:bg-slate-700 cursor-pointer";
          cpVal.textContent = "Copy Value";
          cpVal.onclick = () => copyText(typeof val === "string" ? val : valStr);
          actions.append(cpPath, cpVal);

          if (key !== null) row.append(kSpan);
          row.append(vSpan, actions);
          return row;
        }

        const isArr = Array.isArray(val);
        const entries = isArr ? val.map((v, i) => [i, v]) : Object.entries(val);
        const childEls = [];
        for (const [k, v] of entries) {
          const esc = String(k).replace(/~/g, "~0").replace(/\//g, "~1");
          const childPath = `${path}/${esc}`;
          const el = buildNode(k, v, childPath);
          if (el) childEls.push(el);
        }
        if (query && childEls.length === 0 && !keyStr.toLowerCase().includes(query)) {
          return null;
        }

        const details = document.createElement("details");
        details.open = true;
        details.className = "pl-3";
        const summary = document.createElement("summary");
        summary.className = "cursor-pointer py-0.5 hover:bg-slate-100 dark:hover:bg-slate-800/70 rounded select-none";
        summary.textContent = `${keyStr} ${isArr ? `[${entries.length}]` : `{${entries.length}}`}`;
        details.append(summary);
        for (const ch of childEls) details.append(ch);
        return details;
      };

      const rootEl = buildNode(null, parsed, "");
      if (rootEl) container.append(rootEl);
      else container.textContent = "No matching nodes.";
    },

    renderGraph() {
      const container = document.getElementById("json-graph-container");
      if (!container) return;
      container.textContent = "";
      const raw = this.getActiveJSONText();
      if (!raw) {
        container.textContent = "Format or enter valid JSON to view the graph.";
        return;
      }
      let parsed;
      try {
        parsed = JSON.parse(raw);
      } catch (e) {
        container.textContent = "Invalid JSON: " + e.message;
        return;
      }

      // Build a tidy horizontal tree layout (capped at 120 nodes for smooth rendering)
      const nodes = [];
      const edges = [];
      let rowCounter = 0;
      const MAX_NODES = 120;

      const visit = (label, val, depth, parentId) => {
        if (nodes.length >= MAX_NODES) return;
        const id = nodes.length;
        const isObj = val !== null && typeof val === "object";
        const display = isObj
          ? Array.isArray(val)
            ? `${label} [${val.length}]`
            : `${label} {${Object.keys(val).length}}`
          : `${label}: ${JSON.stringify(val)}`;
        const node = { id, label: display.slice(0, 34), depth, y: 0, isObj };
        nodes.push(node);
        if (parentId !== null) edges.push([parentId, id]);

        if (isObj) {
          const entries = Array.isArray(val) ? val.map((v, i) => [String(i), v]) : Object.entries(val);
          const startRow = rowCounter;
          if (entries.length === 0) {
            node.y = rowCounter++;
          } else {
            for (const [k, v] of entries) visit(k, v, depth + 1, id);
            node.y = (startRow + Math.max(startRow, rowCounter - 1)) / 2;
          }
        } else {
          node.y = rowCounter++;
        }
      };

      visit("root", parsed, 0, null);

      const colW = 210;
      const rowH = 38;
      const maxDepth = Math.max(0, ...nodes.map((n) => n.depth));
      const width = (maxDepth + 1) * colW + 40;
      const height = Math.max(200, rowCounter * rowH + 40);

      const svgNS = "http://www.w3.org/2000/svg";
      const svg = document.createElementNS(svgNS, "svg");
      svg.setAttribute("width", String(width));
      svg.setAttribute("height", String(height));
      svg.setAttribute("class", "font-mono text-[11px]");

      for (const [fromId, toId] of edges) {
        const a = nodes[fromId];
        const b = nodes[toId];
        const x1 = a.depth * colW + 175;
        const y1 = a.y * rowH + 26;
        const x2 = b.depth * colW + 15;
        const y2 = b.y * rowH + 26;
        const path = document.createElementNS(svgNS, "path");
        path.setAttribute("d", `M ${x1} ${y1} C ${(x1 + x2) / 2} ${y1}, ${(x1 + x2) / 2} ${y2}, ${x2} ${y2}`);
        path.setAttribute("fill", "none");
        path.setAttribute("stroke", "#94a3b8");
        path.setAttribute("stroke-width", "1.5");
        svg.append(path);
      }

      for (const n of nodes) {
        const x = n.depth * colW + 15;
        const y = n.y * rowH + 12;
        const rect = document.createElementNS(svgNS, "rect");
        rect.setAttribute("x", String(x));
        rect.setAttribute("y", String(y));
        rect.setAttribute("width", "160");
        rect.setAttribute("height", "28");
        rect.setAttribute("rx", "6");
        rect.setAttribute("fill", n.isObj ? "#4f46e5" : "#0f172a");
        rect.setAttribute("stroke", n.isObj ? "#6366f1" : "#475569");
        svg.append(rect);

        const text = document.createElementNS(svgNS, "text");
        text.setAttribute("x", String(x + 8));
        text.setAttribute("y", String(y + 18));
        text.setAttribute("fill", "#f8fafc");
        text.textContent = n.label;
        svg.append(text);
      }
      container.append(svg);
    },

    getInput() {
      return inputView ? inputView.state.doc.toString() : "";
    },

    setInput(text) {
      if (!inputView) return;
      inputView.dispatch({
        changes: { from: 0, to: inputView.state.doc.length, insert: text },
      });
    },

    setOutput(text) {
      if (!outputView) return;
      outputView.dispatch({
        changes: { from: 0, to: outputView.state.doc.length, insert: text },
      });
      this.outputSize = new TextEncoder().encode(text).length;
      if (this.outputViewMode === "tree") this.renderTree();
      if (this.outputViewMode === "graph") this.renderGraph();
      if (this.outputViewMode === "print") this.renderPrint();
    },

    applyResult(data) {
      this.status = {
        valid: !!data.valid,
        message: data.message || "",
        hint: data.hint || "",
        line: data.line || 0,
        column: data.column || 0,
        fixes: data.fixes || [],
      };
      if (typeof data.output === "string" && (data.valid || data.output.length > 0)) {
        this.setOutput(data.output);
      }
      if (!data.valid && data.line) {
        setServerDiagnostic(inputView, data.line, data.column, data.message);
      } else if (inputView) {
        inputView.dispatch(setDiagnostics(inputView.state, []));
      }
    },

    async formatJSON() {
      try {
        const data = await apiPost("/api/toolkit/format", {
          input: this.getInput(),
          indent: this.indent,
        });
        this.applyResult(data);
      } catch (err) {
        this.applyResult({
          valid: false,
          message: "Failed to reach JSONForge server.",
          hint: "Check that the server is running and reload the page.",
        });
      }
    },

    async validateJSON() {
      try {
        const data = await apiPost("/api/toolkit/validate", {
          input: this.getInput(),
        });
        this.applyResult(data);
      } catch (err) {
        this.applyResult({
          valid: false,
          message: "Failed to reach JSONForge server.",
          hint: "Check that the server is running and reload the page.",
        });
      }
    },

    async minifyJSON() {
      try {
        const data = await apiPost("/api/toolkit/minify", {
          input: this.getInput(),
        });
        this.applyResult(data);
      } catch (err) {
        this.applyResult({
          valid: false,
          message: "Failed to reach JSONForge server.",
          hint: "Check that the server is running and reload the page.",
        });
      }
    },

    async fixJSON() {
      try {
        const data = await apiPost("/api/toolkit/fix", {
          input: this.getInput(),
          indent: this.indent,
        });
        this.applyResult(data);
      } catch (err) {
        this.applyResult({
          valid: false,
          message: "Failed to reach JSONForge server.",
          hint: "Check that the server is running and reload the page.",
        });
      }
    },

    loadSample() {
      const sample = JSON.stringify(
        {
          app: "JSONForge",
          version: 1,
          features: ["validate", "format", "minify", "auto-fix"],
          receipt: {
            merchant: "Blue Bottle Coffee",
            total: 9.75,
            tax: null,
          },
        },
        null,
        2
      );
      this.setInput(sample);
      this.formatJSON();
    },

    handleFileUpload(event) {
      const file = event.target.files && event.target.files[0];
      if (!file) return;
      this.readFile(file);
      event.target.value = "";
    },

    handleDrop(event) {
      this.dragging = false;
      const file = event.dataTransfer && event.dataTransfer.files && event.dataTransfer.files[0];
      if (file) {
        this.readFile(file);
      }
    },

    readFile(file) {
      const reader = new FileReader();
      reader.onload = () => {
        this.setInput(String(reader.result || ""));
        this.validateJSON();
      };
      reader.readAsText(file);
    },

    async copyOutput() {
      const text = outputView ? outputView.state.doc.toString() : "";
      if (!text) return;
      try {
        await navigator.clipboard.writeText(text);
        this.copied = true;
        setTimeout(() => (this.copied = false), 1500);
      } catch (_) {
        this.status = {
          valid: false,
          message: "Clipboard write was blocked by the browser.",
          hint: "Select the output text and press Ctrl+C / Cmd+C manually.",
          line: 0,
          column: 0,
          fixes: [],
        };
      }
    },

    downloadOutput() {
      const text = outputView ? outputView.state.doc.toString() : "";
      if (!text) return;
      const blob = new Blob([text], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = "jsonforge-output.json";
      a.click();
      URL.revokeObjectURL(url);
    },

    useOutputAsInput() {
      const text = outputView ? outputView.state.doc.toString() : "";
      if (text) {
        this.setInput(text);
      }
    },

    clearEditors() {
      this.setInput("");
      this.setOutput("");
      this.status = { valid: true, message: "", hint: "", line: 0, column: 0, fixes: [] };
      localStorage.removeItem(STORAGE_INPUT_KEY);
    },

    async saveAndShare() {
      this.shareError = "";
      this.shareURL = "";
      const content = this.getActiveJSONText();
      if (!content) {
        this.shareError = "Enter JSON in the editor before saving.";
        return;
      }
      const tags = (this.shareTags || "")
        .split(",")
        .map((t) => t.trim())
        .filter(Boolean);
      try {
        const data = await apiPost("/api/share", {
          title: this.shareTitle,
          tags,
          description: this.shareDescription,
          expiry: this.shareExpiry,
          content,
        });
        if (!data.valid) {
          this.shareError = data.message || "Failed to save snippet.";
          return;
        }
        this.shareURL = window.location.origin + data.url;
      } catch (_) {
        this.shareError = "Failed to reach JSONForge server.";
      }
    },

    async copyShareURL() {
      if (!this.shareURL) return;
      try {
        await navigator.clipboard.writeText(this.shareURL);
        this.shareCopied = true;
        setTimeout(() => (this.shareCopied = false), 1500);
      } catch (_) {}
    },
  };
};

// Load Alpine.js only after window.jsonforgeShell and window.toolkitApp are registered
// so there is never an ES-module vs defer race condition.
window.convertersApp = function () {
  const reverseMap = {
    "json-to-yaml": "yaml-to-json",
    "yaml-to-json": "json-to-yaml",
    "json-to-xml": "xml-to-json",
    "xml-to-json": "json-to-xml",
    "json-to-csv": "csv-to-json",
    "csv-to-json": "json-to-csv",
    "json-to-tsv": "tsv-to-json",
    "tsv-to-json": "json-to-tsv",
    "json-to-base64": "base64-to-json",
    "base64-to-json": "json-to-base64",
    "json-to-url": "url-to-json",
    "url-to-json": "json-to-url",
  };

  return {
    mode: "json-to-yaml",
    input: "",
    output: "",
    indent: "2",
    rootName: "",
    flattenSep: ".",
    arrayMode: "index",
    arrayJoinSep: "; ",
    unflatten: false,
    dragging: false,
    copied: false,
    status: { valid: true, message: "", hint: "" },

    sourceFormat() {
      return this.mode.split("-to-")[0].toUpperCase();
    },

    targetFormat() {
      return this.mode.split("-to-")[1].toUpperCase();
    },

    async runConvert() {
      try {
        const data = await apiPost("/api/convert", {
          input: this.input,
          mode: this.mode,
          indent: this.indent,
          root_name: this.rootName,
          flatten_sep: this.flattenSep,
          array_mode: this.arrayMode,
          array_join_sep: this.arrayJoinSep,
          unflatten: this.unflatten,
        });
        this.status = {
          valid: !!data.valid,
          message: data.message || "",
          hint: data.hint || "",
        };
        if (data.valid) {
          this.output = data.output || "";
        }
      } catch (_) {
        this.status = {
          valid: false,
          message: "Failed to reach JSONForge server.",
          hint: "Verify the server is running and reload the page.",
        };
      }
    },

    swapDirection() {
      if (this.output) {
        this.input = this.output;
        this.output = "";
      }
      if (reverseMap[this.mode]) {
        this.mode = reverseMap[this.mode];
      }
    },

    loadSample() {
      if (this.mode.startsWith("json-to-")) {
        this.input = JSON.stringify(
          [
            { id: 1, customer: { name: "Alice", city: "NYC" }, tags: ["vip", "beta"], total: 42.5 },
            { id: 2, customer: { name: "Bob", city: "SF" }, tags: ["new"], total: 19.0 },
          ],
          null,
          2
        );
      } else if (this.mode === "yaml-to-json") {
        this.input = "merchant: Blue Bottle\ntotal: 9.75\nitems:\n  - name: Latte\n    qty: 1\n";
      } else if (this.mode === "xml-to-json") {
        this.input = "<receipt currency=\"USD\">\n  <merchant>Blue Bottle</merchant>\n  <total>9.75</total>\n</receipt>";
      } else if (this.mode === "csv-to-json") {
        this.input = "id,customer.name,total\n1,Alice,42.5\n2,Bob,19";
      } else if (this.mode === "tsv-to-json") {
        this.input = "id\tname\ttotal\n1\tAlice\t42.5\n2\tBob\t19";
      } else if (this.mode === "base64-to-json") {
        this.input = btoa(JSON.stringify({ app: "JSONForge", ok: true }));
      } else if (this.mode === "url-to-json") {
        this.input = encodeURIComponent(JSON.stringify({ app: "JSONForge", ok: true }));
      }
      this.runConvert();
    },

    handleFileUpload(event) {
      const file = event.target.files && event.target.files[0];
      if (!file) return;
      this.readFile(file);
      event.target.value = "";
    },

    handleDrop(event) {
      this.dragging = false;
      const file = event.dataTransfer && event.dataTransfer.files && event.dataTransfer.files[0];
      if (file) this.readFile(file);
    },

    readFile(file) {
      const reader = new FileReader();
      reader.onload = () => {
        this.input = String(reader.result || "");
      };
      reader.readAsText(file);
    },

    async copyOutput() {
      if (!this.output) return;
      try {
        await navigator.clipboard.writeText(this.output);
        this.copied = true;
        setTimeout(() => (this.copied = false), 1500);
      } catch (_) {}
    },

    downloadOutput() {
      if (!this.output) return;
      const extMap = {
        yaml: "yaml",
        xml: "xml",
        csv: "csv",
        tsv: "tsv",
        json: "json",
        base64: "txt",
        url: "txt",
      };
      const target = this.mode.split("-to-")[1] || "txt";
      const ext = extMap[target] || "txt";
      const blob = new Blob([this.output], { type: "text/plain;charset=utf-8" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `jsonforge-converted.${ext}`;
      a.click();
      URL.revokeObjectURL(url);
    },

    clearAll() {
      this.input = "";
      this.output = "";
      this.status = { valid: true, message: "", hint: "" };
    },
  };
};

window.aiExtractApp = function () {
  const sampleTexts = {
    receipt: `BLUE B0TTLE COFFEE - FERRY BLDG
1 Ferry Building, San Francisco, CA 94111
Date: 12/18/2026   08:42
---------------------------------
2x  Oat Milk Latte   @ 5.75   11.50
1x  Almond Croissant @ 4.50    4.50
---------------------------------
SUBTOTAL                      16.00
TIP                            2.00
TOTAL USD                     18.00
PAID: Apple Pay **** 4242`,
    resume: `PRIYA NAIR
priya.nair@example.com | (415) 555-0199 | Seattle, WA
github.com/priyanair

SUMMARY
Backend engineer specializing in distributed Go services.

EXPERIENCE
Senior Software Engineer — Northwind Cloud
- Built event ingestion pipeline handling 40k msg/s in Go.

Software Engineer — Acme Labs (2020-06 - 2022-08)
- Maintained REST APIs and PostgreSQL migrations.

SKILLS
Go, PostgreSQL, Docker, Kubernetes`,
    review: `yo just got the AeroPods Pro 2 🔥 ngl the ANC is straight up insane, blocks out the subway completely!! battery lasts like 2 days easy.
only L is the charging case scratches super fast 😭 and ear tips feel slippery when working out.
solid 4/5 tho. — @marcus_k (Dec 10, 2026)`,
  };

  return {
    providers: [],
    presets: [],
    provider: "gemini",
    model: "",
    schemaID: "receipt",
    schemaJSON: "",
    text: "",
    strict: true,
    includeConfidence: true,
    loading: false,
    dragging: false,
    copied: false,
    activeTab: "json",
    errorMsg: "",
    errorHint: "",
    result: null,

    async init() {
      try {
        const [pRes, sRes] = await Promise.all([
          fetch("/api/extract/providers").then((r) => r.json()),
          fetch("/api/schemas").then((r) => r.json()),
        ]);
        this.providers = pRes.providers || [];
        this.provider = pRes.default_provider || "gemini";
        this.onProviderChange();

        this.presets = sRes.presets || [];
        // Allow JSON -> Schema tool (Phase 5) to pre-populate a custom schema via localStorage
        const pendingSchema = localStorage.getItem("jsonforge_pending_schema");
        if (pendingSchema) {
          localStorage.removeItem("jsonforge_pending_schema");
          this.schemaID = "custom";
          this.schemaJSON = pendingSchema;
        } else if (this.presets.length > 0) {
          this.schemaID = this.presets[0].id;
          this.applyPreset();
        }
      } catch (_) {
        this.errorMsg = "Failed to load providers and schema presets.";
      }
    },

    onProviderChange() {
      const p = this.providers.find((x) => x.id === this.provider);
      if (p) this.model = p.default_model || "";
    },

    applyPreset() {
      const p = this.presets.find((x) => x.id === this.schemaID);
      if (p) this.schemaJSON = p.schema_json;
    },

    loadSample(kind) {
      this.text = sampleTexts[kind] || "";
      this.schemaID = kind;
      this.applyPreset();
    },

    async handleFileUpload(event) {
      const file = event.target.files && event.target.files[0];
      if (!file) return;
      await this.uploadAndIngest(file);
      event.target.value = "";
    },

    async handleDrop(event) {
      this.dragging = false;
      const file = event.dataTransfer && event.dataTransfer.files && event.dataTransfer.files[0];
      if (file) await this.uploadAndIngest(file);
    },

    async uploadAndIngest(file) {
      const fd = new FormData();
      fd.append("file", file);
      try {
        const res = await fetch("/api/extract/ingest", {
          method: "POST",
          headers: { "X-CSRF-Token": getCookie("jf_csrf") },
          body: fd,
        });
        const data = await res.json();
        if (!data.valid) {
          this.errorMsg = data.message || "File ingest failed.";
          this.errorHint = data.hint || "";
          return;
        }
        this.errorMsg = "";
        this.text = data.text || "";
      } catch (_) {
        this.errorMsg = "Failed to upload file.";
      }
    },

    async runExtract() {
      this.errorMsg = "";
      this.errorHint = "";
      this.loading = true;
      try {
        const res = await fetch("/api/extract", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-CSRF-Token": getCookie("jf_csrf"),
          },
          body: JSON.stringify({
            text: this.text,
            schema_id: this.schemaID === "custom" ? "" : this.schemaID,
            schema_json: this.schemaJSON,
            provider: this.provider,
            model: this.model,
            strict: this.strict,
            include_confidence: this.includeConfidence,
          }),
        });
        const data = await res.json();
        if (!res.ok) {
          this.errorMsg = data.error || data.message || "Extraction failed.";
          this.errorHint = data.hint || "";
          return;
        }
        this.result = data;
        this.activeTab = data.status === "valid" ? "json" : "report";
      } catch (_) {
        this.errorMsg = "Failed to reach JSONForge server.";
        this.errorHint = "Check that the server is running and reload the page.";
      } finally {
        this.loading = false;
      }
    },

    async copyResult() {
      if (!this.result || !this.result.formatted_json) return;
      try {
        await navigator.clipboard.writeText(this.result.formatted_json);
        this.copied = true;
        setTimeout(() => (this.copied = false), 1500);
      } catch (_) {}
    },

    downloadResult() {
      if (!this.result || !this.result.formatted_json) return;
      const blob = new Blob([this.result.formatted_json], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `jsonforge-${this.schemaID || "extracted"}.json`;
      a.click();
      URL.revokeObjectURL(url);
    },

    openInToolkit() {
      if (!this.result || !this.result.formatted_json) return;
      localStorage.setItem(STORAGE_INPUT_KEY, this.result.formatted_json);
      window.location.href = "/";
    },
  };
};

window.batchExtractApp = function () {
  return {
    providers: [],
    presets: [],
    provider: "gemini",
    schemaID: "receipt",
    concurrency: 4,
    strict: true,
    inputMode: "delimiter",
    delimiter: "---",
    rawText: "",
    files: [],
    running: false,
    total: 0,
    completed: 0,
    items: [],
    errorMsg: "",

    async init() {
      try {
        const [pRes, sRes] = await Promise.all([
          fetch("/api/extract/providers").then((r) => r.json()),
          fetch("/api/schemas").then((r) => r.json()),
        ]);
        this.providers = pRes.providers || [];
        this.provider = pRes.default_provider || "gemini";
        this.presets = sRes.presets || [];
        if (this.presets.length > 0) this.schemaID = this.presets[0].id;
      } catch (_) {}
    },

    loadSample() {
      this.inputMode = "delimiter";
      this.delimiter = "---";
      this.schemaID = "receipt";
      this.rawText = [
        "Blue Bottle Coffee\n1x Latte 5.50\nTOTAL USD 5.50",
        "Corner Bakery\n2x Bagel @ 3.00 = 6.00\nTax 0.48\nTotal 6.48 USD",
        "Metro Books\n1x Go Programming 39.99\nTOTAL 39.99 USD",
      ].join("\n---\n");
    },

    async runBatch() {
      this.errorMsg = "";
      this.items = [];
      this.total = 0;
      this.completed = 0;
      this.running = true;

      try {
        let fetchOpts;
        if (this.inputMode === "files") {
          const fd = new FormData();
          fd.append("schema_id", this.schemaID);
          fd.append("provider", this.provider);
          fd.append("strict", String(this.strict));
          fd.append("concurrency", String(this.concurrency));
          for (const f of this.files) fd.append("files", f);
          fetchOpts = {
            method: "POST",
            headers: { "X-CSRF-Token": getCookie("jf_csrf") },
            body: fd,
          };
        } else {
          fetchOpts = {
            method: "POST",
            headers: {
              "Content-Type": "application/json",
              "X-CSRF-Token": getCookie("jf_csrf"),
            },
            body: JSON.stringify({
              raw_text: this.rawText,
              delimiter: this.delimiter,
              schema_id: this.schemaID,
              provider: this.provider,
              strict: this.strict,
              concurrency: this.concurrency,
            }),
          };
        }

        const res = await fetch("/api/extract/batch", fetchOpts);
        if (!res.ok) {
          const errData = await res.json().catch(() => ({}));
          this.errorMsg = (errData.error || "Batch request failed.") + (errData.hint ? " " + errData.hint : "");
          return;
        }

        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const frames = buffer.split("\n\n");
          buffer = frames.pop() || "";

          for (const frame of frames) {
            let eventName = "message";
            let dataLine = "";
            for (const line of frame.split("\n")) {
              if (line.startsWith("event:")) eventName = line.slice(6).trim();
              if (line.startsWith("data:")) dataLine += line.slice(5).trim();
            }
            if (!dataLine) continue;
            const payload = JSON.parse(dataLine);
            if (eventName === "start") {
              this.total = payload.total || 0;
            } else if (eventName === "item") {
              this.completed = payload.completed || this.completed + 1;
              this.items.push(payload.item);
              this.items.sort((a, b) => a.index - b.index);
            } else if (eventName === "done") {
              this.items = payload.results || this.items;
              this.completed = payload.total || this.completed;
            }
          }
        }
      } catch (_) {
        this.errorMsg = "Batch stream interrupted. Check server status and retry.";
      } finally {
        this.running = false;
      }
    },

    downloadJSONArray() {
      const arr = this.items.map((it) => ({
        index: it.index,
        name: it.name,
        status: it.status,
        data: it.response ? it.response.data : null,
        error: it.error || undefined,
      }));
      this.triggerDownload(JSON.stringify(arr, null, 2), "jsonforge-batch.json", "application/json");
    },

    downloadNDJSON() {
      const lines = this.items.map((it) =>
        JSON.stringify({
          index: it.index,
          name: it.name,
          status: it.status,
          data: it.response ? it.response.data : null,
          error: it.error || undefined,
        })
      );
      this.triggerDownload(lines.join("\n"), "jsonforge-batch.ndjson", "application/x-ndjson");
    },

    triggerDownload(text, filename, mime) {
      const blob = new Blob([text], { type: mime });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = filename;
      a.click();
      URL.revokeObjectURL(url);
    },
  };
};

window.toolsApp = function () {
  return {
    toolTabs: [
      { id: "compare", label: "Compare" },
      { id: "sort", label: "Sorter" },
      { id: "query", label: "JSONPath" },
      { id: "stats", label: "Counter" },
      { id: "stringify", label: "Stringify / Unescape" },
      { id: "json5", label: "JSON5 / JSONC" },
      { id: "curl", label: "cURL Formatter" },
      { id: "schema", label: "JSON → Schema" },
      { id: "togo", label: "JSON → Go Structs" },
    ],
    activeTool: "compare",
    input: "",
    rightInput: "",
    output: "",
    semantic: true,
    sortDesc: "false",
    jsonpathExpr: "$.items[*].name",
    stringifyMode: "stringify",
    json5Output: "json",
    schemaTitle: "GeneratedSchema",
    goRootName: "AutoGenerated",
    goOmitEmpty: true,
    copied: false,
    compareResult: null,
    statsResult: null,
    curlMeta: null,
    status: { valid: true, message: "", hint: "" },

    selectTool(id) {
      this.activeTool = id;
      this.status = { valid: true, message: "", hint: "" };
      this.output = "";
      this.compareResult = null;
      this.statsResult = null;
      this.curlMeta = null;
    },

    loadToolSample() {
      switch (this.activeTool) {
        case "compare":
          this.input = JSON.stringify({ b: 2, a: 1, user: { name: "Ada", role: "eng" } }, null, 2);
          this.rightInput = JSON.stringify({ a: 1, b: 3, user: { role: "eng", name: "Ada" }, active: true }, null, 2);
          break;
        case "sort":
          this.input = JSON.stringify({ zebra: 1, alpha: { d: 4, b: 2 }, middle: true }, null, 2);
          break;
        case "query":
          this.input = JSON.stringify({ items: [{ name: "Latte", price: 5.5 }, { name: "Croissant", price: 4.5 }] }, null, 2);
          this.jsonpathExpr = "$.items[*].name";
          break;
        case "stats":
        case "schema":
        case "togo":
          this.input = JSON.stringify({ order_id: 42, email: "ada@example.com", date: "2026-12-18", items: [{ name: "Book", price: 19.99 }] }, null, 2);
          break;
        case "stringify":
          this.input = this.stringifyMode === "stringify" ? '{"hello": "world", "ok": true}' : '"{\\"hello\\":\\"world\\",\\"ok\\":true}"';
          break;
        case "json5":
          this.input = "{\n  // JSON5 sample\n  merchant: 'Blue Bottle',\n  hex: 0x10,\n  ratio: .5,\n  tags: ['coffee', 'sf',],\n}";
          break;
        case "curl":
          this.input = `curl -X POST https://api.example.com/v1/orders -H 'Content-Type: application/json' -d '{"merchant":"Cafe","total":12.5,"items":["Latte"]}'`;
          break;
      }
      this.runActiveTool();
    },

    async runActiveTool() {
      this.status = { valid: true, message: "", hint: "" };
      try {
        let data;
        switch (this.activeTool) {
          case "compare":
            data = await apiPost("/api/tools/compare", { left: this.input, right: this.rightInput, semantic: this.semantic });
            this.compareResult = data.valid ? data.result : null;
            this.status = { valid: !!data.valid, message: data.valid ? (data.result.equal ? "Documents are equal" : `Found ${data.result.differences.length} difference(s)`) : data.message, hint: data.hint || "" };
            return;
          case "sort":
            data = await apiPost("/api/tools/sort", { input: this.input, descending: this.sortDesc === "true", indent: "2" });
            break;
          case "query":
            data = await apiPost("/api/tools/query", { input: this.input, expr: this.jsonpathExpr, indent: "2" });
            break;
          case "stats":
            data = await apiPost("/api/tools/stats", { input: this.input });
            this.statsResult = data.valid ? data.stats : null;
            this.status = { valid: !!data.valid, message: data.message || "", hint: data.hint || "" };
            return;
          case "stringify":
            data = await apiPost(this.stringifyMode === "stringify" ? "/api/tools/stringify" : "/api/tools/unescape", { input: this.input, indent: "2" });
            break;
          case "json5":
            data = await apiPost("/api/tools/json5", { input: this.input, output_mode: this.json5Output, indent: "2" });
            break;
          case "curl":
            data = await apiPost("/api/tools/curl", { command: this.input, indent: "2" });
            this.curlMeta = data.valid ? data.result : null;
            break;
          case "schema":
            data = await apiPost("/api/tools/infer-schema", { input: this.input, title: this.schemaTitle, indent: "2" });
            break;
          case "togo":
            data = await apiPost("/api/tools/to-go", { input: this.input, root_name: this.goRootName, omitempty: this.goOmitEmpty });
            break;
        }
        this.status = { valid: !!data.valid, message: data.message || "", hint: data.hint || "" };
        if (data.valid) this.output = data.output || "";
      } catch (_) {
        this.status = { valid: false, message: "Failed to reach JSONForge server.", hint: "Check that the server is running." };
      }
    },

    sendSchemaToAI() {
      if (!this.output) return;
      localStorage.setItem("jsonforge_pending_schema", this.output);
      window.location.href = "/ai";
    },

    async copyOutput() {
      if (!this.output) return;
      try {
        await navigator.clipboard.writeText(this.output);
        this.copied = true;
        setTimeout(() => (this.copied = false), 1500);
      } catch (_) {}
    },
  };
};

if (!window.Alpine) {
  const alpineScript = document.createElement("script");
  alpineScript.src = "/static/js/vendor/alpine.min.js";
  document.head.appendChild(alpineScript);
}
