// A __proto__ key in a property list replaces the prototype of the object that
// parse returns (CVE-2022-22912).
// whichver: package = npm:plist
// whichver: advisory = GHSA-4cpg-3vgw-4877

var plist = require('plist');
var parse = plist.parse || plist.parseStringSync; // the older name

if (!parse) {
  console.log('whichver: absent it cannot parse a string');
  process.exit();
}
function dict(inner) {
  return '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>' + inner + '</dict></plist>';
}
function first(x) { return Array.isArray(x) ? x[0] : x; } // before 1.0

if (first(parse(dict('<key>a</key><string>b</string>'))).a !== 'b') throw new Error('it does not parse');
var o;
try {
  o = first(parse(dict('<key>__proto__</key><dict><key>polluted</key><string>yes</string></dict>')));
} catch (e) {}
console.log(o && o.polluted ? 'whichver: affected the prototype comes from the file' : 'whichver: unaffected');
