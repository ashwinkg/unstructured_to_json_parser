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

if (!window.Alpine) {
  const alpineScript = document.createElement("script");
  alpineScript.src = "/static/js/vendor/alpine.min.js";
  document.head.appendChild(alpineScript);
}
