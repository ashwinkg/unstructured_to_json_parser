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
