"use client";
import { useEffect, useRef } from "react";
import { autocompletion, closeBrackets } from "@codemirror/autocomplete";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { sql, SQLite } from "@codemirror/lang-sql";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { EditorState, Prec } from "@codemirror/state";
import { EditorView, keymap, placeholder } from "@codemirror/view";
import { tags } from "@lezer/highlight";

const look = EditorView.theme({
  "&": { backgroundColor: "rgb(235 245 247 / .035)", color: "#eef2f2", borderRadius: "10px", fontSize: "13px" }, "&.cm-focused": { outline: "none", boxShadow: "inset 0 0 0 1.5px #a3b0b5" }, ".cm-content": { fontFamily: "var(--mono)", padding: "14px 4px", caretColor: "#ffb224", minHeight: "76px" }, ".cm-line": { padding: "0 14px", lineHeight: "1.7" }, ".cm-cursor": { borderLeftColor: "#ffb224" },
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection": { backgroundColor: "rgb(124 207 195 / .25) !important" }, ".cm-tooltip": { backgroundColor: "#151c20", border: "0", borderRadius: "9px", boxShadow: "0 0 0 1px rgb(235 245 247 / .12), 0 18px 40px -10px #000", overflow: "hidden", color: "#eef2f2" }, ".cm-tooltip-autocomplete ul li": { fontFamily: "var(--mono)", padding: "5px 12px !important", fontSize: "12.5px" }, ".cm-tooltip-autocomplete ul li[aria-selected]": { backgroundColor: "rgb(235 245 247 / .1)", color: "#fff" }, ".cm-placeholder": { color: "#7d8a90" },
}, { dark: true });
const hue = HighlightStyle.define([{ tag: tags.keyword, color: "#8fc7e8" }, { tag: [tags.string, tags.special(tags.string)], color: "#e8c48f" }, { tag: tags.number, color: "#7ccfc3" }, { tag: tags.comment, color: "#7d8a90" }]);

export default function SqlEditor({ value, onChange, onRun, tables }: { value: string; onChange: (v: string) => void; onRun: (v: string) => void; tables: string[] }) {
  const el = useRef<HTMLDivElement>(null), view = useRef<EditorView>(undefined), cb = useRef({ onChange, onRun }); cb.current = { onChange, onRun };
  useEffect(() => {
    const schema = Object.fromEntries(tables.map((t) => { const m = t.match(/^(\w+)\((.*)\)$/); return m ? [m[1], m[2].split(", ")] : [t, []]; }));
    const v = new EditorView({ parent: el.current!, state: EditorState.create({ doc: value, extensions: [history(), closeBrackets(), autocompletion(), sql({ dialect: SQLite, schema, upperCaseKeywords: false }), look, syntaxHighlighting(hue), EditorView.lineWrapping, placeholder("select ..."), Prec.highest(keymap.of([{ key: "Mod-Enter", run: (x) => { cb.current.onRun(x.state.doc.toString()); return true; } }])), keymap.of([...defaultKeymap, ...historyKeymap]), EditorView.updateListener.of((u) => { if (u.docChanged) cb.current.onChange(u.state.doc.toString()); }), EditorView.contentAttributes.of({ "aria-label": "SQL query" })] }) });
    view.current = v; return () => v.destroy();
  }, [tables]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { const v = view.current; if (v && v.state.doc.toString() !== value) v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: value } }); }, [value]);
  return <div ref={el} />;
}
