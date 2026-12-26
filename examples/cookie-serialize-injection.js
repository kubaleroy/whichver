// cookie.serialize puts a name, path or domain with a semicolon into the header
// as it is, which adds attributes (CVE-2024-47764).
// whichver: package = npm:cookie
// whichver: advisory = GHSA-pxg6-pf52-xh8x

var cookie = require('cookie');
var serialize = cookie.serialize || cookie.stringifySetCookie;

var cases = {
  name: function () { return serialize('a=1; Max-Age=99; b', 'v'); },
  path: function () { return serialize('a', 'v', { path: '/; Max-Age=99' }); },
  domain: function () { return serialize('a', 'v', { domain: 'example.com; Max-Age=99' }); }
};

var bad = Object.keys(cases).filter(function (field) {
  try { return /; Max-Age=99/.test(cases[field]()); } catch (e) { return false; }
});
console.log(bad.length ? 'whichver: affected through ' + bad.join(', ') : 'whichver: unaffected');
