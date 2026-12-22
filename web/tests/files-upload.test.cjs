const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../static/pages.js"), "utf8");
const ctx = vm.createContext({});
vm.runInContext(source.slice(source.indexOf("function fmUploadItem("), source.indexOf("function fmIcon(")), ctx);

function directory(name, ...batches) {
  return {
    name, isDirectory: true,
    createReader() {
      let index = 0;
      return { readEntries(resolve) { resolve(batches[index++] || []); } };
    },
  };
}

function file(name) {
  return { name, isFile: true, file(resolve) { resolve({ name, size: 42 }); } };
}

test("mixed drop captures handles immediately and reads every directory batch", async () => {
  const folder = directory("project",
    Array.from({ length: 100 }, (_, i) => file(i + ".txt")),
    [directory("子目录", [file("0.txt")]), directory("empty")]);
  let inDrop = true;
  const items = [folder, file("0.txt")].map(entry => ({
    kind: "file", webkitGetAsEntry() { assert.ok(inDrop); return entry; },
  }));
  const pending = ctx.fmReadDrop({ items });
  inDrop = false;
  const entries = await pending;
  assert.equal(entries.length, 103);
  assert.equal(entries[0].path, "project/0.txt");
  assert.equal(entries[100].parent, "project/子目录");
  assert.equal(entries[101].parent, "project/empty");
  assert.equal(entries[101].file, null);
  assert.equal(entries[102].parent, "");
  assert.equal(entries[102].size, 42);
});

test("plain file drops and relative paths keep their original destinations", async () => {
  const files = [{ name: "a", size: 0 }, { name: "a", webkitRelativePath: "dir/a", size: 1 }];
  const entries = await ctx.fmReadDrop({ files });
  assert.deepEqual(Array.from(entries, entry => entry.path), ["a", "dir/a"]);
  assert.equal(entries[0].file, files[0]);
  const fallback = await ctx.fmReadDrop({ items: [{ kind: "file", getAsFile: () => files[0] }] });
  assert.equal(fallback[0].file, files[0]);
});

test("unsafe relative paths and mismatched filenames are rejected", () => {
  for (const path of ["/a", "../a", "x/../a", "x/./a", "x//a", "x\\y/a", "x\0/a", "x/b"]) {
    assert.throws(() => ctx.fmUploadItem(path, { name: "a" }), /上传路径无效/);
  }
});
