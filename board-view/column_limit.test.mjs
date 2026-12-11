// A column's wip_limit (CHANGE-112) is drawn as "count/limit" and is optional in the board JSON.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { renderHtml } = require("./render.js");

const NONCE = "abc123NONCE";
const card = (id) => ({ id, title: `t ${id}`, path: `w/${id}.md`, owner: null, held: null, mark: "" });
const boardWith = (limit) => ({
  columns: [
    { key: "built", name: "Built", lane: "", doing: "", wip_limit: null, cards: [card("W-1")] },
    { key: "building", name: "Building", lane: "", doing: "build", ...(limit === undefined ? {} : { wip_limit: limit }), cards: [card("W-2"), card("W-3")] },
    { key: "in-qa", name: "In QA", lane: "", doing: "deploy-qa", ...(limit === undefined ? {} : { wip_limit: limit }), cards: [] },
  ],
  problems: [],
});
const column = (out, key) => out.match(new RegExp(`<section class="col col-${key}[^"]*"[\\s\\S]*?</section>`))[0];

test("a limited column shows its count against the limit, an empty one too", () => {
  const out = renderHtml(boardWith(2), { nonce: NONCE });
  assert.match(column(out, "building"), /<header>.*?<span class="count">2\/2<\/span>/s);
  assert.match(column(out, "building"), /<span class="name">Building<\/span><span class="count">2\/2<\/span>/);
  assert.match(column(out, "in-qa"), /<span class="count">0\/2<\/span>/);
});

test("a column with no limit shows its count as before", () => {
  const out = renderHtml(boardWith(2), { nonce: NONCE });
  assert.match(column(out, "built"), /<span class="count">1<\/span>/);
  assert.doesNotMatch(column(out, "built"), /count">1\//);
});

test("an absent, null or malformed limit is ignored and never throws", () => {
  for (const limit of [undefined, null, 0, -1, 1.5, "2", {}, [], NaN]) {
    const out = renderHtml(boardWith(limit), { nonce: NONCE });
    assert.match(column(out, "building"), /<span class="count">2<\/span>/, String(limit));
    assert.doesNotMatch(out, /count">\d+\/\d+</, String(limit));
  }
});
