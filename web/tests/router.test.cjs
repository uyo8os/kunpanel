const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../static/app.js"), "utf8");

function route(hash) {
  const location = {hash};
  const content = {dataset: {}, style: {}, classList: {toggle() {}, add() {}, remove() {}}};
  const title = {};
  const renders = [];
  let active;
  const pages = {};
  const menu = ["dashboard", "websites", "securityhub", "terminal"].map(key => {
    pages[key] = {title: key, render(el) { renders.push([key, el.dataset.route]); }};
    return {dataset: {key}, classList: {toggle(_, on) { if (on) active = key; }}};
  });
  const app = vm.runInNewContext(source + "\nApp", {
    PAGES: pages, location,
    history: {replaceState(_, title, url) { location.hash = url; }},
    document: {addEventListener() {}},
    TOKEN_KEY: "kp_token", localStorage: {getItem: () => "logged-in"},
    clearPageTimers() {},
    qs: selector => selector === "#content" ? content : title,
    qsa: () => menu,
  });
  app.route();
  return {hash: location.hash, title: title.textContent, active, renders};
}

test("authenticated login and unknown routes render a single, active dashboard", () => {
  for (const hash of ["#/login", "#/missing", "#/constructor", "#/dashboard"]) {
    assert.deepEqual(route(hash), {
      hash: "#/dashboard", title: "dashboard", active: "dashboard", renders: [["dashboard", "dashboard"]],
    });
  }
});

test("valid deep links and legacy tab aliases keep their original hash", () => {
  for (const [hash, key] of [["#/websites?site=42", "websites"], ["#/logs", "securityhub"]]) {
    assert.deepEqual(route(hash), {hash, title: key, active: key, renders: [[key, key]]});
  }
});
