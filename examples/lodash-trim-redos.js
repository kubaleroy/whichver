// Quadratic time in trim, trimEnd and toNumber of lodash (CVE-2020-28500):
// /\s+$/ starts again at every space of a long run that is not at the end.
// whichver: package = npm:lodash
// whichver: advisory = GHSA-29mw-wpgm-hmr9

var _ = require('lodash');

function ms(name, text) {
  var t = Date.now();
  _[name](text);
  return Date.now() - t;
}

// trimRight is the older name of trimEnd.
var names = ['trim', 'trimEnd', 'trimRight', 'toNumber'].filter(function (n) { return _[n]; });
var slow = names.filter(function (name) {
  var plain = ms(name, '1' + Array(50000).join('x') + '1');
  return ms(name, '1' + Array(50000).join(' ') + '1') > 100 * Math.max(plain, 3);
});

if (!names.length) console.log('whichver: absent');
else if (slow.length) console.log('whichver: affected ' + slow.join(', ') + ' over 100 times slower on spaces');
else console.log('whichver: unaffected');
