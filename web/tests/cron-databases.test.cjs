const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../static/pages.js"), "utf8");
const picker = source.slice(source.indexOf("function bindCronDatabases("), source.indexOf("PAGES.cron = {"));

function setup(job, api) {
  function select() {
    return {
      isConnected: true, options: [], value: "",
      replaceChildren(...options) { this.options = options; this.value = options[0]?.value || ""; },
      add(option) { this.options.push(option); },
    };
  }
  const instance = select(), database = select(), refresh = {}, help = {};
  const root = { "#cr-dbkey": instance, "#cr-dbname": database, "#cr-db-refresh": refresh, "#cr-db-help": help };
  const bind = vm.runInNewContext(picker + "\nbindCronDatabases", {
    api, qs: (id, el) => el[id], PAGES: { databases: { SYSTEM_DBS: ["mysql", "postgres"] } },
    Option: function(text, value) { this.text = text; this.value = value; },
  });
  return { instance, database, refresh, help, ready: bind(root, job) };
}

const instances = [
  { key: "mysql", name: "MySQL", running: false },
  { key: "mysql-native", type: "mysql", native: true, running: true },
  { key: "postgresql", name: "PostgreSQL", running: true },
];

test("late results cannot replace the selected instance's databases", async () => {
  let resolveMySQL;
  const mysql = new Promise(resolve => { resolveMySQL = resolve; });
  const { instance, database, ready } = setup({}, async url => {
    if (url === "/db/instances") return instances;
    if (url === "/db/mysql-native/databases") return mysql;
    if (url === "/db/postgresql/databases") return ["postgres", "sales"];
    throw new Error(url);
  });
  await new Promise(setImmediate);
  assert.deepEqual(instance.options.map(o => o.value), ["mysql-native", "postgresql"]);
  assert.ok(database.disabled);
  instance.value = "postgresql";
  await instance.onchange();
  database.value = "sales";
  resolveMySQL(["mysql", "blog"]);
  await ready;
  assert.deepEqual(database.options.map(o => o.value), ["", "sales"]);
  assert.equal(database.value, "sales");
});

test("editing restores the original database and never substitutes a missing target", async () => {
  const job = { db_key: "postgresql", db_name: "sales" };
  let names = ["postgres", "app", "sales"], list = instances;
  const { instance, database, refresh, help, ready } = setup(job, async url => {
    if (url === "/db/instances") return list;
    if (!names) throw new Error("连接失败");
    return names;
  });
  await ready;
  assert.equal(instance.value, job.db_key);
  assert.equal(database.value, job.db_name);
  names = null;
  await refresh.onclick();
  assert.ok(database.disabled);
  assert.equal(database.value, "");
  assert.match(help.textContent, /连接失败/);
  names = ["app"];
  await refresh.onclick();
  assert.equal(database.value, "");
  assert.match(help.textContent, /sales/);
  list = instances.slice(0, 2);
  await refresh.onclick();
  assert.equal(instance.value, "");
  assert.ok(database.disabled);
  assert.match(help.textContent, /postgresql/);
});
