// qs lets a[__proto__] turn a parsed object into something that inherits from
// an array, with a length of the sender's choice (CVE-2022-24999). Code that
// loops over it then hangs; this only looks at the prototype.
// whichver: package = npm:qs
// whichver: advisory = GHSA-hrpp-h998-j3pp

var qs = require('qs');

if (!qs.parse || qs.parse('a[b]=c').a.b !== 'c') {
  console.log('whichver: absent no nested objects');
  process.exit();
}
var found;
// Express used to parse with allowPrototypes on.
[undefined, { allowPrototypes: true }].forEach(function (options) {
  ['a[__proto__]=b&a[__proto__]&a[length]=100', 'a[__proto__]=b&a[__proto__]=c&a[d][e]=f'].forEach(function (query) {
    var a = qs.parse(query, options).a;
    var proto = a && Object.getPrototypeOf(a);
    if (!Array.isArray(a) && Array.isArray(proto)) found = found || query + (options ? ' with allowPrototypes' : '');
  });
});
console.log(found ? 'whichver: affected ' + found : 'whichver: unaffected');
