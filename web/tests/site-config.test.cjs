const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

test("site editor rejects late loads and uses the last saved revision", async () => {
  const source = fs.readFileSync(path.join(__dirname, "../static/pages.js"), "utf8");
  const start = source.indexOf("function renderConf()");
  const end = source.indexOf("function renderAuth()", start);
  assert.ok(start >= 0 && end > start);
  const requests = [];
  let editor, save, clean = 0;
  const body = {
    set innerHTML(html) {
      editor = { value: "" };
      save = { disabled: html.includes('id="ws-conf-save" disabled') };
    },
    contains(node) { return node === editor; },
  };
  const ctx = vm.createContext({
    body, s: { id: "site_a" }, I: () => "", toast() {}, m: { setVeto() {} },
    qs: selector => selector === "#ws-conf" ? editor : save,
    cmUpgrade(ta) { return ta._cm = { markClean() { clean++; } }; },
    api: (url, options) => new Promise((resolve, reject) => requests.push({ options, resolve, reject })),
  });
  vm.runInContext(source.slice(start, end), ctx);
  ctx.renderConf();
  ctx.renderConf();
  assert.ok(save.disabled);
  requests[1].resolve({ content: "latest", revision: "v2" });
  await new Promise(setImmediate);
  requests[0].resolve({ content: "old", revision: "v1" });
  await new Promise(setImmediate);
  assert.equal(editor.value, "latest");
  editor.value = "first change";
  const first = save.onclick();
  assert.equal(requests[2].options.body.revision, "v2");
  assert.ok(save.disabled);
  editor.value = "second change";
  requests[2].resolve({ revision: "v3" });
  await first;
  assert.equal(clean, 0);
  const second = save.onclick();
  assert.equal(requests[3].options.body.revision, "v3");
  requests[3].reject(new Error("conflict"));
  await second;
  assert.equal(editor.value, "second change");
  assert.equal(clean, 0);
  assert.equal(save.disabled, false);
});
