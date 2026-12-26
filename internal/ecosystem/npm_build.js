// Runs the install scripts that the install step left out. This is package code,
// so it runs without network. A script that fails is reported but does not stop
// the run: many packages work without their compiled part. Must run on any Node.js.
var fs = require("fs");
var spawn = require("child_process").spawn;

var lock = {};
try {
  lock = JSON.parse(fs.readFileSync("/work/package-lock.json", "utf8")).packages || {};
} catch (e) {}

var todo = Object.keys(lock).filter(function (p) {
  return lock[p].hasInstallScript && fs.existsSync("/work/" + p + "/package.json");
});

function rebuild(args, done) {
  spawn("npm", ["rebuild"].concat(args), { cwd: "/work", stdio: "inherit" }).on("close", done).on("error", function () { done(1); });
}

function eachOne() {
  var p = todo.shift();
  if (!p) return;
  var name = p.slice(p.lastIndexOf("node_modules/") + 13);
  rebuild(["--", name], function (code) {
    if (code) console.error("the install script of " + name + " failed; going on without it");
    eachOne();
  });
}

if (todo.length) {
  rebuild([], function (code) {
    if (code && todo.length > 1) eachOne();
    else if (code) console.error("the install script failed; going on without it");
  });
}
