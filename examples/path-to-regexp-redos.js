// Two parameters in one path segment give an expression that backtracks in
// quadratic time (CVE-2024-45296).
// whichver: package = npm:path-to-regexp
// whichver: advisory = GHSA-9wv6-86v2-598j
// whichver: timeout = 60s

var lib = require('path-to-regexp');
var make = typeof lib === 'function' ? lib : lib.pathToRegexp;

// 3.x to 5.x cope with the plain form, but not when the separator is escaped.
var refused = 0;
['/:a-:b', '/:a\\-:b'].forEach(function (route) {
  var re;
  try {
    re = make(route);
    re = re.regexp || re; // since 8.0
  } catch (e) {
    refused++;
    return;
  }
  if (!re.test('/x-y')) return;
  for (var n = 5000; n <= 80000; n *= 2) {
    var path = '/a' + Array(n).join('-a') + '/a';
    var t = Date.now();
    re.test(path);
    t = Date.now() - t;
    if (t > 1000) {
      console.log('whichver: affected ' + route + ': ' + path.length + ' characters take ' + t + ' ms');
      process.exit();
    }
  }
});
console.log('whichver: unaffected' + (refused === 2 ? ' both routes refused' : ''));
